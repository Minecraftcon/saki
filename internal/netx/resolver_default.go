//go:build !android || !cgo

package netx

import "net"

// egressResolver returns the custom fallback resolver (system
// nameservers + public fallbacks, rotating on failure). Used for
// pure-Go builds, including static Termux builds, where Go's default
// resolver has no usable nameserver (e.g. [::1]:53 refused).
func egressResolver(localIP net.IP) *net.Resolver {
	return Resolver(localIP)
}
