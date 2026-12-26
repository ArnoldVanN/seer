// Package netguard keeps connections to addresses that definitions from the
// admin API, the config editor or a repository choose off private and
// internal networks: loopback, private ranges, link-local (with the cloud
// metadata service), and the other ranges a hosted deployment's network
// shouldn't be reachable through. The address is checked after DNS
// resolution, on the IP a connection is about to use, so a redirect or a
// DNS answer that changes between lookups can't reach those ranges either.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
)

// ErrNotAllowed is a connection to a denied address. Its message names no
// address, since a check's error is shown on the status page.
var ErrNotAllowed = errors.New("address not allowed")

// Guard decides which addresses connections may use. A nil Guard allows
// every address.
type Guard struct {
	allow, deny []netip.Prefix
}

// denied are the ranges beside those netip.Addr's methods recognize.
var denied = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), // benchmarking
	netip.MustParsePrefix("240.0.0.0/4"),   // reserved and broadcast
	netip.MustParsePrefix("::/96"),         // IPv4-compatible
	netip.MustParsePrefix("64:ff9b::/96"),  // NAT64, which embeds an IPv4 address
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2002::/16"), // 6to4, which embeds an IPv4 address
	netip.MustParsePrefix("2001::/32"), // Teredo, which embeds an IPv4 address
	netip.MustParsePrefix("100::/64"),  // discard
}

// New returns a Guard that also denies deny and allows allow, which wins
// over every denied range.
func New(allow, deny []string) (*Guard, error) {
	g := &Guard{}
	var errs []error
	parse := func(list []string, into *[]netip.Prefix, name string) {
		for _, s := range list {
			p, err := netip.ParsePrefix(s)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %q is not a CIDR", name, s))
				continue
			}
			*into = append(*into, p.Masked())
		}
	}
	parse(allow, &g.allow, "allowCIDRs")
	parse(deny, &g.deny, "denyCIDRs")
	return g, errors.Join(errs...)
}

// Allowed reports whether connections may use ip.
func (g *Guard) Allowed(ip netip.Addr) bool {
	if g == nil {
		return true
	}
	ip = ip.Unmap()
	for _, p := range g.allow {
		if p.Contains(ip) {
			return true
		}
	}
	if !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsMulticast() {
		return false
	}
	for _, list := range [][]netip.Prefix{denied, g.deny} {
		for _, p := range list {
			if p.Contains(ip) {
				return false
			}
		}
	}
	return true
}

// control checks the resolved address a dialer is about to connect to.
func (g *Guard) control(_ context.Context, _, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || !g.Allowed(ap.Addr()) {
		return ErrNotAllowed
	}
	return nil
}

// Dialer returns a dialer whose connections only use allowed addresses.
func (g *Guard) Dialer() *net.Dialer {
	d := &net.Dialer{}
	if g != nil {
		d.ControlContext = g.control
	}
	return d
}

// Transport returns a copy of http.DefaultTransport whose connections only
// use allowed addresses. With a Guard it ignores the proxy settings in argus's
// environment, since a proxy would connect in the guard's place.
func (g *Guard) Transport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	if g != nil {
		t.DialContext = g.Dialer().DialContext
		t.Proxy = nil
	}
	return t
}

// Resolve returns an allowed address of host, for protocols that don't
// connect through a dialer, such as ICMP. A host that is an IP is checked
// as it is. It prefers an IPv4 address, as pro-bing's own resolution does.
func (g *Guard) Resolve(ctx context.Context, host string) (netip.Addr, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		if !g.Allowed(ip) {
			return netip.Addr{}, ErrNotAllowed
		}
		return ip.Unmap(), nil
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return netip.Addr{}, err
	}
	for _, ip := range ips {
		if !g.Allowed(ip) {
			// One denied answer is enough: the host points into a denied
			// range, and another lookup could return that answer first.
			return netip.Addr{}, ErrNotAllowed
		}
	}
	if len(ips) == 0 {
		return netip.Addr{}, fmt.Errorf("no addresses for %s", host)
	}
	for _, ip := range ips {
		if ip.Unmap().Is4() {
			return ip.Unmap(), nil
		}
	}
	return ips[0].Unmap(), nil
}
