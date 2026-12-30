package admin

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

func trustedProxy(addr netip.Addr, proxies []netip.Prefix) bool {
	for _, proxy := range proxies {
		if proxy.Contains(addr) {
			return true
		}
	}
	return false
}

// The directly connected peer is authoritative unless it is a configured proxy.
func loginAddress(r *http.Request, proxies []netip.Prefix) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	peer = peer.WithZone("").Unmap()
	if !trustedProxy(peer, proxies) {
		return peer.String()
	}
	var chain []netip.Addr
	for _, header := range r.Header.Values("X-Forwarded-For") {
		for field := range strings.SplitSeq(header, ",") {
			addr, err := netip.ParseAddr(strings.TrimSpace(field))
			if err != nil || addr.Zone() != "" || len(chain) == 16 {
				return peer.String()
			}
			chain = append(chain, addr.Unmap())
		}
	}
	for i := len(chain) - 1; i >= 0; i-- {
		if !trustedProxy(chain[i], proxies) {
			return chain[i].String()
		}
	}
	return peer.String()
}
