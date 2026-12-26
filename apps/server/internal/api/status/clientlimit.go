package status

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// clientLimit counts requests per client address in memory, so each replica
// keeps its own counts. The per-site cap in Subscribe holds across replicas.
type clientLimit struct {
	window time.Duration
	max    int
	// Bounded so spoofed addresses can't grow it without limit.
	maxEntries int

	mu       sync.Mutex
	requests map[string]*clientCount
}

type clientCount struct {
	count   int
	resetAt time.Time
}

// limited counts a request from client and reports whether it's over the
// limit.
func (l *clientLimit) limited(client string, now time.Time) bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if r, ok := l.requests[client]; ok && r.resetAt.After(now) {
		r.count++
		return r.count > l.max
	}
	if l.requests == nil {
		l.requests = map[string]*clientCount{}
	}
	if len(l.requests) >= l.maxEntries {
		oldest := ""
		for k, r := range l.requests {
			if !r.resetAt.After(now) {
				delete(l.requests, k)
			} else if oldest == "" || r.resetAt.Before(l.requests[oldest].resetAt) {
				oldest = k
			}
		}
		// Only the oldest count, so filling the map doesn't reset the others.
		if len(l.requests) >= l.maxEntries {
			delete(l.requests, oldest)
		}
	}
	l.requests[client] = &clientCount{count: 1, resetAt: now.Add(l.window)}
	return false
}

// clientAddress is the last X-Forwarded-For entry, the one the proxy in
// front of argus appended. Earlier entries come from the client, which could
// pick a fresh one per request. The web app passes its visitor's address
// the same way. An IPv6 address counts as its /64, since one client usually
// holds all of it.
func clientAddress(h http.Header, peer string) string {
	a := ""
	if xff := h.Values("X-Forwarded-For"); len(xff) > 0 {
		entries := strings.Split(xff[len(xff)-1], ",")
		a = strings.TrimSpace(entries[len(entries)-1])
	}
	if a == "" {
		a = strings.TrimSpace(h.Get("X-Real-Ip"))
	}
	if a == "" {
		a = peer
		if host, _, err := net.SplitHostPort(peer); err == nil {
			a = host
		}
	}
	ip, err := netip.ParseAddr(a)
	if err != nil {
		return a
	}
	if ip = ip.Unmap(); ip.Is6() {
		return netip.PrefixFrom(ip.WithZone(""), 64).Masked().String()
	}
	return ip.String()
}
