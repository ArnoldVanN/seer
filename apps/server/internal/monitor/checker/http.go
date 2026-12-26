package checker

import (
	"context"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"time"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/condition"
	"github.com/ArnoldVanN/argus/apps/server/internal/netguard"
)

// Bodies past this are cut off; conditions only see the first part.
const maxBody = 1 << 20

func newHTTPClient(t *http.Transport) *http.Client {
	return &http.Client{
		Transport: t,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

func probeHTTP(ctx context.Context, e *config.Endpoint, g *netguard.Guard, out *condition.Context) error {
	var body io.Reader
	if e.Body != "" {
		body = strings.NewReader(e.Body)
	}
	req, err := http.NewRequestWithContext(ctx, e.Method, e.URL, body)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "argus/1.0")
	for k, v := range e.Headers {
		if strings.EqualFold(k, "host") {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}

	req = req.WithContext(traceIP(ctx, out))

	t, err := httpTransport(e, g)
	if err != nil {
		return err
	}
	defer t.CloseIdleConnections()
	start := time.Now()
	resp, err := newHTTPClient(t).Do(req)
	if err != nil {
		out.ResponseTime = time.Since(start)
		return err
	}
	defer resp.Body.Close()
	out.Connected = true
	out.Status = resp.StatusCode
	if resp.TLS != nil {
		certExpiration(out, *resp.TLS)
	}
	out.Body, err = io.ReadAll(io.LimitReader(resp.Body, maxBody))
	out.ResponseTime = time.Since(start)
	return err
}

// traceIP sets [IP] to the address Argus connected to. With client.proxy set
// that is the proxy's IP, not the target's: only the proxy connects to the
// target.
func traceIP(ctx context.Context, out *condition.Context) context.Context {
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) { setIP(out, info.Conn) },
	})
}
