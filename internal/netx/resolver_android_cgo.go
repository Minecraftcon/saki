//go:build android && cgo

package netx

import "net"

// egressResolver returns nil for cgo Android builds: the system
// resolver goes through Android's netd/Bionic DNS service, which
// resolves per-network (including VPN routing) — unlike the pure-Go
// resolver, which would dial public resolvers directly and can time
// out where direct UDP/53 egress is blocked. The pure-Go fallback
// resolver (Resolver) is still used by non-cgo builds.
func egressResolver(localIP net.IP) *net.Resolver {
	return nil
}
