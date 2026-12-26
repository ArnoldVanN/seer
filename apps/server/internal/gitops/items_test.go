package gitops

import (
	"slices"
	"strings"
	"testing"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
)

const nested = `sites:
  - key: acme
    hosts: [acme.test]
    dashboards:
      - key: main
        sections: [{ endpoints: [api] }]
      - other
    endpoints:
      - key: api
        url: https://api.test
        conditions: ["[STATUS] == 200"]
    maintenance:
      - key: m
        start: 2026-12-24T00:00:00Z
        duration: 1h
        endpoints: [api]
`

func TestNestedItems(t *testing.T) {
	doc, err := Decode([]byte(nested))
	if err != nil {
		t.Fatal(err)
	}
	if e := doc.Endpoint("acme/api"); e == nil || e.Site != "acme" {
		t.Fatalf("nested endpoint = %+v", e)
	}
	if x := doc.Dashboard("acme/main"); x == nil || x.Site != "acme" {
		t.Fatalf("inline dashboard = %+v", x)
	}

	// Editing a nested endpoint changes it where it is.
	if err := PutEndpoint(config.Endpoint{Key: "api", Site: "acme", Description: "edited", URL: "https://api.test", Conditions: []string{"[STATUS] == 200"}})(doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Endpoints) != 0 || doc.Sites[0].Endpoints[0].Description != "edited" || doc.Sites[0].Endpoints[0].Site != "" {
		t.Errorf("edited nested endpoint: top %v, nested %+v", doc.Endpoints, doc.Sites[0].Endpoints)
	}

	// Editing the site keeps what's nested under it and its inline dashboard.
	if err := PutSite(config.Site{Key: "acme", Hosts: []string{"acme.example"}, DashboardEntries: []config.SiteDashboard{{Key: "other"}}})(doc); err != nil {
		t.Fatal(err)
	}
	s := doc.Sites[0]
	if len(s.Endpoints) != 1 || len(s.Maintenance) != 1 || s.Hosts[0] != "acme.example" {
		t.Errorf("site after edit = %+v", s)
	}
	if len(s.DashboardEntries) != 2 || s.DashboardEntries[0].Key != "other" || s.DashboardEntries[1].Def == nil {
		t.Errorf("site dashboards after edit = %+v", s.DashboardEntries)
	}

	// The same key on another site is another endpoint.
	if err := PutEndpoint(config.Endpoint{Key: "api", Site: "shop", URL: "https://api.test", Conditions: []string{"[STATUS] == 200"}})(doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Sites[0].Endpoints) != 1 || len(doc.Endpoints) != 1 || doc.Endpoints[0].Site != "shop" {
		t.Errorf("shop's endpoint: nested %v, top %+v", doc.Sites[0].Endpoints, doc.Endpoints)
	}
	if !doc.Has(config.KindEndpoint, "shop/api") || !doc.Has(config.KindEndpoint, "acme/api") || doc.Has(config.KindEndpoint, "api") {
		t.Errorf("refs = %v", doc.Refs())
	}

	for _, kind := range []config.Kind{config.KindMaintenance, config.KindDashboard} {
		key := map[config.Kind]string{config.KindMaintenance: "acme/m", config.KindDashboard: "acme/main"}[kind]
		if err := Delete(kind, key)(doc); err != nil {
			t.Fatal(err)
		}
		if doc.Has(kind, key) {
			t.Errorf("nested %s %s not deleted", kind, key)
		}
	}
}

func TestDecodeRejectsFiles(t *testing.T) {
	for name, file := range map[string]string{
		"dashboard css": "dashboards: [{ key: x, customCssFile: /etc/passwd }]",
		"site css":      "sites: [{ key: x, ui: { customCssFile: /etc/passwd } }]",
		"inline css":    "sites: [{ key: x, dashboards: [{ key: d, customCssFile: /etc/passwd }] }]",
		"endpoint tls":  `endpoints: [{ key: e, url: "https://e", client: { tls: { caFile: /etc/passwd } } }]`,
	} {
		if _, err := Decode([]byte(file)); err == nil || !strings.Contains(err.Error(), "argus's disk") {
			t.Errorf("%s: %v, want an error", name, err)
		}
	}
}

func TestEffectiveKeepsImplicit(t *testing.T) {
	local := []config.File{{Name: "argus.yaml", Data: []byte(`endpoints: [{ key: a, url: "https://a", conditions: ["[STATUS] == 200"] }]`)}}
	cfg, err := Effective(local, nil, Content{Deployment, []byte(`
sites: [{ key: acme, hosts: [acme.test] }]
dashboards: [{ key: d, sections: [{ endpoints: [a] }] }]
`)})
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Sites) != 2 || !cfg.Sites[0].TopLevelDashboards || cfg.OriginOf(config.KindSite, "default") != "" || cfg.OriginOf(config.KindSite, "acme") != Deployment {
		t.Errorf("sites = %+v, want the implicit site first, then acme from the repository", cfg.Sites)
	}
	if len(cfg.Dashboards) != 2 || !cfg.Dashboards[0].TopLevelEndpoints {
		t.Errorf("dashboards = %+v, want the implicit dashboard first", cfg.Dashboards)
	}
}

