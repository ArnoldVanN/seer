package checker

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/condition"
	"github.com/ArnoldVanN/argus/apps/server/internal/netguard"
)

// probeWebSocket opens ws:// or wss:// and, when the endpoint has a body,
// sends it as a text message and reads one message back into [BODY].
// Without a body it only checks the upgrade. [STATUS] is the handshake's
// HTTP status, 101 when it worked.
func probeWebSocket(ctx context.Context, e *config.Endpoint, g *netguard.Guard, out *condition.Context) error {
	t, err := httpTransport(e, g)
	if err != nil {
		return err
	}
	defer t.CloseIdleConnections()
	// The upgrade needs HTTP/1.1.
	t.ForceAttemptHTTP2 = false

	opts := &websocket.DialOptions{HTTPClient: newHTTPClient(t), HTTPHeader: http.Header{}}
	opts.HTTPHeader.Set("User-Agent", "argus/1.0")
	for k, v := range e.Headers {
		if strings.EqualFold(k, "host") {
			opts.Host = v
			continue
		}
		opts.HTTPHeader.Set(k, v)
	}

	start := time.Now()
	conn, resp, err := websocket.Dial(traceIP(ctx, out), e.URL, opts)
	if resp != nil {
		out.Status = resp.StatusCode
	}
	if err != nil {
		out.ResponseTime = time.Since(start)
		return err
	}
	// No close handshake: it waits on the peer with its own timeouts,
	// past the check's.
	defer conn.CloseNow()
	out.Connected = true
	if resp.TLS != nil {
		certExpiration(out, *resp.TLS)
	}
	// One more than maxBody, so the LimitReader below cuts long messages
	// off instead of the read failing.
	conn.SetReadLimit(maxBody + 1)
	if e.Body != "" {
		if err := conn.Write(ctx, websocket.MessageText, []byte(e.Body)); err != nil {
			out.ResponseTime = time.Since(start)
			return err
		}
		_, r, err := conn.Reader(ctx)
		if err != nil {
			out.ResponseTime = time.Since(start)
			return err
		}
		out.Body, err = io.ReadAll(io.LimitReader(r, maxBody))
		if err != nil {
			out.ResponseTime = time.Since(start)
			return err
		}
	}
	out.ResponseTime = time.Since(start)
	return nil
}
