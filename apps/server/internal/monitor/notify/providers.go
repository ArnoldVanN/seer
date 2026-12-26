package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/netguard"
	"github.com/ArnoldVanN/argus/apps/server/internal/smtpmail"
)

const (
	colorDown = 0xe5484d
	colorUp   = 0x30a46c
)

func color(ev Event) int {
	if ev.Kind == Resolved {
		return colorUp
	}
	return colorDown
}

// details is the body text under the title: the alert's description and the
// error that triggered it.
func details(ev Event) string {
	var parts []string
	if ev.Description != "" {
		parts = append(parts, ev.Description)
	}
	if ev.Error != "" {
		parts = append(parts, "Error: "+ev.Error)
	}
	return strings.Join(parts, "\n")
}

type fact struct {
	name, value string
	// Code is a value to show verbatim, such as a condition.
	code bool
}

// facts are the details notifications show as labelled fields.
func facts(ev Event) []fact {
	var fs []fact
	if len(ev.FailedConditions) > 0 {
		fs = append(fs, fact{"Failed conditions", strings.Join(ev.FailedConditions, "\n"), true})
	}
	if ev.Failures > 0 {
		fs = append(fs, fact{"Consecutive failures", strconv.Itoa(ev.Failures), false})
	}
	if ev.DownSince != nil {
		fs = append(fs, fact{"Downtime", downtime(ev.At.Sub(*ev.DownSince)), false})
	}
	if ev.URL != "" {
		fs = append(fs, fact{"URL", ev.URL, false})
	}
	return fs
}

// downtime reads like "1h5m" or "45s".
func downtime(d time.Duration) string {
	if d >= time.Minute {
		d = d.Round(time.Minute)
	} else {
		d = d.Round(time.Second)
	}
	s := d.String()
	if d >= time.Minute {
		s = strings.TrimSuffix(s, "0s")
	}
	if d >= time.Hour {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// linkURL is ev.URL if a browser can open it.
func linkURL(ev Event) string {
	if strings.HasPrefix(ev.URL, "http://") || strings.HasPrefix(ev.URL, "https://") {
		return ev.URL
	}
	return ""
}

// webhook sends the event itself as JSON.
type webhook struct {
	method, url string
	headers     map[string]string
	client      *http.Client
}

func (w *webhook) Notify(ctx context.Context, ev Event) error {
	return postJSON(ctx, w.client, w.method, w.url, w.headers, ev)
}

type slack struct {
	url    string
	client *http.Client
}

func (s *slack) Notify(ctx context.Context, ev Event) error {
	var fields []map[string]any
	for _, f := range facts(ev) {
		v := f.value
		if f.code {
			v = "```" + v + "```"
		}
		fields = append(fields, map[string]any{"title": f.name, "value": v, "short": !f.code && f.name != "URL"})
	}
	att := map[string]any{
		"color":  fmt.Sprintf("#%06x", color(ev)),
		"text":   details(ev),
		"fields": fields,
		"footer": "Argus",
		"ts":     ev.At.Unix(),
	}
	if u := linkURL(ev); u != "" {
		att["title"], att["title_link"] = ev.EndpointName, u
	}
	return postJSON(ctx, s.client, http.MethodPost, s.url, nil, map[string]any{
		"text":        ev.Title(),
		"attachments": []map[string]any{att},
	})
}

type discord struct {
	url    string
	client *http.Client
}

func (d *discord) Notify(ctx context.Context, ev Event) error {
	var fields []map[string]any
	for _, f := range facts(ev) {
		if f.name == "URL" {
			continue // the title links there
		}
		v := f.value
		if f.code {
			v = "```\n" + v + "\n```"
		}
		fields = append(fields, map[string]any{"name": f.name, "value": v, "inline": !f.code})
	}
	emb := map[string]any{
		"title":       ev.Title(),
		"description": details(ev),
		"fields":      fields,
		"color":       color(ev),
		"timestamp":   ev.At.UTC().Format(time.RFC3339),
		"footer":      map[string]string{"text": "Argus"},
	}
	if u := linkURL(ev); u != "" {
		emb["url"] = u
	}
	return postJSON(ctx, d.client, http.MethodPost, d.url, nil, map[string]any{
		"embeds": []map[string]any{emb},
	})
}

// httpClient connects only to the addresses g allows, following redirects
// too. A nil Guard allows every address.
func httpClient(g *netguard.Guard) *http.Client {
	if g == nil {
		return http.DefaultClient
	}
	return &http.Client{Transport: g.Transport()}
}

func postJSON(ctx context.Context, client *http.Client, method, url string, headers map[string]string, body any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "argus")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("%s: %s", res.Status, bytes.TrimSpace(msg))
	}
	return nil
}

type email struct {
	smtp config.SMTP
	to   []string
}

func (m *email) Notify(ctx context.Context, ev Event) error {
	return smtpmail.Send(ctx, m.smtp, m.to, message(m.smtp.From, m.to, ev))
}

func message(from string, to []string, ev Event) []byte {
	var b bytes.Buffer
	header := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	header("From", from)
	header("To", strings.Join(to, ", "))
	header("Subject", mime.QEncoding.Encode("utf-8", ev.Title()))
	header("Date", ev.At.Format(time.RFC1123Z))
	header("MIME-Version", "1.0")
	header("Content-Type", "text/plain; charset=utf-8")
	b.WriteString("\r\n")
	body := ev.Title() + "\n"
	if d := details(ev); d != "" {
		body += "\n" + d + "\n"
	}
	body += "\n"
	for _, f := range facts(ev) {
		if f.code {
			body += f.name + ":\n  " + strings.ReplaceAll(f.value, "\n", "\n  ") + "\n"
		} else {
			body += f.name + ": " + f.value + "\n"
		}
	}
	body += "Endpoint: " + ev.EndpointKey + "\nAt: " + ev.At.UTC().Format(time.RFC3339) + "\n"
	b.WriteString(strings.ReplaceAll(body, "\n", "\r\n"))
	return b.Bytes()
}
