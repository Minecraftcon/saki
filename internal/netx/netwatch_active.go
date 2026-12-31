//go:build android || netreset

package netx

import (
	"net"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	rtmgrpLink     = 0x1
	rtmgrpIPv4Addr = 0x10
	rtmgrpIPv6Addr = 0x100
)

var netWatchOnce sync.Once

func netWatchActive() bool { return true }

func startNetWatch() {
	netWatchOnce.Do(func() {
		go runNetWatch()
	})
}

func runNetWatch() {
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_ROUTE)
	if err == nil {
		sa := &syscall.SockaddrNetlink{
			Family: syscall.AF_NETLINK,
			Groups: rtmgrpLink | rtmgrpIPv4Addr | rtmgrpIPv6Addr,
		}
		if bindErr := syscall.Bind(fd, sa); bindErr == nil {
			buf := make([]byte, 8192)
			for {
				n, _, rerr := syscall.Recvfrom(fd, buf, 0)
				if rerr != nil {
					if rerr == syscall.EINTR {
						continue
					}
					break
				}
				if n > 0 {
					onNetworkReset()
				}
			}
		}
		_ = syscall.Close(fd)
	}

	// Fallback when netlink is restricted (e.g. strict SELinux on Android):
	// poll interface state + IPv4/IPv6 addresses for changes.
	prev := interfaceSnapshot()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		cur := interfaceSnapshot()
		if cur != prev {
			prev = cur
			onNetworkReset()
		}
	}
}

func interfaceSnapshot() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	var parts []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		up := iface.Flags&net.FlagUp != 0
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		var ips []string
		for _, a := range addrs {
			ip := extractIP(a)
			if ip != nil && !ip.IsLinkLocalUnicast() {
				ips = append(ips, ip.String())
			}
		}
		sort.Strings(ips)
		state := "down"
		if up {
			state = "up"
		}
		parts = append(parts, iface.Name+":"+state+":"+strings.Join(ips, ","))
	}
	sort.Strings(parts)
	return strings.Join(parts, ";")
}

// activeAddressFamilies reports whether any non-loopback UP interface
// (such as ccmni0, rmnet_data0, wlan0, tun0) currently holds a usable
// global IPv4 or IPv6 address.
func activeAddressFamilies() (hasV4, hasV6 bool) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return true, true
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ip := extractIP(a)
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			if ip.To4() != nil {
				hasV4 = true
			} else if ip.IsGlobalUnicast() {
				hasV6 = true
			}
		}
	}
	return hasV4, hasV6
}
