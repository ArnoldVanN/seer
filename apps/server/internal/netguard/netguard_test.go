package netguard

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
)

func TestAllowed(t *testing.T) {
	g, err := New([]string{"10.8.0.0/16"}, []string{"203.0.113.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	for ip, want := range map[string]bool{
		"1.1.1.1":                true,
		"2606:4700:4700::1111":   true,
		"127.0.0.1":              false,
		"127.255.255.255":        false,
		"::1":                    false,
		"10.0.0.1":               false,
		"10.8.3.4":               true, // allowCIDRs wins
		"172.15.255.255":         true,
		"172.16.0.1":             false,
		"172.31.255.255":         false,
		"172.32.0.0":             true,
		"192.168.1.1":            false,
		"169.254.169.254":        false, // cloud metadata
		"100.64.0.1":             false,
		"100.127.255.255":        false,
		"100.128.0.0":            true,
		"0.0.0.0":                false,
		"0.1.2.3":                false,
		"224.0.0.1":              false,
		"255.255.255.255":        false,
		"198.18.0.1":             false,
		"203.0.113.7":            false, // denyCIDRs
		"::ffff:127.0.0.1":       false, // IPv4-mapped
		"::ffff:169.254.169.254": false,
		"::127.0.0.1":            false, // IPv4-compatible
		"64:ff9b::a00:1":         false, // NAT64 of 10.0.0.1
		"2002:a9fe:a9fe::1":      false, // 6to4 of 169.254.169.254
		"2001:0:4136:e378::1":    false, // Teredo
		"2001:db9::1":            true,
		"fc00::1":                false,
		"fd12:3456::1":           false,
		"fe80::1":                false,
		"ff02::1":                false,
	} {
		if got := g.Allowed(netip.MustParseAddr(ip)); got != want {
			t.Errorf("%s: allowed = %v, want %v", ip, got, want)
		}
	}
	var open *Guard
	if !open.Allowed(netip.MustParseAddr("127.0.0.1")) {
		t.Error("a nil guard denies an address")
	}
}

func TestNew(t *testing.T) {
	if _, err := New([]string{"10.0.0.0/33"}, []string{"nope"}); err == nil {
		t.Error("invalid CIDRs accepted")
	}
}

func TestDialer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	g, _ := New(nil, nil)
	_, err = g.Dialer().DialContext(context.Background(), "tcp", ln.Addr().String())
	if !errors.Is(err, ErrNotAllowed) {
		t.Errorf("dial to loopback = %v", err)
	}
	// localhost resolves to a denied address.
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	if _, err = g.Dialer().DialContext(context.Background(), "tcp", "localhost:"+port); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("dial to localhost = %v", err)
	}
	if _, err := g.Resolve(context.Background(), "localhost"); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("resolve localhost = %v", err)
	}
	allowed, _ := New([]string{"127.0.0.0/8"}, nil)
	conn, err := allowed.Dialer().DialContext(context.Background(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("dial to an allowed range = %v", err)
	}
	conn.Close()
}
