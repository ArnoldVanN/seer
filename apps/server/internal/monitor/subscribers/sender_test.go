package subscribers

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/quotedprintable"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"regexp"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/incident"
	"github.com/ArnoldVanN/argus/apps/server/ent/subscriber"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/admin"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/status"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/jobs"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/events"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/sites"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/testdb"
	adminv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1"
	commonv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/common/v1"
	publicv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/public/v1"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/public/v1/publicv1connect"
)

type fakeSession struct {
	send func(to []string, msg []byte) error
}

func (f *fakeSession) Send(_ context.Context, to []string, msg []byte) error { return f.send(to, msg) }
func (f *fakeSession) Ready(context.Context) error                           { return nil }
func (f *fakeSession) Close()                                                {}

// readMail parses a message and decodes its quoted-printable body.
func readMail(t *testing.T, raw []byte) (mail.Header, string) {
	t.Helper()
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(quotedprintable.NewReader(m.Body))
	if err != nil {
		t.Fatal(err)
	}
	return m.Header, strings.ReplaceAll(string(body), "\r\n", "\n")
}

func TestUpdateEmail(t *testing.T) {
	sub := subscription{site: "Acme Status", base: "https://status.acme.test", token: "tok"}
	in := &ent.Incident{ID: 7, Kind: incident.KindIncident, Title: "API is down"}
	long := strings.Repeat("word ", 400)
	u := &ent.StatusUpdate{Status: "identified", Message: long, PostedAt: time.Date(2026, 12, 20, 15, 4, 0, 0, time.UTC)}
	raw := sub.updateEmail(in, u).encode("Acme <status@acme.test>", "ann@example.com", 3, time.Unix(0, 0))
	for _, line := range strings.Split(string(raw), "\r\n") {
		if len(line) > 998 {
			t.Fatalf("line of %d octets, longer than SMTP allows", len(line))
		}
	}
	h, body := readMail(t, raw)
	if got := h.Get("Subject"); got != "[Acme Status] API is down: Identified" {
		t.Errorf("subject = %q", got)
	}
	if got := h.Get("List-Unsubscribe"); got != "<https://status.acme.test/subscribe/unsubscribe/one-click?token=tok>" {
		t.Errorf("List-Unsubscribe = %q", got)
	}
	if h.Get("List-Unsubscribe-Post") != "List-Unsubscribe=One-Click" || !strings.HasSuffix(h.Get("Message-ID"), "@acme.test>") {
		t.Errorf("headers = %v", h)
	}
	for _, want := range []string{"\n" + long + "\n", "Posted Dec 20, 2026 15:04 UTC\n", "https://status.acme.test/incidents/7\n", "Unsubscribe: https://status.acme.test/subscribe/unsubscribe?token=tok\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q:\n%s", want, body)
		}
	}

	ann := &ent.Incident{ID: 8, Kind: incident.KindAnnouncement, Title: "Upgrade", StartedAt: time.Date(2027, 1, 2, 3, 0, 0, 0, time.UTC)}
	_, body = readMail(t, sub.updateEmail(ann, &ent.StatusUpdate{Message: "Planned."}).encode("status@acme.test", "ann@example.com", 4, time.Now()))
	if !strings.Contains(body, "Starts Jan 2, 2027 03:00 UTC\n") {
		t.Errorf("announcement body has no start:\n%s", body)
	}
	h, _ = readMail(t, sub.updateEmail(ann, &ent.StatusUpdate{Status: "resolved", Message: "Done."}).encode("status@acme.test", "ann@example.com", 5, time.Now()))
	if got := h.Get("Subject"); got != "[Acme Status] Upgrade: Ended" {
		t.Errorf("ended announcement subject = %q", got)
	}
}

