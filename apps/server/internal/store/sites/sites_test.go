package sites

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/ArnoldVanN/argus/apps/server/ent/dashboard"
	"github.com/ArnoldVanN/argus/apps/server/ent/site"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/jobs"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/testdb"
)

func TestStore(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()

	cfg, err := config.Parse([]byte(`
ui: { title: Base, homeUrl: https://base, customCss: ".base{}", hidePoweredBy: true }
endpoints:
  - { key: a, url: "https://a", conditions: ["[STATUS] == 200"] }
dashboards: [{ key: one, sections: [{ endpoints: [a] }] }, { key: two, sections: [{ endpoints: [a] }] }]
sites:
  - { key: first, dashboards: [one] }
  - { key: second, hosts: [Status.Example.com], ui: { title: Second, customCss: ".site{}", hidePoweredBy: false }, dashboards: [two] }
  - { key: admin, hosts: [admin.test], dashboards: ["*"], private: true }
`))
	if err != nil {
		t.Fatal(err)
	}

	// Before the first sync, a default site lists every dashboard.
	empty := New(d, cfg.UI)
	if s, err := empty.ForHost(ctx, "anything"); err != nil || s.Key != "default" {
		t.Fatalf("before sync: %+v, %v; want the default site", s, err)
	}

	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	// An API-owned site and dashboard, as the write API will create them.
	d.Ent.Dashboard.Create().SetKey("studio").SetTitle("Studio").
		SetVisibility(dashboard.VisibilityPublic).SetPosition(0).SetSite("studio").
		SetSource(dashboard.SourceAPI).ExecX(ctx)
	d.Ent.Site.Create().SetKey("studio").SetPosition(1000).SetHosts([]string{"status.game.test"}).
		SetDashboards([]string{"studio/studio"}).SetUI([]byte(`{"title":"Game"}`)).SetSource(site.SourceAPI).ExecX(ctx)
	// API dashboards the sites' lists omit: one naming a config site, one
	// naming the API site, and one at the top level.
	d.Ent.Dashboard.Create().SetKey("studio-extra").SetTitle("Studio extra").
		SetVisibility(dashboard.VisibilityPublic).SetPosition(0).SetSite("studio").
		SetSource(dashboard.SourceAPI).ExecX(ctx)
	d.Ent.Dashboard.Create().SetKey("extra").SetTitle("Extra").
		SetVisibility(dashboard.VisibilityPublic).SetPosition(0).SetSite("second").
		SetSource(dashboard.SourceAPI).ExecX(ctx)
	d.Ent.Dashboard.Create().SetKey("loose").SetTitle("Loose").
		SetVisibility(dashboard.VisibilityPublic).SetPosition(0).
		SetSource(dashboard.SourceAPI).ExecX(ctx)

	st := New(d, cfg.UI)
	get := func(host string) *Site {
		t.Helper()
		s, err := st.ForHost(ctx, host)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}

	s := get("status.example.com:443")
	if s.Key != "second" || s.UI.Title != "Second" || s.UI.HomeURL != "https://base" {
		t.Errorf("second = %+v, want its own title over the base ui", s)
	}
	if !slices.Equal(s.Dashboards, []string{"two", "second/extra"}) {
		t.Errorf("second lists %v, want its own list, then the dashboard naming it", s.Dashboards)
	}
	if s.UI.CustomCSS != ".base{}\n.site{}" {
		t.Errorf("second css = %q, want base then own", s.UI.CustomCSS)
	}
	if *s.UI.HidePoweredBy {
		t.Error("a site's hidePoweredBy should override the top level's")
	}
	if s := get("elsewhere"); s.Key != "first" || !*s.UI.HidePoweredBy {
		t.Errorf("unknown host got %+v, want the first site", s)
	}
	if s := get("elsewhere"); !slices.Equal(s.Dashboards, []string{"one"}) {
		t.Errorf("first lists %v, want only its own list: top-level dashboards need listing on a config site", s.Dashboards)
	}
	if s := get("status.game.test"); s.Key != "studio" || s.UI.Title != "Game" || s.UI.HomeURL != "https://base" {
		t.Errorf("API site = %+v, want studio with the base ui merged in", s)
	}
	if s := get("status.game.test"); !slices.Equal(s.Dashboards, []string{"studio/studio", "studio/studio-extra"}) {
		t.Errorf("API site lists %v, want its own list, then the dashboard naming it", s.Dashboards)
	}
	if s := get("admin.test"); len(s.Dashboards) != 6 {
		t.Errorf(`"*" site lists %v, want every dashboard including the API's`, s.Dashboards)
	}

	ask := st.AskHandler()
	for _, tc := range []struct {
		method, target string
		want           int
	}{
		{"GET", "/tls/ask?domain=status.example.com", http.StatusOK},
		{"GET", "/tls/ask?domain=STATUS.GAME.TEST", http.StatusOK}, // API site
		{"GET", "/tls/ask?domain=elsewhere.test", http.StatusNotFound},
		{"GET", "/tls/ask", http.StatusBadRequest},
		{"POST", "/tls/ask?domain=status.example.com", http.StatusMethodNotAllowed},
	} {
		rec := httptest.NewRecorder()
		ask.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.target, nil))
		if rec.Code != tc.want {
			t.Errorf("%s %s = %d, want %d", tc.method, tc.target, rec.Code, tc.want)
		}
	}

	// Without sites in the config, the implicit default site lists the
	// config's dashboards and the top-level API ones, not every studio's.
	plain, err := config.Parse([]byte(`
endpoints:
  - { key: a, url: "https://a", conditions: ["[STATUS] == 200"] }
dashboards: [{ key: one, sections: [{ endpoints: [a] }] }]
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, plain, 1, "test"); err != nil {
		t.Fatal(err)
	}
	st.Invalidate()
	if s := get("elsewhere"); s.Key != "default" || !slices.Equal(s.Dashboards, []string{"one", "loose"}) {
		t.Errorf("implicit default lists %v, want the config's dashboard, then the top-level API one", s.Dashboards)
	}
	if s := get("status.game.test"); s.Key != "studio" {
		t.Errorf("API site gone after config sync: got %s", s.Key)
	}
	if s, _ := st.ByKey(ctx, "second"); s != nil {
		t.Error("site removed from the config is still served")
	}
}
