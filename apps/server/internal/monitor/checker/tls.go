package checker

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/smtp"
	"time"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/condition"
	"github.com/ArnoldVanN/argus/apps/server/internal/netguard"
)

// probeTLS handshakes with tls://host:port, or with starttls://host:port
// after upgrading an SMTP session. [CONNECTED] means the handshake passed,
// including certificate verification unless insecure is set.
func probeTLS(ctx context.Context, e *config.Endpoint, g *netguard.Guard, out *condition.Context) error {
	addr := hostPort(e.URL)
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return errNoPort
	}
	cfg, err := tlsConfig(e, host)
	if err != nil {
		return err
	}
	start := time.Now()
	conn, err := dialer(e, g).DialContext(ctx, "tcp", addr)
	if err != nil {
		out.ResponseTime = time.Since(start)
		return err
	}
	defer conn.Close()
	setIP(out, conn)
	deadline(ctx, conn)

	var state tls.ConnectionState
	if e.Type == "starttls" {
		state, err = startTLS(conn, host, cfg)
	} else {
		tc := tls.Client(conn, cfg)
		if err = tc.HandshakeContext(ctx); err == nil {
			state = tc.ConnectionState()
			tc.Close()
		}
	}
	out.ResponseTime = time.Since(start)
	if err != nil {
		return err
	}
	out.Connected = true
	certExpiration(out, state)
	return nil
}

func startTLS(conn net.Conn, host string, cfg *tls.Config) (tls.ConnectionState, error) {
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return tls.ConnectionState{}, err
	}
	defer c.Close()
	if err := c.Hello("argus"); err != nil {
		return tls.ConnectionState{}, err
	}
	if ok, _ := c.Extension("STARTTLS"); !ok {
		return tls.ConnectionState{}, errors.New("server doesn't offer STARTTLS")
	}
	if err := c.StartTLS(cfg); err != nil {
		return tls.ConnectionState{}, err
	}
	state, _ := c.TLSConnectionState()
	_ = c.Quit()
	return state, nil
}
