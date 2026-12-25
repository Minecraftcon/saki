// Package netx provides egress networking helpers shared by the LLM
// providers, the HTTP target and provider model fetching.
//
// On multi-homed devices (e.g. an Android phone with Wi-Fi, mobile data
// and a VPN/tun interface, each with its own routing table / policy
// rules) the kernel's default route may not reach a given API host —
// connections simply time out — while another interface reaches it fine.
// Binding the outbound socket to a specific interface's address (the
// equivalent of `curl --interface <iface>`) selects that interface's
// routing. Set it with SAKI_INTERFACE or the --interface flag.
//
// DNS is handled by an egress resolver (see Resolver) that rotates
// through the system nameservers from /etc/resolv.conf plus public
// fallbacks (1.1.1.1, 8.8.8.8), optionally overridden by SAKI_DNS /
// --dns. This matters when the system resolver points at a stub that
// is not reachable in this userspace (e.g. nameserver ::1 with nothing
// listening on UDP/53, which fails every lookup with "connection
// refused" and leaves Go's default resolver nowhere to fall back to).
package netx

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// EnvVar is the environment variable naming the egress interface.
const EnvVar = "SAKI_INTERFACE"

// DNSEnvVar is the environment variable listing explicit DNS servers
// (comma-separated host, host:port, or [ipv6]:port). When set, these
// replace the system+public server list entirely.
const DNSEnvVar = "SAKI_DNS"

// Public fallback resolvers appended after the system nameservers.
var (
	publicDNSv4 = []string{"1.1.1.1:53", "8.8.8.8:53"}
	publicDNSv6 = []string{"[2606:4700:4700::1111]:53", "[2001:4860:4860::8888]:53"}
)

const (
	dialTimeout = 15 * time.Second
	tlsTimeout  = 15 * time.Second
)

// InterfaceName returns the configured egress interface name, if any.
func InterfaceName() string { return os.Getenv(EnvVar) }

// Resolve validates an interface name and returns the preferred source
// address on it: a global IPv4 address first, then a global IPv6
// address, then any loopback address.
func Resolve(name string) (net.IP, error) {
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return nil, fmt.Errorf("network interface %q: %w", name, err)
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return nil, fmt.Errorf("network interface %q addresses: %w", name, err)
	}
	var v4, v6, loop net.IP
	for _, a := range addrs {
		var ip net.IP
		switch v := a.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		if ip == nil {
			continue
		}
		switch {
		case ip.IsLoopback():
			if loop == nil {
				loop = ip
			}
		case ip.To4() != nil:
			if v4 == nil {
				v4 = ip
			}
		case ip.IsGlobalUnicast():
			if v6 == nil {
				v6 = ip
			}
		}
	}
	switch {
	case v4 != nil:
		return v4, nil
	case v6 != nil:
		return v6, nil
	case loop != nil:
		return loop, nil
	}
	return nil, fmt.Errorf("network interface %q has no usable IP address", name)
}

// Validate reports whether the named interface can be used for egress.
func Validate(name string) error {
	if name == "" {
		return nil
	}
	_, err := Resolve(name)
	return err
}

// normalizeDNSServer turns "1.1.1.1", "1.1.1.1:5353", "::1" or
// "[::1]:5353" into a host:port dial address (default port 53).
func normalizeDNSServer(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if _, _, err := net.SplitHostPort(s); err == nil {
		return s
	}
	// No port (or a bare IPv6 address): JoinHostPort adds brackets/port.
	return net.JoinHostPort(strings.Trim(s, "[]"), "53")
}

// parseResolvConf extracts nameserver entries from resolv.conf content.
func parseResolvConf(data []byte) []string {
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "nameserver" {
			if srv := normalizeDNSServer(fields[1]); srv != "" {
				out = append(out, srv)
			}
		}
	}
	return out
}

