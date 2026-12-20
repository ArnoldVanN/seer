package config

import (
	"slices"
	"strings"
	"testing"
)

// Two sites can use the same keys. A bare key names the site's own item
// first, then the top-level one, and site/key names another site's.
func TestSiteScopedKeys(t *testing.T) {
	c, err := Parse([]byte(`
endpoints:
  - { key: web, url: "https://top", conditions: ["[STATUS] == 200"] }
  - { key: db, url: "tcp://db:5432", conditions: ["[CONNECTED] == true"] }
alertTargets: [{ key: hook, type: webhook, url: https://hooks.test }]
dashboards:
  - { key: all, sections: [{ endpoints: [web, a/api, b/api] }] }
sites:
  - key: a
    endpoints: [{ key: api, url: "https://a", conditions: ["[STATUS] == 200"], alerts: [{ target: page }] }]
    alertTargets: [{ key: page, type: webhook, url: https://a-hooks.test }]
    dashboards: [{ key: main, sections: [{ endpoints: [api, db] }] }, all]
    maintenance: [{ key: deploy, endpoints: [api], start: "2026-12-10T22:00:00Z", duration: 1h }]
  - key: b
    hosts: [b.test]
    endpoints: [{ key: api, url: "https://b", conditions: ["[STATUS] == 200"], alerts: [{ target: hook }] }]
    dashboards: [{ key: main, sections: [{ endpoints: [api] }] }, a/main]
`))
	if err != nil {
		t.Fatal(err)
	}
	sections := func(ref string) []string { return c.DashboardByRef(ref).Sections[0].Endpoints }
	for ref, want := range map[string][]string{
		"all":    {"web", "a/api", "b/api"},
		"a/main": {"a/api", "db"},
		"b/main": {"b/api"},
	} {
		if got := sections(ref); !slices.Equal(got, want) {
			t.Errorf("%s sections = %v, want %v", ref, got, want)
		}
	}
	if got := c.SiteByKey("b").Dashboards; !slices.Equal(got, []string{"b/main", "a/main"}) {
		t.Errorf("b's dashboards = %v", got)
	}
	targets := map[string]string{}
	for _, e := range c.Endpoints {
		if len(e.Alerts) > 0 {
			targets[Ref(e.Site, e.Key)] = e.Alerts[0].Target
		}
	}
	if targets["a/api"] != "a/page" || targets["b/api"] != "hook" {
		t.Errorf("alert targets = %v", targets)
	}
	if !c.Maintenance[0].Covers("a/api") || c.Maintenance[0].Covers("api") {
		t.Errorf("window covers %v", c.Maintenance[0].Endpoints)
	}

	for cfg, want := range map[string]string{
		`
endpoints: [{ key: x, url: "https://top", conditions: ["[STATUS] == 200"] }]
sites: [{ key: a, endpoints: [{ key: x, url: "https://a", conditions: ["[STATUS] == 200"] }], dashboards: [{ key: d, sections: [{ endpoints: [x] }] }] }]`: `a top-level endpoint has key "x"`,
		`
sites: [{ key: a, dashboards: [{ key: d, sections: [{ endpoints: [b/x] }] }] }]`: `unknown endpoint "b/x"`,
		`
sites: [{ key: a, dashboards: [{ key: d, sections: [{ endpoints: [a/b/c] }] }] }]`: `invalid endpoint "a/b/c"`,
	} {
		if _, err := Parse([]byte(cfg)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", cfg, err, want)
		}
	}
}

func TestRefs(t *testing.T) {
	for ref, valid := range map[string]bool{"api": true, "a/api": true, "/api": false, "a/": false, "a/b/c": false, "A/api": false, "": false} {
		if ValidRef(ref) != valid {
			t.Errorf("ValidRef(%q) = %v", ref, !valid)
		}
	}
	if Relative("a", "a/api") != "api" || Relative("a", "b/api") != "b/api" || Relative("", "api") != "api" {
		t.Error("Relative")
	}
}
