package config

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseDuration(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"30s": 30 * time.Second,
		"14d": 14 * 24 * time.Hour,
		"2w":  14 * 24 * time.Hour,
		"2y":  730 * 24 * time.Hour,
		"0":   0,
		"":    0,
	} {
		got, err := ParseDuration(in)
		if err != nil || got != want {
			t.Errorf("ParseDuration(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if _, err := ParseDuration("3x"); err == nil {
		t.Error("expected error for 3x")
	}
}

func TestExampleConfig(t *testing.T) {
	t.Setenv("ARGUS_DB_DSN", "postgres://x")
	raw, err := os.ReadFile("../../../../argus.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	c, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if c.Storage.DSN != "postgres://x" {
		t.Errorf("env not expanded: %q", c.Storage.DSN)
	}
	if len(c.Endpoints) == 0 || c.Endpoints[0].Type != "http" || c.Endpoints[0].Method != "GET" {
		t.Errorf("defaults not applied: %+v", c.Endpoints[0])
	}
}

func TestDefaultsAndValidation(t *testing.T) {
	c, err := Parse([]byte(`
endpoints:
  - { key: a, url: "https://a", conditions: ["[STATUS] == 200"] }
  - { key: b, url: "tcp://b:1", conditions: ["[CONNECTED] == true"] }
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Dashboards) != 1 || c.Dashboards[0].Visibility != "public" {
		t.Errorf("want one implicit public dashboard, got %+v", c.Dashboards)
	}
	if c.Endpoints[1].Type != "tcp" {
		t.Errorf("type not inferred from tcp:// url: %q", c.Endpoints[1].Type)
	}
	if c.Dashboards[0].DefaultRange != "90d" {
		t.Errorf("defaultRange = %q, want 90d", c.Dashboards[0].DefaultRange)
	}
	if c.Server.SessionTTL.D() != 8*time.Hour {
		t.Errorf("sessionTtl = %v, want 8h", c.Server.SessionTTL.D())
	}
	if c, err := Parse([]byte("server: { sessionTtl: 1d }\n")); err != nil {
		t.Error(err)
	} else if c.Server.SessionTTL.D() != 24*time.Hour {
		t.Errorf("sessionTtl: 1d parsed as %v", c.Server.SessionTTL.D())
	}

	_, err = Parse([]byte(`
endpoints:
  - { key: Bad Key, url: "", conditions: [] }
  - { key: dup, url: "x", conditions: ["a == b"] }
  - { key: dup, url: "x", conditions: ["a == b"] }
  - { key: linked, url: "x", conditions: ["a == b"], links: [{ name: Runbook }] }
dashboards:
  - { key: d, visibility: secret, sections: [{ endpoints: [nope] }], defaultRange: 2d }
`))
	if err == nil {
		t.Fatal("expected validation errors")
	}
	for _, want := range []string{"key must match", "url is required", "at least one condition", "duplicate key", "visibility must be", "unknown endpoint", "defaultRange must be", "links[0]: name and url"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err, want)
		}
	}

	if _, err := Parse([]byte("nope: 1\n")); err == nil {
		t.Error("unknown fields should be rejected")
	}
}

func TestPushEndpoints(t *testing.T) {
	c, err := Parse([]byte(`
endpoints:
  - { key: backup, interval: 24h, token: 0123456789abcdef }
  - { key: often, interval: 1m, token: 0123456789abcdef, grace: 10s }
`))
	if err != nil {
		t.Fatal(err)
	}
	if e := c.Endpoints[0]; e.Type != "push" || e.Grace.D() != 5*time.Minute {
		t.Errorf("backup: type %q grace %v, want push and the 5m cap", e.Type, e.Grace.D())
	}
	if e := c.Endpoints[1]; e.Grace.D() != 10*time.Second {
		t.Errorf("often: grace %v, want the configured 10s", e.Grace.D())
	}
	c, err = Parse([]byte(`
endpoints:
  - { key: fast, type: push, interval: 2m, token: 0123456789abcdef }
`))
	if err != nil {
		t.Fatal(err)
	}
	if g := c.Endpoints[0].Grace.D(); g != time.Minute {
		t.Errorf("grace %v, want half the interval", g)
	}

	_, err = Parse([]byte(`
endpoints:
  - { key: short, type: push, token: abc }
  - { key: urled, type: push, token: 0123456789abcdef, url: "https://x" }
  - { key: conds, type: push, token: 0123456789abcdef, conditions: ["[STATUS] == 200"] }
  - { key: http, url: "https://x", conditions: ["[STATUS] == 200"], token: 0123456789abcdef }
`))
	if err == nil {
		t.Fatal("expected validation errors")
	}
	for _, want := range []string{"(short): push endpoints need a token", "(urled): push endpoints have no url", "(conds): push endpoints have no conditions", "(http): token is only for push"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err, want)
		}
	}
}

func TestAlertTargets(t *testing.T) {
	c, err := Parse([]byte(`
smtp: { host: smtp.test, from: "Argus <argus@acme.test>" }
alertTargets:
  - { key: hook, type: webhook, url: https://hooks.test }
  - { key: ops, type: email, to: [ops@acme.test] }
endpoints:
  - { key: a, url: "https://a", conditions: ["[STATUS] == 200"], alerts: [{ target: hook }, { target: ops }] }
sites:
  - key: acme
    dashboards: ["*"]
    alertTargets: [{ key: acme-chat, type: discord, url: https://discord.test/x }]
    endpoints:
      - { key: b, url: "https://b", conditions: ["[STATUS] == 200"], alerts: [{ target: hook }, { target: acme-chat }] }
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.SMTP.Port != 587 {
		t.Errorf("smtp port default not applied: %+v", c.SMTP)
	}
	if len(c.AlertTargets) != 3 || c.AlertTargets[2].Site != "acme" {
		t.Errorf("site targets not flattened: %+v", c.AlertTargets)
	}

	_, err = Parse([]byte(`
smtp: { host: smtp.test, from: "not an address" }
alertTargets:
  - { key: chat, type: slack }
  - { key: page, type: pagerduty }
  - { key: chat, type: discord, url: https://discord.test/x }
sites:
  - key: acme
    dashboards: ["*"]
    alertTargets: [{ key: acme-chat, type: discord, url: https://discord.test/x }]
endpoints:
  - { key: a, url: "https://a", conditions: ["[STATUS] == 200"], alerts: [{ target: nope }, { target: acme/acme-chat }, {}] }
`))
	if err == nil {
		t.Fatal("expected validation errors")
	}
	for _, want := range []string{
		"(chat): url must be an http(s) URL",
		"(page): type must be one of",
		"(chat): duplicate key",
		`smtp: from "not an address"`,
		`unknown alert target "nope"`,
		`alert target "acme/acme-chat" belongs to site acme`,
		"alert target is required",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err, want)
		}
	}

	_, err = Parse([]byte(`
alertTargets: [{ key: ops, type: email, to: [ops@acme.test] }]
`))
	if err == nil || !strings.Contains(err.Error(), "email targets need smtp") {
		t.Errorf("email target without smtp: %v", err)
	}
}

func TestSites(t *testing.T) {
	const eps = `
endpoints:
  - { key: a, url: "https://a", conditions: ["[STATUS] == 200"] }
`
	c, err := Parse([]byte(eps + `
ui: { title: Base, homeUrl: https://base, footerLinks: [{ name: Privacy, url: /privacy }], hidePoweredBy: true }
dashboards: [{ key: one, sections: [{ endpoints: [a] }] }, { key: two, sections: [{ endpoints: [a] }] }]
sites:
  - { key: first, dashboards: [one] }
  - { key: second, hosts: [Status.Example.com], ui: { title: Second, hidePoweredBy: false }, dashboards: [two] }
`))
	if err != nil {
		t.Fatal(err)
	}
	s := c.SiteByKey("second")
	if !slices.Equal(s.Hosts, []string{"status.example.com"}) {
		t.Errorf("hosts = %v, want normalized", s.Hosts)
	}
	if s.UI.Title != "Second" || s.UI.HomeURL != "https://base" || len(s.UI.FooterLinks) != 1 {
		t.Errorf("ui = %+v, want merged over the top level", s.UI)
	}
	if s.OwnUI.Title != "Second" || s.OwnUI.HomeURL != "" {
		t.Errorf("own ui = %+v, want the site's overrides only", s.OwnUI)
	}
	if *s.UI.HidePoweredBy || !*c.SiteByKey("first").UI.HidePoweredBy {
		t.Error("a site's hidePoweredBy should override the top level's")
	}

	all, err := Parse([]byte(eps + `
dashboards: [{ key: one, sections: [{ endpoints: [a] }] }, { key: two, sections: [{ endpoints: [a] }] }]
sites: [{ key: a, dashboards: [one] }, { key: admin, hosts: [x], dashboards: ["*"], private: true }]
`))
	if err != nil {
		t.Fatal(err)
	}
	if got := all.SiteByKey("admin"); len(got.Dashboards) != 2 || !got.AllDashboards {
		t.Errorf(`"*" expanded to %v (all %v), want both dashboards`, got.Dashboards, got.AllDashboards)
	}

	implicit, err := Parse([]byte(eps))
	if err != nil {
		t.Fatal(err)
	}
	if len(implicit.Sites) != 1 || len(implicit.Sites[0].Dashboards) != 1 || !implicit.Sites[0].TopLevelDashboards {
		t.Errorf("want one implicit site with every dashboard, listing top-level API ones too, got %+v", implicit.Sites)
	}

	for name, cfg := range map[string]string{
		"second site without hosts": `
dashboards: [{ key: one, sections: [{ endpoints: [a] }] }, { key: two, sections: [{ endpoints: [a] }] }]
sites: [{ key: a, dashboards: [one] }, { key: b, dashboards: [two] }]`,
		"duplicate host": `
dashboards: [{ key: one, sections: [{ endpoints: [a] }] }]
sites: [{ key: a, hosts: [x], dashboards: [one] }, { key: b, hosts: [x], dashboards: [one] }]`,
		"dashboard on no site": `
dashboards: [{ key: one, sections: [{ endpoints: [a] }] }, { key: two, sections: [{ endpoints: [a] }] }]
sites: [{ key: a, dashboards: [one] }]`,
		"allowedGroups on a public site": `
dashboards: [{ key: one, sections: [{ endpoints: [a] }] }]
sites: [{ key: a, dashboards: [one], allowedGroups: [x] }]`,
		"unknown dashboard": `
dashboards: [{ key: one, sections: [{ endpoints: [a] }] }]
sites: [{ key: a, dashboards: [one, nope] }]`,
		"publicOnly on a private site": `
dashboards: [{ key: one, sections: [{ endpoints: [a] }] }]
sites: [{ key: a, dashboards: [one] }, { key: b, hosts: [x], private: true, publicOnly: true }]`,
		"publicOnly on the first site": `
dashboards: [{ key: one, sections: [{ endpoints: [a] }] }]
sites: [{ key: a, dashboards: [one], publicOnly: true }, { key: b, hosts: [x] }]`,
	} {
		if _, err := Parse([]byte(eps + cfg)); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if _, err := Parse([]byte(eps + `
dashboards: [{ key: one, sections: [{ endpoints: [a] }] }]
sites: [{ key: a, dashboards: [one] }, { key: b, hosts: [x], publicOnly: true }]`)); err != nil {
		t.Errorf("publicOnly on a later site: %v", err)
	}
}

func TestDashboardCSSFile(t *testing.T) {
	f := t.TempDir() + "/d.css"
	if err := os.WriteFile(f, []byte(".d{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Parse([]byte(`
endpoints:
  - { key: a, url: "https://a", conditions: ["[STATUS] == 200"] }
dashboards:
  - { key: one, sections: [{ endpoints: [a] }], customCss: ".inline{}", customCssFile: ` + f + ` }
`))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.DashboardByRef("one").CustomCSS; got != ".inline{}\n.d{}" {
		t.Errorf("dashboard css = %q", got)
	}
	if _, err := Parse([]byte(`
endpoints:
  - { key: a, url: "https://a", conditions: ["[STATUS] == 200"] }
dashboards:
  - { key: one, sections: [{ endpoints: [a] }], customCssFile: /nonexistent.css }
`)); err == nil || !strings.Contains(err.Error(), "dashboards[0]") {
		t.Errorf("missing file: err = %v, want one naming dashboards[0]", err)
	}
}

func TestSiteCSSFile(t *testing.T) {
	f := t.TempDir() + "/site.css"
	if err := os.WriteFile(f, []byte(".site{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Parse([]byte(`
endpoints:
  - { key: a, url: "https://a", conditions: ["[STATUS] == 200"] }
ui: { customCss: ".base{}" }
sites:
  - { key: s, dashboards: ["*"], ui: { customCss: ".inline{}", customCssFile: ` + f + ` } }
`))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.SiteByKey("s").UI.CustomCSS; got != ".base{}\n.inline{}\n.site{}" {
		t.Errorf("site css = %q", got)
	}
}

func TestNestedSites(t *testing.T) {
	c, err := Parse([]byte(`
endpoints:
  - { key: db, url: "tcp://db:5432", conditions: ["[CONNECTED] == true"] }
dashboards:
  - { key: infra, sections: [{ title: Infra, endpoints: [db] }] }
sites:
  - key: home
    endpoints:
      - { key: example-web, url: "https://a", conditions: ["[STATUS] == 200"] }
    dashboards:
      - { key: home, sections: [{ title: Sites, endpoints: [example-web] }, { endpoints: [db] }] }
      - infra
  - key: acme
    hosts: [acme.test]
    endpoints:
      - { key: acme-web, url: "https://b", conditions: ["[STATUS] == 200"] }
    dashboards:
      - { key: acme, sections: [{ endpoints: [acme-web] }] }
`))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.SiteByKey("home").Dashboards; !slices.Equal(got, []string{"home/home", "infra"}) {
		t.Errorf("home dashboards = %v", got)
	}
	owner := map[string]string{}
	for _, e := range c.Endpoints {
		owner[e.Key] = e.Site
	}
	for _, d := range c.Dashboards {
		owner["dashboard "+d.Key] = d.Site
	}
	for k, want := range map[string]string{
		"example-web": "home", "acme-web": "acme", "db": "",
		"dashboard home": "home", "dashboard acme": "acme", "dashboard infra": "",
	} {
		if owner[k] != want {
			t.Errorf("%s is owned by %q, want %q", k, owner[k], want)
		}
	}

	for name, cfg := range map[string]string{
		"section with an unknown endpoint": `
endpoints: [{ key: db, url: "tcp://db:1", conditions: ["[CONNECTED] == true"] }]
sites: [{ key: a, dashboards: [{ key: d, sections: [{ endpoints: [nope] }] }] }]`,
		"duplicate key in a site": `
sites:
  - key: a
    endpoints:
      - { key: x, url: "https://a", conditions: ["[STATUS] == 200"] }
      - { key: x, url: "https://b", conditions: ["[STATUS] == 200"] }
    dashboards: [{ key: da, sections: [{ endpoints: [x] }] }]`,
		"unknown field in a nested dashboard": `
endpoints: [{ key: e, url: "https://a", conditions: ["[STATUS] == 200"] }]
dashboards: [{ key: top, sections: [{ endpoints: [e] }] }]
sites: [{ key: a, dashboards: [top, { key: d, sectons: [{ endpoints: [e] }] }] }]`,
	} {
		_, err := Parse([]byte(cfg))
		if err == nil {
			t.Errorf("%s: want an error", name)
		} else {
			t.Logf("%s: %v", name, err)
		}
	}
}

func TestSections(t *testing.T) {
	c, err := Parse([]byte(`
endpoints:
  - { key: site, url: "https://a", conditions: ["[STATUS] == 200"] }
  - { key: cdn, url: "https://b", conditions: ["[STATUS] == 200"] }
  - { key: db, url: "tcp://db:1", conditions: ["[CONNECTED] == true"] }
dashboards:
  - key: one
    sections:
      - { title: Web, endpoints: [cdn, site] }
      - { endpoints: [db] }
`))
	if err != nil {
		t.Fatal(err)
	}
	got := c.DashboardByRef("one").Sections
	if len(got) != 2 || got[0].Title != "Web" || !slices.Equal(got[0].Endpoints, []string{"cdn", "site"}) || got[1].Title != "" {
		t.Errorf("sections = %+v", got)
	}

	implicit, err := Parse([]byte(`
endpoints:
  - { key: site, url: "https://a", conditions: ["[STATUS] == 200"] }
  - { key: cdn, url: "https://b", conditions: ["[STATUS] == 200"] }
`))
	if err != nil {
		t.Fatal(err)
	}
	if d := implicit.Dashboards[0]; !d.TopLevelEndpoints || len(d.Sections) != 0 {
		t.Errorf("implicit dashboard = %+v, want every top-level endpoint and no sections", d)
	}
	if _, err := Parse([]byte("ui: { title: X }\nendpoints: []\n")); err != nil {
		t.Errorf("config without endpoints or dashboards: %v", err)
	}

	const eps = `
endpoints:
  - { key: site, url: "https://a", conditions: ["[STATUS] == 200"] }
`
	for name, c := range map[string]struct{ cfg, want string }{
		"empty section": {eps + `
dashboards: [{ key: one, sections: [{ title: Web }] }]`, "sections[0]: endpoints is required"},
		"endpoint in two sections": {eps + `
dashboards: [{ key: one, sections: [{ endpoints: [site] }, { endpoints: [site] }] }]`, "already on the dashboard"},
	} {
		_, err := Parse([]byte(c.cfg))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want it to mention %q", name, err, c.want)
		}
	}
}

func TestSiteField(t *testing.T) {
	c, err := ParseFiles(File{Name: "base.yaml", Data: []byte(`
sites: [{ key: acme, hosts: [acme.test], dashboards: [] }]
`)}, File{Name: "editor.yaml", Data: []byte(`
endpoints: [{ key: a, site: acme, url: "https://a", conditions: ["[STATUS] == 200"] }]
dashboards: [{ key: main, site: acme, sections: [{ endpoints: [a] }] }]
`)})
	if err != nil {
		t.Fatal(err)
	}
	if c.Endpoints[0].Site != "acme" || !slices.Equal(c.SiteByKey("acme").Dashboards, []string{"acme/main"}) {
		t.Errorf("endpoint site %q, site dashboards %v", c.Endpoints[0].Site, c.SiteByKey("acme").Dashboards)
	}

	_, err = Parse([]byte(`
sites:
  - key: acme
    dashboards: ["*"]
    endpoints: [{ key: a, site: other, url: "https://a", conditions: ["[STATUS] == 200"] }]
`))
	if err == nil || !strings.Contains(err.Error(), `site is "other", but it's nested under site acme`) {
		t.Errorf("conflicting site: %v", err)
	}
	_, err = Parse([]byte(`
endpoints: [{ key: a, site: nope, url: "https://a", conditions: ["[STATUS] == 200"] }]
`))
	if err == nil || !strings.Contains(err.Error(), `unknown site "nope"`) {
		t.Errorf("unknown site: %v", err)
	}
}

func TestNetwork(t *testing.T) {
	c, err := Parse([]byte("server:\n  network:\n    restricted: true\n    allowCIDRs: [10.8.0.0/16]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if g, err := c.Server.Network.Guard(); g == nil || err != nil {
		t.Errorf("guard = %v, %v", g, err)
	}
	if _, err := Parse([]byte("server:\n  network:\n    restricted: true\n    denyCIDRs: [10.0.0.0/33]\n")); err == nil || !strings.Contains(err.Error(), "denyCIDRs") {
		t.Errorf("invalid CIDR: %v", err)
	}
	var open Network
	if g, _ := open.Guard(); g != nil {
		t.Error("guard without restricted mode")
	}
}

func TestSubscribers(t *testing.T) {
	const smtp = "smtp: { host: mail.test, from: status@acme.test }\n"
	ok := []string{
		smtp + "sites:\n  - { key: acme, hosts: [status.acme.test], dashboards: [{ key: main }], subscribers: { email: true } }\n",
		smtp + "server: { publicUrl: \"https://status.acme.test\" }\nsubscribers: { email: true }\n",
		"subscribers: {}\n",
	}
	for _, in := range ok {
		if _, err := Parse([]byte(in)); err != nil {
			t.Errorf("%s: %v", in, err)
		}
	}
	bad := []struct{ in, want string }{
		{"sites:\n  - { key: acme, hosts: [status.acme.test], subscribers: { email: true } }\n", "sites[0] (acme): subscribers.email needs smtp"},
		{smtp + "sites:\n  - { key: acme, subscribers: { email: true } }\n", "subscribers.email needs the site's hosts or server.publicUrl"},
		{smtp + "subscribers: { email: true }\n", "subscribers.email needs the site's hosts"},
		{smtp + "sites:\n  - { key: acme, hosts: [a.test], private: true, subscribers: { email: true } }\n", "a private site can't have subscribers"},
		{smtp + "server: { publicUrl: status.acme.test }\n", "server.publicUrl"},
	}
	for _, c := range bad {
		_, err := Parse([]byte(c.in))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.in, err, c.want)
		}
	}
	// The implicit site takes the top-level setting and is named by it.
	cfg, err := Parse([]byte(smtp + "server: { publicUrl: \"https://status.acme.test\" }\nsubscribers: { email: true }\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Sites[0].Subscribers.Email {
		t.Error("the implicit site doesn't take email subscribers")
	}
	if _, err := Parse([]byte(smtp + "subscribers: { email: true }\n")); err == nil || strings.Contains(err.Error(), "sites[0]") {
		t.Errorf("err = %v, want it to name the top-level subscribers", err)
	}
}
