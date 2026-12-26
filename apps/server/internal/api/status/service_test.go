package status

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/ArnoldVanN/argus/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/argus/apps/server/ent/rollup"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/auth"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/jobs"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/events"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/session"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/sites"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/testdb"
	commonv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/common/v1"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/private/v1/privatev1connect"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/public/v1/publicv1connect"
)

const secret = "test-secret"

func TestVisibility(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	cfg, err := config.Parse([]byte(`
endpoints:
  - { key: web, url: "http://x", conditions: ["[STATUS] == 200"], description: Site, links: [{ name: Open, url: "http://x" }] }
  - { key: db,  url: "tcp://x:5432", conditions: ["[CONNECTED] == true"] }
dashboards:
  - { key: status, visibility: public,  sections: [{ endpoints: [web] }], description: Public, defaultRange: 7d }
  - { key: ops,    visibility: private, sections: [{ endpoints: [web, db] }], allowedGroups: [sre] }
  - { key: all,    visibility: private, sections: [{ endpoints: [db] }] }
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	bus := events.NewBus(d.DSN)

	pubMux := http.NewServeMux()
	pubMux.Handle(publicv1connect.NewStatusServiceHandler(NewPublic(d, bus, sites.New(d, cfg.UI))))
	pub := httptest.NewServer(pubMux)
	defer pub.Close()

	privMux := http.NewServeMux()
	sessions := session.New(d)
	privMux.Handle(privatev1connect.NewPrivateStatusServiceHandler(NewPrivate(d, bus, sites.New(d, cfg.UI), sessions),
		connect.WithInterceptors(auth.NewInterceptor(secret, sessions))))
	priv := httptest.NewServer(privMux)
	defer priv.Close()

	pc := publicv1connect.NewStatusServiceClient(http.DefaultClient, pub.URL)

	list, err := pc.ListDashboards(ctx, connect.NewRequest(&commonv1.ListDashboardsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if got := keys(list.Msg); len(got) != 1 || got[0] != "status" {
		t.Errorf("public dashboards = %v, want [status]", got)
	}
	if _, err := pc.GetDashboard(ctx, connect.NewRequest(&commonv1.GetDashboardRequest{Key: "ops"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("public GetDashboard(ops) err = %v, want not found", err)
	}
	if _, err := pc.GetEndpointHistory(ctx, connect.NewRequest(&commonv1.GetEndpointHistoryRequest{Key: "db"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("public history of private-only endpoint err = %v, want not found", err)
	}
	if _, err := pc.GetEndpointHistory(ctx, connect.NewRequest(&commonv1.GetEndpointHistoryRequest{Key: "web"})); err != nil {
		t.Errorf("public history of public endpoint: %v", err)
	}
	dash, err := pc.GetDashboard(ctx, connect.NewRequest(&commonv1.GetDashboardRequest{Key: "status"}))
	if err != nil {
		t.Fatal(err)
	}
	if got := dash.Msg.Dashboard; got.HistoryRange != commonv1.HistoryRange_HISTORY_RANGE_7D || len(got.Sections[0].Endpoints[0].History) != 168 || got.Description != "Public" {
		t.Errorf("dashboard = %v, want its 7d default range and description", got)
	}
	if e := dash.Msg.Dashboard.Sections[0].Endpoints[0]; e.Description != "Site" || len(e.Links) != 1 {
		t.Errorf("endpoint = %v, want its description and link", e)
	}
	// Two hourly rollups inside the newest 4h bar of the 30d range.
	webID := d.Ent.Endpoint.Query().Where(endpoint.Key("web")).OnlyIDX(ctx)
	bar := time.Now().UTC().Truncate(4 * time.Hour)
	d.Ent.Rollup.Create().SetEndpointID(webID).SetResolution(rollup.Resolution1h).SetBucket(bar).
		SetChecks(4).SetSuccesses(4).SetRtSumMs(400).SetRtMinMs(50).SetRtMaxMs(200).ExecX(ctx)
	d.Ent.Rollup.Create().SetEndpointID(webID).SetResolution(rollup.Resolution1h).SetBucket(bar.Add(time.Hour)).
		SetChecks(6).SetSuccesses(5).SetRtSumMs(1400).SetRtMinMs(20).SetRtMaxMs(500).ExecX(ctx)
	dash, err = pc.GetDashboard(ctx, connect.NewRequest(&commonv1.GetDashboardRequest{Key: "status", HistoryRange: commonv1.HistoryRange_HISTORY_RANGE_30D}))
	if err != nil {
		t.Fatal(err)
	}
	hist := dash.Msg.Dashboard.Sections[0].Endpoints[0].History
	if len(hist) != 180 {
		t.Fatalf("requested 30d history has %d buckets, want 180", len(hist))
	}
	if b := hist[len(hist)-1]; b.Checks != 10 || b.Successes != 9 || b.AvgResponseTimeMs != 200 || b.MinResponseTimeMs != 20 || b.MaxResponseTimeMs != 500 {
		t.Errorf("newest 4h bar = %v, want both hourly rollups summed", b)
	}

	privClient := func(groups ...string) privatev1connect.PrivateStatusServiceClient {
		var opts []connect.ClientOption
		if groups != nil {
			tok := viewerToken(t, sessions, groups)
			opts = append(opts, connect.WithInterceptors(connect.UnaryInterceptorFunc(
				func(next connect.UnaryFunc) connect.UnaryFunc {
					return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
						req.Header().Set("Authorization", "Bearer "+tok)
						return next(ctx, req)
					}
				})))
		}
		return privatev1connect.NewPrivateStatusServiceClient(http.DefaultClient, priv.URL, opts...)
	}

	if _, err := privClient().ListDashboards(ctx, connect.NewRequest(&commonv1.ListDashboardsRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("private without token err = %v, want unauthenticated", err)
	}
	for _, c := range []struct {
		groups []string
		want   []string
	}{
		{[]string{"dev"}, []string{"status", "all"}},
		{[]string{"sre"}, []string{"status", "ops", "all"}},
	} {
		list, err := privClient(c.groups...).ListDashboards(ctx, connect.NewRequest(&commonv1.ListDashboardsRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		if got := keys(list.Msg); !equal(got, c.want) {
			t.Errorf("groups %v see %v, want %v", c.groups, got, c.want)
		}
	}
}

func keys(m *commonv1.ListDashboardsResponse) []string {
	var out []string
	for _, d := range m.Dashboards {
		out = append(out, d.Key)
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// An unlisted dashboard has no tab, but its page and its endpoints' badges
// still work.
func TestUnlisted(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	cfg, err := config.Parse([]byte(`
endpoints:
  - { key: web,  url: "http://x", conditions: ["[STATUS] == 200"] }
  - { key: srv, url: "http://y", conditions: ["[STATUS] == 200"] }
dashboards:
  - { key: status,  visibility: public, sections: [{ endpoints: [web] }] }
  - { key: servers, visibility: public, sections: [{ endpoints: [srv] }], unlisted: true }
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle(publicv1connect.NewStatusServiceHandler(NewPublic(d, events.NewBus(d.DSN), sites.New(d, cfg.UI))))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	pc := publicv1connect.NewStatusServiceClient(http.DefaultClient, srv.URL)

	list, err := pc.ListDashboards(ctx, connect.NewRequest(&commonv1.ListDashboardsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if got := keys(list.Msg); len(got) != 1 || got[0] != "status" {
		t.Errorf("dashboards = %v, want [status]", got)
	}
	if _, err := pc.GetDashboard(ctx, connect.NewRequest(&commonv1.GetDashboardRequest{Key: "servers"})); err != nil {
		t.Errorf("GetDashboard(servers): %v", err)
	}
	if _, err := pc.GetEndpointHistory(ctx, connect.NewRequest(&commonv1.GetEndpointHistoryRequest{Key: "srv"})); err != nil {
		t.Errorf("history of an endpoint only on an unlisted dashboard: %v", err)
	}
}

// A paused endpoint stays on its dashboard and keeps its badge, shown as
// paused.
func TestPaused(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	cfg, err := config.Parse([]byte(`
endpoints:
  - { key: srv, token: 0123456789abcdef, paused: true }
dashboards:
  - { key: servers, visibility: public, sections: [{ endpoints: [srv] }] }
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle(publicv1connect.NewStatusServiceHandler(NewPublic(d, events.NewBus(d.DSN), sites.New(d, cfg.UI))))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	pc := publicv1connect.NewStatusServiceClient(http.DefaultClient, srv.URL)

	h, err := pc.GetEndpointHistory(ctx, connect.NewRequest(&commonv1.GetEndpointHistoryRequest{Key: "srv"}))
	if err != nil {
		t.Fatal(err)
	}
	if got := h.Msg.Endpoint.Status; got != commonv1.Status_STATUS_PAUSED {
		t.Errorf("endpoint status = %v, want paused", got)
	}
	dash, err := pc.GetDashboard(ctx, connect.NewRequest(&commonv1.GetDashboardRequest{Key: "servers"}))
	if err != nil {
		t.Fatal(err)
	}
	if g := dash.Msg.Dashboard.Sections; len(g) != 1 || len(g[0].Endpoints) != 1 || g[0].Endpoints[0].Status != commonv1.Status_STATUS_PAUSED {
		t.Errorf("dashboard sections = %v, want srv shown as paused", g)
	}
}

func TestSites(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	cfg, err := config.Parse([]byte(`
ui: { title: Shared, customCss: ".base{}" }
sites:
  - { key: home, hosts: [status.home.test], dashboards: [home] }
  - key: acme
    hosts: [status.acme.test]
    ui: { title: Acme, customCss: ".acme{}" }
    dashboards: [acme, acme-ops]
  - { key: admin, hosts: [admin.test], dashboards: ["*"], private: true, allowedGroups: [admin] }
endpoints:
  - { key: blog, url: "http://x", conditions: ["[STATUS] == 200"] }
  - { key: api, url: "http://y", conditions: ["[STATUS] == 200"] }
dashboards:
  - { key: home,     sections: [{ endpoints: [blog] }] }
  - { key: acme,     sections: [{ endpoints: [api] }], customCss: ".x{}" }
  - { key: acme-ops, sections: [{ endpoints: [api] }], visibility: private }
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle(publicv1connect.NewStatusServiceHandler(NewPublic(d, events.NewBus(d.DSN), sites.New(d, cfg.UI))))
	srv := httptest.NewServer(WithSite(sites.New(d, cfg.UI), mux))
	defer srv.Close()

	client := func(header, value string) publicv1connect.StatusServiceClient {
		return publicv1connect.NewStatusServiceClient(http.DefaultClient, srv.URL,
			connect.WithInterceptors(connect.UnaryInterceptorFunc(
				func(next connect.UnaryFunc) connect.UnaryFunc {
					return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
						if header != "" {
							req.Header().Set(header, value)
						}
						return next(ctx, req)
					}
				})))
	}

	for _, c := range []struct {
		name, header, value string
		want                []string
		title, css          string
	}{
		{"forwarded host", "X-Forwarded-Host", "status.acme.test:443", []string{"acme"}, "Acme", ".base{}\n.acme{}"},
		{"site header", SiteHeader, "acme", []string{"acme"}, "Acme", ".base{}\n.acme{}"},
		{"unknown host falls back to first site", "X-Forwarded-Host", "localhost", []string{"home"}, "Shared", ".base{}"},
	} {
		pc := client(c.header, c.value)
		list, err := pc.ListDashboards(ctx, connect.NewRequest(&commonv1.ListDashboardsRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		if got := keys(list.Msg); !equal(got, c.want) {
			t.Errorf("%s: dashboards = %v, want %v", c.name, got, c.want)
		}
		site, err := pc.GetSiteConfig(ctx, connect.NewRequest(&commonv1.GetSiteConfigRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		if s := site.Msg.Site; s.Title != c.title || s.CustomCss != c.css {
			t.Errorf("%s: title %q css %q, want %q %q", c.name, s.Title, s.CustomCss, c.title, c.css)
		}
		// acme lists acme-ops; home has only public dashboards.
		if got, want := site.Msg.Site.HasPrivate, c.title == "Acme"; got != want {
			t.Errorf("%s: hasPrivate = %v, want %v", c.name, got, want)
		}
	}

	// Another site's dashboards and endpoints don't exist here.
	home := client(SiteHeader, "home")
	if _, err := home.GetDashboard(ctx, connect.NewRequest(&commonv1.GetDashboardRequest{Key: "acme"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("home GetDashboard(acme) err = %v, want not found", err)
	}
	if _, err := home.GetEndpointHistory(ctx, connect.NewRequest(&commonv1.GetEndpointHistoryRequest{Key: "api"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("home history of acme endpoint err = %v, want not found", err)
	}

	acme, err := client(SiteHeader, "acme").GetDashboard(ctx, connect.NewRequest(&commonv1.GetDashboardRequest{Key: "acme"}))
	if err != nil {
		t.Fatal(err)
	}
	if got := acme.Msg.Dashboard.CustomCss; got != ".x{}" {
		t.Errorf("acme dashboard css = %q", got)
	}

	// The private admin site shows nothing publicly, and everything to its
	// groups on the private port.
	list, err := client(SiteHeader, "admin").ListDashboards(ctx, connect.NewRequest(&commonv1.ListDashboardsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if got := keys(list.Msg); len(got) != 0 {
		t.Errorf("public admin site lists %v, want nothing", got)
	}
	privMux := http.NewServeMux()
	sessions := session.New(d)
	privMux.Handle(privatev1connect.NewPrivateStatusServiceHandler(NewPrivate(d, events.NewBus(d.DSN), sites.New(d, cfg.UI), sessions),
		connect.WithInterceptors(auth.NewInterceptor(secret, sessions))))
	priv := httptest.NewServer(WithSite(sites.New(d, cfg.UI), privMux))
	defer priv.Close()
	for _, c := range []struct {
		groups []string
		want   []string
	}{
		{[]string{"admin"}, []string{"home", "acme", "acme-ops"}},
		{[]string{"dev"}, nil},
	} {
		tok := viewerToken(t, sessions, c.groups)
		pc := privatev1connect.NewPrivateStatusServiceClient(http.DefaultClient, priv.URL,
			connect.WithInterceptors(connect.UnaryInterceptorFunc(
				func(next connect.UnaryFunc) connect.UnaryFunc {
					return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
						req.Header().Set("Authorization", "Bearer "+tok)
						req.Header().Set(SiteHeader, "admin")
						return next(ctx, req)
					}
				})))
		list, err := pc.ListDashboards(ctx, connect.NewRequest(&commonv1.ListDashboardsRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		if got := keys(list.Msg); !equal(got, c.want) {
			t.Errorf("admin site, groups %v: %v, want %v", c.groups, got, c.want)
		}
	}
}

// A dashboard shows its sections in order, with each section's endpoints in
// the order listed. Disabled endpoints are skipped, and a section left
// without endpoints is omitted.
func TestDashboardSections(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	cfg, err := config.Parse([]byte(`
endpoints:
  - { key: site, url: "https://a", conditions: ["[STATUS] == 200"] }
  - { key: cdn, url: "https://b", conditions: ["[STATUS] == 200"] }
  - { key: db, url: "tcp://db:1", conditions: ["[CONNECTED] == true"] }
  - { key: old, url: "https://c", conditions: ["[STATUS] == 200"], enabled: false }
  - { key: older, url: "https://d", conditions: ["[STATUS] == 200"], enabled: false }
dashboards:
  - key: main
    sections:
      - { title: Web, endpoints: [site, cdn] }
      - { title: Gone, endpoints: [old] }
      - { endpoints: [db, older] }
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle(publicv1connect.NewStatusServiceHandler(NewPublic(d, events.NewBus(d.DSN), sites.New(d, cfg.UI))))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	pc := publicv1connect.NewStatusServiceClient(http.DefaultClient, srv.URL)

	res, err := pc.GetDashboard(ctx, connect.NewRequest(&commonv1.GetDashboardRequest{Key: "main"}))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, sec := range res.Msg.Dashboard.Sections {
		var keys []string
		for _, e := range sec.Endpoints {
			keys = append(keys, e.Key)
		}
		got = append(got, fmt.Sprintf("%s:%v", sec.Title, keys))
	}
	if want := []string{"Web:[site cdn]", ":[db]"}; !slices.Equal(got, want) {
		t.Errorf("sections = %v, want %v", got, want)
	}
}

// viewerToken starts a session for alice with groups and mints a token for it.
func viewerToken(t *testing.T, sessions *session.Store, groups []string) string {
	t.Helper()
	id, _, err := sessions.Create(context.Background(), session.User{Subject: "alice", Name: "Alice", Groups: groups}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	tok, err := auth.Mint(secret, id, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestPublicError(t *testing.T) {
	for in, want := range map[string]string{
		`Get "https://10.0.0.5/health?token=s3cret": dial tcp 10.0.0.5:443: connect: connection refused`:          "connection refused",
		`Get "https://api.internal/": context deadline exceeded (Client.Timeout exceeded while awaiting headers)`: "timeout",
		`dial tcp: lookup db.internal on 10.96.0.10:53: no such host`:                                             "DNS lookup failed",
		`Get "https://x/": tls: failed to verify certificate: x509: certificate has expired`:                      "TLS certificate error",
		`[BODY].status needs numbers, got "secret-value" and "1"`:                                                 "check failed",
	} {
		if got := publicError(in); got != want {
			t.Errorf("publicError(%q) = %q, want %q", in, got, want)
		}
	}
	if got := (&Service{access: viewerAccess}).resultError("raw"); got != "raw" {
		t.Errorf("private port should keep the raw error, got %q", got)
	}
}

// An endpoint in a maintenance window shows as under maintenance, and its
// dashboard lists the windows in progress or starting within a week.
func TestMaintenance(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	now := time.Now().UTC()
	at := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	cfg, err := config.Parse([]byte(`
endpoints:
  - { key: api, url: "https://api.test", conditions: ["[STATUS] == 200"] }
  - { key: web, url: "https://web.test", conditions: ["[STATUS] == 200"] }
  - { key: other, url: "https://other.test", conditions: ["[STATUS] == 200"] }
dashboards:
  - { key: main, sections: [{ endpoints: [api, web] }] }
  - { key: other, sections: [{ endpoints: [other] }] }
maintenance:
  - { key: now, title: Database upgrade, endpoints: [api], start: "` + at(-time.Hour) + `" }
  - { key: soon, endpoints: [web], start: "` + at(48*time.Hour) + `", duration: 1h }
  - { key: later, endpoints: [web], start: "` + at(10*24*time.Hour) + `", duration: 1h }
  - { key: elsewhere, endpoints: [other], start: "` + at(time.Hour) + `", duration: 1h }
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle(publicv1connect.NewStatusServiceHandler(NewPublic(d, events.NewBus(d.DSN), sites.New(d, cfg.UI))))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	pc := publicv1connect.NewStatusServiceClient(http.DefaultClient, srv.URL)

	dash, err := pc.GetDashboard(ctx, connect.NewRequest(&commonv1.GetDashboardRequest{Key: "main"}))
	if err != nil {
		t.Fatal(err)
	}
	status := map[string]commonv1.Status{}
	for _, g := range dash.Msg.Dashboard.Sections {
		for _, e := range g.Endpoints {
			status[e.Key] = e.Status
		}
	}
	if status["api"] != commonv1.Status_STATUS_MAINTENANCE || status["web"] == commonv1.Status_STATUS_MAINTENANCE {
		t.Errorf("statuses = %v, want only api under maintenance", status)
	}
	var keys []string
	for _, n := range dash.Msg.Dashboard.Maintenance {
		keys = append(keys, fmt.Sprintf("%s:%v", n.Key, n.EndpointKeys))
	}
	if want := []string{"now:[api]", "soon:[web]"}; !slices.Equal(keys, want) {
		t.Errorf("notices = %v, want %v", keys, want)
	}
	if n := dash.Msg.Dashboard.Maintenance[0]; n.Title != "Database upgrade" || n.End != nil {
		t.Errorf("first notice = %v, want the titled open window", n)
	}

	h, err := pc.GetEndpointHistory(ctx, connect.NewRequest(&commonv1.GetEndpointHistoryRequest{Key: "web"}))
	if err != nil {
		t.Fatal(err)
	}
	if m := h.Msg.Maintenance; len(m) != 1 || m[0].Key != "soon" {
		t.Errorf("endpoint notices = %v, want soon", m)
	}
}

// A config without dashboards gets one that shows every enabled top-level
// endpoint, including ones made through the admin API after the config.
func TestImplicitDashboard(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	cfg, err := config.Parse([]byte(`
endpoints:
  - { key: web, name: Web, url: "https://a", conditions: ["[STATUS] == 200"] }
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	d.Ent.Endpoint.Create().SetKey("api").SetName("API").SetType("http").SetIntervalSeconds(60).
		SetSpec([]byte("{}")).SetSource("api").ExecX(ctx)
	d.Ent.Endpoint.Create().SetKey("acme-web").SetName("Acme").SetType("http").SetIntervalSeconds(60).
		SetSpec([]byte("{}")).SetSource("api").SetSite("acme").ExecX(ctx)
	mux := http.NewServeMux()
	mux.Handle(publicv1connect.NewStatusServiceHandler(NewPublic(d, events.NewBus(d.DSN), sites.New(d, cfg.UI))))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	pc := publicv1connect.NewStatusServiceClient(http.DefaultClient, srv.URL)

	res, err := pc.GetDashboard(ctx, connect.NewRequest(&commonv1.GetDashboardRequest{Key: "default"}))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, sec := range res.Msg.Dashboard.Sections {
		for _, e := range sec.Endpoints {
			got = append(got, sec.Title+":"+e.Key)
		}
	}
	if want := []string{":api", ":web"}; !slices.Equal(got, want) {
		t.Errorf("default dashboard shows %v, want %v", got, want)
	}
	if _, err := pc.GetEndpointHistory(ctx, connect.NewRequest(&commonv1.GetEndpointHistoryRequest{Key: "api"})); err != nil {
		t.Errorf("history of an API endpoint on the default dashboard: %v", err)
	}
}
