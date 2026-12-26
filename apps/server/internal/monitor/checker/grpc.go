package checker

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/condition"
	"github.com/ArnoldVanN/argus/apps/server/internal/netguard"
)

// probeGRPC calls the standard gRPC health service (grpc.health.v1) at
// grpc://host:port (plaintext HTTP/2) or grpcs://host:port (TLS). A path
// names the service to ask about, as in grpc://host:port/my.pkg.Service;
// without one it asks about the whole server. [BODY] is
// {"status":"SERVING"} or another status from the reply, and headers are
// sent as request metadata.
func probeGRPC(ctx context.Context, e *config.Endpoint, g *netguard.Guard, out *condition.Context) error {
	u, err := url.Parse(e.URL)
	if err != nil {
		return err
	}
	if u.Port() == "" {
		return errNoPort
	}
	creds := insecure.NewCredentials()
	if u.Scheme == "grpcs" {
		cfg, err := tlsConfig(e, u.Hostname())
		if err != nil {
			return err
		}
		creds = credentials.NewTLS(cfg)
	}

	d := dialer(e, g)
	// gRPC reports a failed dial as a status, which doesn't wrap the dial's
	// error.
	var blocked atomic.Bool
	opts := []grpc.DialOption{
		grpc.WithTransportCredentials(creds),
		grpc.WithUserAgent("argus/1.0"),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) {
			conn, err := d.DialContext(ctx, "tcp", addr)
			if err == nil {
				setIP(out, conn)
			}
			if errors.Is(err, netguard.ErrNotAllowed) {
				blocked.Store(true)
			}
			return conn, err
		}),
	}
	md := metadata.MD{}
	for k, v := range e.Headers {
		if strings.EqualFold(k, "host") {
			opts = append(opts, grpc.WithAuthority(v))
			continue
		}
		md.Set(k, v)
	}

	start := time.Now()
	conn, err := grpc.NewClient("passthrough:///"+u.Host, opts...)
	if err != nil {
		return err
	}
	defer conn.Close()
	var p peer.Peer
	resp, err := healthpb.NewHealthClient(conn).Check(
		metadata.NewOutgoingContext(ctx, md),
		&healthpb.HealthCheckRequest{Service: strings.TrimPrefix(u.Path, "/")},
		grpc.Peer(&p),
	)
	out.ResponseTime = time.Since(start)
	if info, ok := p.AuthInfo.(credentials.TLSInfo); ok {
		certExpiration(out, info.State)
	}
	if blocked.Load() {
		return netguard.ErrNotAllowed
	}
	if err != nil {
		// A status from the server means it answered, e.g. NotFound for an
		// unknown service or Unknown for a handler's plain error.
		switch status.Code(err) {
		case codes.Unavailable, codes.DeadlineExceeded, codes.Canceled:
		default:
			out.Connected = true
		}
		return err
	}
	out.Connected = true
	out.Body = []byte(`{"status":"` + resp.GetStatus().String() + `"}`)
	return nil
}
