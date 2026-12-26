package checker

import (
	"context"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/condition"
	"github.com/ArnoldVanN/argus/apps/server/internal/netguard"
)

// hostPort strips a scheme like tcp:// or icmp:// if present.
func hostPort(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	_, rest, ok := strings.Cut(raw, "://")
	if ok {
		return rest
	}
	return raw
}

// withPort adds port to addr unless it has one. addr may be an IPv6 literal,
// with or without brackets.
func withPort(addr, port string) string {
	if _, _, err := net.SplitHostPort(addr); err == nil {
		return addr
	}
	return net.JoinHostPort(strings.Trim(addr, "[]"), port)
}

func probeTCP(ctx context.Context, e *config.Endpoint, g *netguard.Guard, out *condition.Context) error {
	start := time.Now()
	conn, err := dialer(e, g).DialContext(ctx, "tcp", hostPort(e.URL))
	out.ResponseTime = time.Since(start)
	if err != nil {
		return err
	}
	defer conn.Close()
	out.Connected = true
	setIP(out, conn)
	return nil
}
