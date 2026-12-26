// Package checker runs one check for an endpoint and evaluates its conditions.
package checker

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/ArnoldVanN/argus/apps/server/ent/schema"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/condition"
	"github.com/ArnoldVanN/argus/apps/server/internal/netguard"
)

// Outcome is a finished check, ready to be stored.
type Outcome struct {
	CheckedAt    time.Time
	Success      bool
	ResponseTime time.Duration
	Error        string
	Conditions   []schema.ConditionResult
	// The conditions that failed, with the values they saw, for alerts.
	Failed []string
}

// probe fills in what it observed. An error means the target couldn't be
// reached at all, and conditions still run (e.g. "[CONNECTED] == false"). g
// decides which addresses the probe may connect to.
var errHostRefused = errors.New("host not found or address not allowed")

type probe func(ctx context.Context, e *config.Endpoint, g *netguard.Guard, out *condition.Context) error

var probes = map[string]probe{
	"http":      probeHTTP,
	"tcp":       probeTCP,
	"dns":       probeDNS,
	"icmp":      probeICMP,
	"ssh":       probeSSH,
	"tls":       probeTLS,
	"starttls":  probeTLS,
	"websocket": probeWebSocket,
	"grpc":      probeGRPC,
}

// Run checks e. With a Guard, the check only connects to the addresses it
// allows. A nil Guard allows every address.
func Run(ctx context.Context, e *config.Endpoint, g *netguard.Guard) Outcome {
	start := time.Now()
	p, ok := probes[e.Type]
	if !ok {
		return Outcome{CheckedAt: start, Error: fmt.Sprintf("unknown endpoint type %q", e.Type)}
	}

	ctx, cancel := context.WithTimeout(ctx, e.Timeout.D())
	defer cancel()

	var cctx condition.Context
	probeErr := p(ctx, e, g, &cctx)
	var dnsErr *net.DNSError
	if g != nil && (errors.Is(probeErr, netguard.ErrNotAllowed) || errors.As(probeErr, &dnsErr)) {
		// One message for both, without the address or nameserver, so the
		// status page shows neither the network nor which internal names
		// exist.
		probeErr = errHostRefused
	}
	if cctx.ResponseTime == 0 {
		cctx.ResponseTime = time.Since(start)
	}

	out := Outcome{CheckedAt: start, ResponseTime: cctx.ResponseTime, Success: true}
	var errs []error
	if probeErr != nil {
		errs = append(errs, probeErr)
	}
	for _, c := range e.Conditions {
		ok, err := condition.Evaluate(c, &cctx)
		if err != nil {
			errs = append(errs, err)
		}
		out.Conditions = append(out.Conditions, schema.ConditionResult{Condition: c, Success: ok})
		if !ok {
			out.Success = false
			out.Failed = append(out.Failed, condition.Describe(c, &cctx))
		}
	}
	if err := errors.Join(errs...); err != nil {
		out.Error = err.Error()
		// A connection error only fails the check through the conditions, so
		// "[CONNECTED] == false" endpoints can pass.
	}
	return out
}
