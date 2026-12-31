package netx

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestResolveLoopback(t *testing.T) {
	ip, err := Resolve("lo")
	if err != nil {
		t.Skipf("no loopback interface: %v", err)
	}
	if ip == nil || !ip.IsLoopback() {
		t.Fatalf("Resolve(lo) = %v, want a loopback IP", ip)
	}
}

func TestResolveUnknownInterface(t *testing.T) {
	if _, err := Resolve("saki-no-such-iface0"); err == nil {
		t.Fatal("Resolve(unknown) succeeded, want error")
	}
	if err := Validate("saki-no-such-iface0"); err == nil {
		t.Fatal("Validate(unknown) succeeded, want error")
	}
	if err := Validate(""); err != nil {
		t.Fatalf("Validate(empty) = %v, want nil", err)
	}
}

func TestClientTransportSelection(t *testing.T) {
	t.Setenv(EnvVar, "")
	t.Setenv(DNSEnvVar, "")
	c := Client(0)
	tr, ok := c.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("Transport = %T, want *http.Transport clone", c.Transport)
	}
	if tr.DialContext == nil {
		t.Fatal("DialContext is nil, want dialer with fallback resolver")
	}

	t.Setenv(EnvVar, "lo")
	c = Client(0)
	tr, ok = c.Transport.(*http.Transport)
	if !ok {
		t.Skipf("loopback transport not *http.Transport: %T", c.Transport)
	}
	if tr.DialContext == nil {
		t.Fatal("interface set: DialContext is nil, want bound dialer")
	}
}

func TestRootCAsLoaded(t *testing.T) {
	if pool := rootCAPool(); pool == nil {
		t.Fatal("rootCAPool() is nil")
	}
	// Transport must carry the CA pool so Termux/Android bundles apply.
	tr, ok := Client(0).Transport.(*http.Transport)
	if !ok {
		t.Skipf("transport not *http.Transport: %T", Client(0).Transport)
	}
	if tr.TLSClientConfig == nil || tr.TLSClientConfig.RootCAs == nil {
		t.Fatal("TLSClientConfig.RootCAs is nil, want shared root pool")
	}
}

func TestParseResolvConf(t *testing.T) {
	got := parseResolvConf([]byte("options timeout:1 attempts:2\nnameserver ::1\nnameserver 10.0.0.1\nsearch lan\n"))
	want := []string{"[::1]:53", "10.0.0.1:53"}
	if len(got) != len(want) {
		t.Fatalf("parseResolvConf = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("parseResolvConf[%d] = %q, want %q (all: %v)", i, got[i], want[i], got)
		}
	}
}

func TestNormalizeDNSServer(t *testing.T) {
	cases := map[string]string{
		"1.1.1.1":      "1.1.1.1:53",
		"1.1.1.1:5353": "1.1.1.1:5353",
		"::1":          "[::1]:53",
		"[::1]:5353":   "[::1]:5353",
		"dns.example":  "dns.example:53",
		"  8.8.8.8  ":  "8.8.8.8:53",
		"":             "",
	}
	for in, want := range cases {
		if got := normalizeDNSServer(in); got != want {
			t.Errorf("normalizeDNSServer(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDNSServersEnvOverride(t *testing.T) {
	t.Setenv(DNSEnvVar, "::1, 1.1.1.1")
	got := DNSServers(nil)
	want := []string{"[::1]:53", "1.1.1.1:53"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("DNSServers with %s = %v, want %v", DNSEnvVar, got, want)
	}
}

func TestDNSServersIncludePublicFallback(t *testing.T) {
	t.Setenv(DNSEnvVar, "")
	got := DNSServers(nil)
	found := false
	for _, s := range got {
		if s == "1.1.1.1:53" {
			found = true
		}
	}
	if !found {
		t.Fatalf("DNSServers = %v, want public fallback 1.1.1.1:53 appended", got)
	}
}

func TestConstrainNetworkFamily(t *testing.T) {
	if got := constrainNetworkFamily("tcp", true, false); got != "tcp4" {
		t.Fatalf("tcp (v4 only) = %q, want tcp4", got)
	}
	if got := constrainNetworkFamily("tcp", false, true); got != "tcp6" {
		t.Fatalf("tcp (v6 only) = %q, want tcp6", got)
	}
	if got := constrainNetworkFamily("tcp6", true, false); got != "" {
		t.Fatalf("tcp6 (v4 only) = %q, want empty", got)
	}
	if got := constrainNetworkFamily("tcp4", false, true); got != "" {
		t.Fatalf("tcp4 (v6 only) = %q, want empty", got)
	}
	if got := constrainNetworkFamily("tcp", true, true); got != "tcp" {
		t.Fatalf("tcp (dual) = %q, want tcp", got)
	}
}

func TestDialEgressMissingInterfaceClearError(t *testing.T) {
	_, err := dialEgress(context.Background(), "ccmni99-missing", "tcp", "1.1.1.1:443")
	if err == nil || !strings.Contains(err.Error(), "ccmni99-missing") {
		t.Fatalf("dialEgress missing iface = %v, want clear error naming interface", err)
	}
}

func TestOnNetworkResetBumpsEpoch(t *testing.T) {
	before := netEpoch.Load()
	tr := Transport().(*http.Transport)
	_ = tr
	onNetworkReset()
	if after := netEpoch.Load(); after != before+1 {
		t.Fatalf("netEpoch = %d, want %d", after, before+1)
	}
}