func TestSubscribers(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	cfg, err := config.Parse([]byte(`
smtp: { host: mail.test, from: "Main <status@main.test>" }
endpoints:
  - { key: web, name: Website, url: "https://example.com", conditions: ["[STATUS] == 200"] }
  - { key: db, url: "https://db.example.com", conditions: ["[STATUS] == 200"] }
dashboards:
  - { key: main, sections: [{ endpoints: [web] }] }
  - { key: ops, visibility: private, sections: [{ endpoints: [db] }] }
sites:
  - { key: main, hosts: [status.main.test], dashboards: [main, ops], ui: { title: Main Status }, subscribers: { email: true } }
  - { key: quiet, hosts: [status.quiet.test], dashboards: [main] }
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	st := sites.New(d, cfg.UI)
	pub := http.NewServeMux()
	pub.Handle(publicv1connect.NewStatusServiceHandler(status.NewPublic(d, events.NewBus(d.DSN), st)))
	srv := httptest.NewServer(status.WithSite(st, pub))
	defer srv.Close()
	page := func(site string) publicv1connect.StatusServiceClient {
		return publicv1connect.NewStatusServiceClient(http.DefaultClient, srv.URL, connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
			return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
				req.Header().Set(status.SiteHeader, site)
				return next(ctx, req)
			}
		})))
	}
	mainPage := page("main")
	incidents := admin.IncidentService{Service: &admin.Service{DB: d, Sites: st}}

	var (
		sent     [][]byte
		dials    int
		failNext error
	)
	snd := New(d, cfg.SMTP, st, "")
	snd.dial = func(context.Context) (mailSession, error) {
		dials++
		return &fakeSession{send: func(to []string, msg []byte) error {
			if len(to) != 1 || to[0] != "ann@example.com" {
				t.Errorf("sent to %q", to)
			}
			if err := failNext; err != nil {
				failNext = nil
				return err
			}
			sent = append(sent, msg)
			return nil
		}}, nil
	}
	sendAll := func() int {
		t.Helper()
		n := 0
		for {
			more, err := snd.sendNext(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if !more {
				return n
			}
			n++
		}
	}
	queued := func() int { return d.Ent.SubscriberMessage.Query().CountX(ctx) }

	subscribe := func(c publicv1connect.StatusServiceClient, email string) error {
		_, err := c.Subscribe(ctx, connect.NewRequest(&publicv1.SubscribeRequest{Email: email}))
		return err
	}
	if err := subscribe(page("quiet"), "ann@example.com"); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("subscribing on a site without subscribers: %v", err)
	}
	for _, bad := range []string{"", "ann", "Ann <ann@example.com>", "ann@localhost"} {
		if err := subscribe(mainPage, bad); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("Subscribe(%q) = %v, want invalid", bad, err)
		}
	}
	for range 2 {
		if err := subscribe(mainPage, "Ann@Example.com"); err != nil {
			t.Fatal(err)
		}
	}
	if n := queued(); n != 1 {
		t.Fatalf("%d emails queued, want one confirmation for both requests", n)
	}

	create := func(r *adminv1.CreateIncidentRequest) *adminv1.Incident {
		t.Helper()
		resp, err := incidents.CreateIncident(ctx, connect.NewRequest(r))
		if err != nil {
			t.Fatal(err)
		}
		return resp.Msg.Incident
	}
	investigating := commonv1.IncidentStatus_INCIDENT_STATUS_INVESTIGATING
	kindIncident := commonv1.IncidentKind_INCIDENT_KIND_INCIDENT
	// Unconfirmed subscribers get no updates.
	create(&adminv1.CreateIncidentRequest{Site: "main", Kind: kindIncident, Title: "Early", Status: investigating, Message: "m"})
	if n := queued(); n != 1 {
		t.Fatalf("%d emails queued, want only the confirmation", n)
	}

	if n := sendAll(); n != 1 {
		t.Fatalf("sent %d, want the confirmation", n)
	}
	h, body := readMail(t, sent[0])
	if h.Get("Subject") != "Confirm your subscription to Main Status" || h.Get("List-Unsubscribe") != "" {
		t.Errorf("confirmation headers = %v", h)
	}
	m := regexp.MustCompile(`https://status\.main\.test/subscribe/confirm\?token=(\S+)`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no confirm link in:\n%s", body)
	}
	token := m[1]
	if _, err := mainPage.ConfirmSubscription(ctx, connect.NewRequest(&publicv1.ConfirmSubscriptionRequest{Token: "nope"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("confirming an unknown token: %v", err)
	}
	conf, err := mainPage.ConfirmSubscription(ctx, connect.NewRequest(&publicv1.ConfirmSubscriptionRequest{Token: token}))
	if err != nil || conf.Msg.Email != "ann@example.com" {
		t.Fatalf("confirm = %v, %v", conf, err)
	}
	if err := subscribe(mainPage, "ann@example.com"); err != nil || queued() != 0 {
		t.Errorf("subscribing a confirmed address: %v, %d queued", err, queued())
	}

	in := create(&adminv1.CreateIncidentRequest{Site: "main", Kind: kindIncident, Title: "Website down", Status: investigating, Message: "Looking into it.", EndpointKeys: []string{"web"}})
	// The public page doesn't show an incident of the private dashboard's
	// endpoint, and a silent update sends nothing.
	create(&adminv1.CreateIncidentRequest{Site: "main", Kind: kindIncident, Title: "DB", Status: investigating, Message: "m", EndpointKeys: []string{"db"}})
	if _, err := incidents.PostStatusUpdate(ctx, connect.NewRequest(&adminv1.PostStatusUpdateRequest{IncidentId: in.Id, Status: investigating, Message: "Typo fix", Silent: true})); err != nil {
		t.Fatal(err)
	}
	if n := sendAll(); n != 1 {
		t.Fatalf("sent %d, want the website incident's", n)
	}
	h, body = readMail(t, sent[1])
	if got := h.Get("Subject"); got != "[Main Status] Website down: Investigating" {
		t.Errorf("subject = %q", got)
	}
	if !strings.Contains(body, "Looking into it.") || !strings.Contains(body, "https://status.main.test/incidents/") || !strings.Contains(h.Get("List-Unsubscribe"), token) {
		t.Errorf("update email:\n%v\n%s", h, body)
	}

	// A scheduled announcement's email waits until it starts.
	ann := create(&adminv1.CreateIncidentRequest{
		Site: "main", Kind: commonv1.IncidentKind_INCIDENT_KIND_ANNOUNCEMENT, Title: "Upgrade", Message: "Planned.",
		StartedAt: timestamppb.New(time.Now().Add(time.Hour)),
	})
	if n := sendAll(); n != 0 || queued() != 1 {
		t.Errorf("sent %d with %d queued, want the announcement's held back", n, queued())
	}
	// It doesn't hold back the updates queued after it.
	if _, err := incidents.PostStatusUpdate(ctx, connect.NewRequest(&adminv1.PostStatusUpdateRequest{IncidentId: in.Id, Status: commonv1.IncidentStatus_INCIDENT_STATUS_RESOLVED, Message: "Fixed."})); err != nil {
		t.Fatal(err)
	}
	if n := sendAll(); n != 1 {
		t.Errorf("sent %d, want the resolve", n)
	}
	// Moving the announcement's start moves its email, and moving it to the
	// private dashboard's endpoint drops the email when it's due.
	if _, err := incidents.EditIncident(ctx, connect.NewRequest(&adminv1.EditIncidentRequest{
		Id: ann.Id, Title: "Upgrade", EndpointKeys: []string{"db"}, StartedAt: timestamppb.New(time.Now().Add(-time.Minute)),
	})); err != nil {
		t.Fatal(err)
	}
	if before := len(sent); sendAll() != 1 || len(sent) != before || queued() != 0 {
		t.Errorf("sent %d emails with %d queued, want the announcement's dropped", len(sent)-before, queued())
	}

	if dials != 1 {
		t.Errorf("%d SMTP sessions, want every email sent in one", dials)
	}
	// A network error ends the session and the pass. The retry opens a new
	// session.
	firstBackoff = 0
	t.Cleanup(func() { firstBackoff = 10 * time.Second })
	failNext = errors.New("connection reset")
	if _, err := incidents.PostStatusUpdate(ctx, connect.NewRequest(&adminv1.PostStatusUpdateRequest{IncidentId: in.Id, Status: commonv1.IncidentStatus_INCIDENT_STATUS_RESOLVED, Message: "Postmortem."})); err != nil {
		t.Fatal(err)
	}
	if n := sendAll(); n != 0 || queued() != 1 {
		t.Errorf("sent %d with %d queued after a network error, want the email kept for a retry", n, queued())
	}
	if before := len(sent); sendAll() != 1 || len(sent) != before+1 || dials != 2 {
		t.Errorf("retry sent %d emails in %d sessions, want one in a new session", len(sent)-before, dials)
	}

	if _, err := mainPage.Unsubscribe(ctx, connect.NewRequest(&publicv1.UnsubscribeRequest{Token: token})); err != nil {
		t.Fatal(err)
	}
	if _, err := mainPage.Unsubscribe(ctx, connect.NewRequest(&publicv1.UnsubscribeRequest{Token: token})); err != nil {
		t.Errorf("unsubscribing twice: %v", err)
	}
	if n, q := d.Ent.Subscriber.Query().CountX(ctx), queued(); n != 0 || q != 0 {
		t.Errorf("%d subscribers and %d emails left after unsubscribing", n, q)
	}
}

func TestSubscriberLimit(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	cfg, err := config.Parse([]byte(`
smtp: { host: mail.test, from: status@capped.test }
endpoints:
  - { key: web, url: "https://example.com", conditions: ["[STATUS] == 200"] }
dashboards:
  - { key: main, sections: [{ endpoints: [web] }] }
sites:
  - { key: capped, hosts: [status.capped.test], dashboards: [main], subscribers: { email: true, max: 2 } }
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	st := sites.New(d, cfg.UI)
	pub := http.NewServeMux()
	pub.Handle(publicv1connect.NewStatusServiceHandler(status.NewPublic(d, events.NewBus(d.DSN), st)))
	srv := httptest.NewServer(status.WithSite(st, pub))
	defer srv.Close()
	page := publicv1connect.NewStatusServiceClient(http.DefaultClient, srv.URL, connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			req.Header().Set(status.SiteHeader, "capped")
			return next(ctx, req)
		}
	})))
	subscribe := func(email string) error {
		_, err := page.Subscribe(ctx, connect.NewRequest(&publicv1.SubscribeRequest{Email: email}))
		return err
	}
	token := func(email string) string {
		return d.Ent.Subscriber.Query().Where(subscriber.Email(email)).OnlyX(ctx).Token
	}
	confirm := func(email string) error {
		_, err := page.ConfirmSubscription(ctx, connect.NewRequest(&publicv1.ConfirmSubscriptionRequest{Token: token(email)}))
		return err
	}

	for _, email := range []string{"ann@example.com", "bob@example.com", "cat@example.com"} {
		if err := subscribe(email); err != nil {
			t.Fatalf("subscribe %s: %v", email, err)
		}
	}
	if err := confirm("ann@example.com"); err != nil {
		t.Fatalf("confirm ann: %v", err)
	}
	// With one place left, two confirmations at once must not both succeed.
	errs := make(chan error, 2)
	for _, email := range []string{"bob@example.com", "cat@example.com"} {
		go func() { errs <- confirm(email) }()
	}
	refused := 0
	for range 2 {
		if err := <-errs; connect.CodeOf(err) == connect.CodeFailedPrecondition {
			refused++
		} else if err != nil {
			t.Fatalf("confirm at once: %v", err)
		}
	}
	if refused != 1 {
		t.Fatalf("simultaneous confirmations for the last place: %d refused, want 1", refused)
	}
	d.Ent.Subscriber.Update().Where(subscriber.Email("bob@example.com")).SetConfirmedAt(time.Now()).ExecX(ctx)
	d.Ent.Subscriber.Update().Where(subscriber.Email("cat@example.com")).ClearConfirmedAt().ExecX(ctx)
	if err := confirm("cat@example.com"); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("confirming past the limit: %v", err)
	}
	if err := subscribe("dan@example.com"); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("subscribing at the limit: %v", err)
	}

	// A site over its limit, such as after the limit was lowered, emails
	// updates to the earliest confirmed subscribers only.
	d.Ent.Subscriber.Update().Where(subscriber.Email("cat@example.com")).SetConfirmedAt(time.Now().Add(time.Minute)).ExecX(ctx)
	d.Ent.SubscriberMessage.Delete().ExecX(ctx)
	incidents := admin.IncidentService{Service: &admin.Service{DB: d, Sites: st}}
	_, err = incidents.CreateIncident(ctx, connect.NewRequest(&adminv1.CreateIncidentRequest{
		Site: "capped", Kind: commonv1.IncidentKind_INCIDENT_KIND_INCIDENT, Title: "Down",
		Status: commonv1.IncidentStatus_INCIDENT_STATUS_INVESTIGATING, Message: "m", EndpointKeys: []string{"web"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	to := map[string]bool{}
	for _, m := range d.Ent.SubscriberMessage.Query().WithSubscriber().AllX(ctx) {
		to[m.Edges.Subscriber.Email] = true
	}
	if len(to) != 2 || !to["ann@example.com"] || !to["bob@example.com"] {
		t.Errorf("updates queued for %v, want ann and bob", to)
	}
}