func TestEffectiveRestrictedClient(t *testing.T) {
	repo := Content{Deployment, []byte(`endpoints: [{ key: e, url: "https://e", conditions: ["[STATUS] == 200"], client: { proxy: "http://10.0.0.1:3128", dnsResolver: "udp://10.0.0.2:53" } }]`)}
	open := []config.File{{Name: "argus.yaml", Data: []byte("server: {}\n")}}
	if _, err := Effective(open, nil, repo); err != nil {
		t.Fatalf("without restricted mode: %v", err)
	}
	restricted := []config.File{{Name: "argus.yaml", Data: []byte(`
server: { network: { restricted: true } }
endpoints: [{ key: local, url: "https://l", conditions: ["[STATUS] == 200"], client: { proxy: "http://10.0.0.1:3128" } }]
`)}}
	_, err := Effective(restricted, nil, repo)
	if err == nil || !strings.Contains(err.Error(), "client.proxy") || !strings.Contains(err.Error(), "client.dnsResolver") {
		t.Fatalf("err = %v, want client.proxy and client.dnsResolver refused", err)
	}
	if strings.Contains(err.Error(), "local") {
		t.Errorf("err = %v, want the config file's endpoint allowed", err)
	}
}

// A site's repository can only name the site's own endpoints in maintenance
// windows and dashboards.
func TestEffectiveOwnEndpoints(t *testing.T) {
	local := []config.File{{Name: "argus.yaml", Data: []byte(`
sites:
  - { key: acme }
  - { key: beta, hosts: [beta.test] }
endpoints:
  - { key: top, url: "https://top", conditions: ["[STATUS] == 200"] }
  - { key: beta-api, site: beta, url: "https://b", conditions: ["[STATUS] == 200"] }
dashboards: [{ key: main, site: acme, sections: [{ endpoints: [top] }] }]
`)}}
	own := `
endpoints: [{ key: acme-api, url: "https://a", conditions: ["[STATUS] == 200"] }]
`
	for name, file := range map[string]string{
		"own":                 own + `maintenance: [{ key: m, start: "2026-01-01T00:00:00Z", endpoints: [acme-api] }]`,
		"maintenance of beta": own + `maintenance: [{ key: m, start: "2026-01-01T00:00:00Z", endpoints: [beta/beta-api] }]`,
		"maintenance of top":  own + `maintenance: [{ key: m, start: "2026-01-01T00:00:00Z", endpoints: [top] }]`,
		"dashboard with beta": own + `dashboards: [{ key: board, sections: [{ endpoints: [acme-api, beta/beta-api] }] }]`,
	} {
		_, err := Effective(local, nil, Content{config.SiteSource("acme"), []byte(file)})
		if name == "own" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), "isn't one of site acme's endpoints") {
			t.Errorf("%s: err = %v, want the other site's endpoint refused", name, err)
		}
	}
}

// Refs to the item's own site's items are written as bare keys.
func TestPutRelativeRefs(t *testing.T) {
	doc, err := Decode([]byte(nested))
	if err != nil {
		t.Fatal(err)
	}
	if err := PutDashboard(config.Dashboard{Key: "board", Site: "acme", Sections: []config.Section{{Endpoints: []string{"acme/api", "top", "beta/x"}}}})(doc); err != nil {
		t.Fatal(err)
	}
	if got := doc.Dashboard("acme/board").Sections[0].Endpoints; !slices.Equal(got, []string{"api", "top", "beta/x"}) {
		t.Errorf("sections = %v", got)
	}
	if err := PutMaintenance(config.Maintenance{Key: "m2", Site: "acme", Endpoints: []string{"acme/api"}})(doc); err != nil {
		t.Fatal(err)
	}
	if got := doc.MaintenanceWindow("acme/m2").Endpoints; !slices.Equal(got, []string{"api"}) {
		t.Errorf("maintenance endpoints = %v", got)
	}
	if err := PutEndpoint(config.Endpoint{Key: "api", Site: "acme", URL: "https://api.test", Alerts: []config.Alert{{Target: "acme/page"}, {Target: "hook"}}})(doc); err != nil {
		t.Fatal(err)
	}
	if a := doc.Endpoint("acme/api").Alerts; a[0].Target != "page" || a[1].Target != "hook" {
		t.Errorf("alerts = %+v", a)
	}
	if err := PutSite(config.Site{Key: "acme", DashboardEntries: []config.SiteDashboard{{Key: "acme/main"}, {Key: "other"}}})(doc); err != nil {
		t.Fatal(err)
	}
	if e := doc.Sites[0].DashboardEntries; len(e) != 2 || e[0].Def == nil || e[0].Def.Key != "main" || e[1].Key != "other" {
		t.Errorf("site dashboards = %+v", e)
	}
}
