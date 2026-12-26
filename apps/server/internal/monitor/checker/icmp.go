package checker

import (
	"context"
	"errors"
	"os"
	"time"

	probing "github.com/prometheus-community/pro-bing"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/condition"
	"github.com/ArnoldVanN/argus/apps/server/internal/netguard"
)

// probeICMP sends one echo. It uses unprivileged (UDP) ping unless
// ARGUS_ICMP_PRIVILEGED=true, which needs CAP_NET_RAW.
func probeICMP(ctx context.Context, e *config.Endpoint, g *netguard.Guard, out *condition.Context) error {
	host := hostPort(e.URL)
	if g != nil {
		// Pinged by the checked address, so a second lookup can't answer
		// with another.
		ip, err := g.Resolve(ctx, host)
		if err != nil {
			return err
		}
		host = ip.String()
	}
	p, err := probing.NewPinger(host)
	if err != nil {
		return err
	}
	p.Count = 1
	p.SetPrivileged(os.Getenv("ARGUS_ICMP_PRIVILEGED") == "true")
	if deadline, ok := ctx.Deadline(); ok {
		p.Timeout = time.Until(deadline)
	}
	if err := p.RunWithContext(ctx); err != nil {
		return err
	}
	stats := p.Statistics()
	if stats.PacketsRecv == 0 {
		return errors.New("no echo reply")
	}
	out.Connected = true
	out.ResponseTime = stats.AvgRtt
	if stats.IPAddr != nil {
		out.IP = stats.IPAddr.IP.String()
	}
	return nil
}
