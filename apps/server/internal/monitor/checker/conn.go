package checker

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/ArnoldVanN/seer/apps/server/internal/config"
	"github.com/ArnoldVanN/seer/apps/server/internal/monitor/condition"
	"github.com/ArnoldVanN/seer/apps/server/internal/netguard"
)

// dialer resolves hosts with the endpoint's client.dnsResolver, if it has
// one, and only connects to the addresses g allows, the resolver's too.
func dialer(e *config.Endpoint, g *netguard.Guard) *net.Dialer {
	d := g.Dialer()
	if c := e.Client; c != nil && c.DNSResolver != "" {
		network, addr, err := c.Resolver()
		if err != nil {
			return d // Rejected by config validation.
		}
		d.Resolver = &net.Resolver{
			PreferGo: true,
			// Go asks for tcp itself when a udp answer is truncated, so only
			// tcp:// overrides the network it asks for.
			Dial: func(ctx context.Context, asked, _ string) (net.Conn, error) {
				if network == "tcp" {
					asked = "tcp"
				}
				return g.Dialer().DialContext(ctx, asked, addr)
			},
		}
	}
	return d
}

// tlsConfig reads client.tls's files on every call, so rotated certificates
// apply on the next check. An empty serverName is filled in by the caller's
// TLS client (http.Transport, tls.Dialer).
func tlsConfig(e *config.Endpoint, serverName string) (*tls.Config, error) {
	cfg := &tls.Config{ServerName: serverName, InsecureSkipVerify: e.Insecure} //nolint:gosec // opt-in per endpoint
	if e.Client == nil || e.Client.TLS == nil {
		return cfg, nil
	}
	t := e.Client.TLS
	if t.CAFile != "" {
		pem, err := os.ReadFile(t.CAFile)
		if err != nil {
			return nil, fmt.Errorf("client.tls.caFile: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("client.tls.caFile: no PEM certificates in %s", t.CAFile)
		}
		cfg.RootCAs = pool
	}
	if t.CertFile != "" {
		cert, err := tls.LoadX509KeyPair(t.CertFile, t.KeyFile)
		if err != nil {
			return nil, fmt.Errorf("client.tls: %w", err)
		}
		cfg.Certificates = []tls.Certificate{cert}
	}
	return cfg, nil
}

// httpTransport is a fresh transport per check: keep-alives would hide
// connection problems and skew response times. Close it with
// CloseIdleConnections when done.
func httpTransport(e *config.Endpoint, g *netguard.Guard) (*http.Transport, error) {
	tc, err := tlsConfig(e, "")
	if err != nil {
		return nil, err
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSClientConfig = tc
	t.DisableKeepAlives = true
	t.DialContext = dialer(e, g).DialContext
	if g != nil {
		// A proxy from seer's environment would connect to the target in
		// the guard's place.
		t.Proxy = nil
	}
	if c := e.Client; c != nil && c.Proxy != "" {
		u, err := url.Parse(c.Proxy)
		if err != nil {
			return nil, fmt.Errorf("client.proxy: %w", err)
		}
		t.Proxy = http.ProxyURL(u)
	}
	return t, nil
}

// setIP records the remote address of conn as [IP].
func setIP(out *condition.Context, conn net.Conn) {
	if addr, ok := conn.RemoteAddr().(*net.TCPAddr); ok {
		out.IP = addr.IP.String()
	}
}

// deadline makes conn give up when ctx does, for protocols that don't take a
// context.
func deadline(ctx context.Context, conn net.Conn) {
	if d, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(d)
	}
}

// certExpiration is [CERTIFICATE_EXPIRATION] for a finished handshake.
func certExpiration(out *condition.Context, state tls.ConnectionState) {
	if len(state.PeerCertificates) > 0 {
		out.CertificateExpiration = time.Until(state.PeerCertificates[0].NotAfter)
	}
}

var errNoPort = errors.New("url needs a port")
