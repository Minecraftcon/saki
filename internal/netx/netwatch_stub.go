//go:build !android && !netreset

package netx

func netWatchActive() bool { return false }

func startNetWatch() {}

func activeAddressFamilies() (hasV4, hasV6 bool) {
	return true, true
}