// DNSServers returns the ordered DNS server list for egress resolution:
// SAKI_DNS if set, otherwise the system nameservers from
// /etc/resolv.conf followed by public fallbacks appropriate for the
// egress address family (duplicates removed, order preserved).
func DNSServers(localIP net.IP) []string {
	if v := os.Getenv(DNSEnvVar); strings.TrimSpace(v) != "" {
		var out []string
		for _, part := range strings.Split(v, ",") {
			if srv := normalizeDNSServer(part); srv != "" {
				out = append(out, srv)
			}
		}
		if len(out) > 0 {
			return out
		}
	}

	seen := map[string]bool{}
	var out []string
	add := func(list []string) {
		for _, s := range list {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	resolvPaths := []string{"/etc/resolv.conf", "/data/data/com.termux/files/usr/etc/resolv.conf"}
	if p := os.Getenv("PREFIX"); p != "" {
		resolvPaths = append(resolvPaths, filepath.Join(p, "etc/resolv.conf"))
	}
	for _, path := range resolvPaths {
		if data, err := os.ReadFile(path); err == nil {
			add(parseResolvConf(data))
		}
	}
	if localIP != nil && localIP.To4() == nil {
		add(publicDNSv6)
	} else {
		add(publicDNSv4)
	}
	return out
}

// Resolver returns a net.Resolver for egress dialing. It rotates
// through DNSServers on each dial attempt: Go's resolver calls Dial
// again when a server fails (refused/timeout), so a dead first server
// (e.g. a ::1 stub with no listener) falls through to the next one —
// eventually a reachable public resolver — instead of failing every
// lookup. Queries are sent from localIP when non-nil so DNS follows
// the same egress interface (and routing) as the data connection.
func Resolver(localIP net.IP) *net.Resolver {
	servers := DNSServers(localIP)
	if len(servers) == 0 {
		return nil
	}
	var counter atomic.Uint64
	dialer := &net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}
	if localIP != nil {
		dialer.LocalAddr = &net.TCPAddr{IP: localIP}
	}
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			// Rotate so resolver retries reach the next server in the
			// list rather than re-dialing the one that just failed.
			n := counter.Add(1) - 1
			server := servers[n%uint64(len(servers))]
			return dialer.DialContext(ctx, network, server)
		},
	}
}

// rootCAPool lazily builds the shared root CA pool: the system pool
// plus known bundle locations that x509's Unix search list misses —
// notably Termux ($PREFIX/etc/tls/cert.pem, no /etc/ssl/certs at all)
// and Android (/system/etc/security/cacerts). Without these, a
// Linux-built binary running in Termux fails every TLS handshake with
// "x509: certificate signed by unknown authority" even though curl
// (which uses Termux's bundle) works fine.
var rootCAPool = sync.OnceValue(loadRootCAs)

func loadRootCAs() *x509.CertPool {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	var files []string
	if f := os.Getenv("SSL_CERT_FILE"); f != "" {
		files = append(files, f)
	}
	files = append(files,
		"/etc/ssl/certs/ca-certificates.crt",
		"/etc/pki/tls/certs/ca-bundle.crt",
		"/etc/ssl/cert.pem",
		"/data/data/com.termux/files/usr/etc/tls/cert.pem",
	)
	if p := os.Getenv("PREFIX"); p != "" {
		files = append(files,
			filepath.Join(p, "etc/tls/cert.pem"),
			filepath.Join(p, "etc/ssl/certs/ca-certificates.crt"),
		)
	}
	for _, f := range files {
		if b, err := os.ReadFile(f); err == nil {
			pool.AppendCertsFromPEM(b)
		}
	}
	var dirs []string
	if d := os.Getenv("SSL_CERT_DIR"); d != "" {
		dirs = append(dirs, filepath.SplitList(d)...)
	}
	dirs = append(dirs, "/system/etc/security/cacerts", "/etc/ssl/certs")
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if b, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil {
				pool.AppendCertsFromPEM(b)
			}
		}
	}
	return pool
}

// Transport returns an http.RoundTripper for egress connections,
// based on the default transport (respecting HTTP_PROXY/HTTPS_PROXY)
// but with fail-fast dial/TLS timeouts, the fallback DNS Resolver
// above, and — when SAKI_INTERFACE is set — sockets bound to that
// interface's address so an unreachable-via-default-route host can
// still be reached and its failure surfaces in seconds, not minutes.
func Transport() http.RoundTripper {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSHandshakeTimeout = tlsTimeout
	tr.ResponseHeaderTimeout = 60 * time.Second
	tr.IdleConnTimeout = 60 * time.Second
	tr.ExpectContinueTimeout = 5 * time.Second
	tr.TLSClientConfig = &tls.Config{RootCAs: rootCAPool()}

	var localIP net.IP
	if name := InterfaceName(); name != "" {
		ip, err := Resolve(name)
		if err != nil {
			// Constructors using Transport have no error return;
			// Validate is called up-front in main so a bad name
			// fails fast there. Fall through with unbound dialing
			// plus the fallback resolver.
			localIP = nil
		} else {
			localIP = ip
		}
	}
	tr.DialContext = (&net.Dialer{
		Timeout:   dialTimeout,
		KeepAlive: 30 * time.Second,
		LocalAddr: tcpAddr(localIP),
		Resolver:  egressResolver(localIP),
	}).DialContext
	return tr
}

func tcpAddr(ip net.IP) net.Addr {
	if ip == nil {
		return nil
	}
	return &net.TCPAddr{IP: ip}
}

// Client returns an http.Client with the egress Transport applied.
// A timeout of 0 means no overall deadline (dial/TLS still fail fast
// when an interface is configured).
func Client(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: Transport()}
}
