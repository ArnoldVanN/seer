package gitops_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/ArnoldVanN/argus/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/argus/apps/server/ent/gitsource"
	"github.com/ArnoldVanN/argus/apps/server/ent/site"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/gitops"
	"github.com/ArnoldVanN/argus/apps/server/internal/gitops/gitopstest"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/jobs"
	"github.com/ArnoldVanN/argus/apps/server/internal/netguard"
	"github.com/ArnoldVanN/argus/apps/server/internal/secrets"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/testdb"
)

const apiSiteFile = `
endpoints:
  - { key: api, url: https://api.test, conditions: ["[STATUS] == 200"], alerts: [{ target: hook }] }
alertTargets: [{ key: hook, type: webhook, url: https://hooks.test }]
`

// gitHost serves gh and records the tokens its callers sent.
func gitHost(t *testing.T, gh *gitopstest.Repo) func() []string {
	var mu sync.Mutex
	var tokens []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		tokens = append(tokens, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		mu.Unlock()
		gh.Handler().ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	gh.URL = srv.URL
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return tokens
	}
}

// A token on a site in argus's config files isn't stored in the site's row,
// and the repository reads it from the config.
func TestConfigSiteToken(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	gh := gitopstest.NewRepo("acme/status", map[string]string{"argus.yaml": apiSiteFile})
	tokens := gitHost(t, gh)
	cfg, err := config.Parse([]byte(`
sites:
  - key: acme
    hosts: [acme.test]
    gitops: { repo: acme/status, path: argus.yaml, apiUrl: ` + gh.URL + `, token: ghp_expanded }
dashboards: [{ key: main, site: acme }]
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	if row := d.Ent.Site.Query().Where(site.Key("acme")).OnlyX(ctx); strings.Contains(string(row.Gitops), "ghp_expanded") {
		t.Errorf("the site's row stores the token: %s", row.Gitops)
	}
	repo, err := gitops.New(d, cfg, nil).Site(ctx, "acme")
	if err != nil || repo == nil {
		t.Fatalf("site repository = %v, %v", repo, err)
	}
	if _, err := repo.Pull(ctx); err != nil {
		t.Fatal(err)
	}
	if got := tokens(); len(got) == 0 || got[0] != "ghp_expanded" {
		t.Errorf("tokens sent = %v, want the config's", got)
	}
}

// A site from the admin API has its own repository, whose token is one of
// the site's secrets.
func TestAPISiteRepo(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	gh := gitopstest.NewRepo("acme/status", map[string]string{"argus.yaml": apiSiteFile})
	tokens := gitHost(t, gh)
	cfg, err := config.Parse([]byte(`endpoints: [{ key: web, url: https://web.test, conditions: ["[STATUS] == 200"] }]`))
	if err != nil {
		t.Fatal(err)
	}
	sec, err := secrets.New(d, strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	if err := sec.Set(ctx, "", "TOKEN", "deployment-token"); err != nil {
		t.Fatal(err)
	}
	if err := sec.Set(ctx, "acme", "TOKEN", "site-token"); err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	g := config.GitOps{Repo: "acme/status", Path: "argus.yaml", APIURL: gh.URL, Token: "${secret:TOKEN}"}
	g.ApplyDefaults("acme")
	spec, _ := json.Marshal(g)
	d.Ent.Site.Create().SetKey("acme").SetPosition(1000).SetHosts([]string{"acme.test"}).SetUI([]byte("{}")).SetGitops(spec).SetSource(site.SourceAPI).ExecX(ctx)

	repo, err := gitops.New(d, cfg, sec).Site(ctx, "acme")
	if err != nil || repo == nil {
		t.Fatalf("site repository = %v, %v", repo, err)
	}
	if changed, err := repo.Pull(ctx); err != nil || !changed {
		t.Fatalf("pull = %v, %v", changed, err)
	}
	if got := tokens(); len(got) == 0 || got[0] != "site-token" {
		t.Errorf("tokens sent = %v, want the site's", got)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	row := d.Ent.Endpoint.Query().Where(endpoint.Key("api")).OnlyX(ctx)
	if row.Site != "acme" || row.Source != endpoint.SourceConfig || row.Origin != config.SiteSource("acme") {
		t.Errorf("endpoint row: site %q, source %s, origin %q", row.Site, row.Source, row.Origin)
	}

	// Deleting the site, as DeleteSite does, disables the repository's
	// endpoints, as for any endpoint removed from the config.
	d.Ent.Site.Delete().Where(site.Key("acme")).ExecX(ctx)
	d.Ent.GitSource.Delete().Where(gitsource.Key(config.SiteSource("acme"))).ExecX(ctx)
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	if d.Ent.Endpoint.Query().Where(endpoint.Key("api")).OnlyX(ctx).Enabled {
		t.Error("the deleted site's endpoint is still enabled")
	}
	if d.Ent.AlertTarget.Query().CountX(ctx) != 0 {
		t.Error("the deleted site's alert target is still synced")
	}
}

// In restricted network mode, a site repository from the admin API can't be
// on a denied address, and its file can't set client.proxy.
func TestAPISiteRepoRestricted(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	gh := gitopstest.New(t, "acme/status", map[string]string{"argus.yaml": apiSiteFile})
	add := func(cfg *config.Config) *gitops.Repo {
		t.Helper()
		g := config.GitOps{Repo: "acme/status", Path: "argus.yaml", APIURL: gh.URL, Token: "t"}
		g.ApplyDefaults("acme")
		spec, _ := json.Marshal(g)
		d.Ent.Site.Create().SetKey("acme").SetPosition(1000).SetHosts([]string{"acme.test"}).SetUI([]byte("{}")).SetGitops(spec).SetSource(site.SourceAPI).
			OnConflictColumns(site.FieldKey).UpdateNewValues().ExecX(ctx)
		repo, err := gitops.New(d, cfg, nil).Site(ctx, "acme")
		if err != nil || repo == nil {
			t.Fatalf("site repository = %v, %v", repo, err)
		}
		return repo
	}

	denied, err := config.Parse([]byte("server: { network: { restricted: true } }\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := add(denied).Pull(ctx); !errors.Is(err, netguard.ErrNotAllowed) {
		t.Errorf("pull from loopback = %v", err)
	}

	allowed, err := config.Parse([]byte("server: { network: { restricted: true, allowCIDRs: [127.0.0.0/8] } }\n"))
	if err != nil {
		t.Fatal(err)
	}
	gh.Push("main", "argus.yaml", `endpoints: [{ key: api, url: https://api.test, conditions: ["[STATUS] == 200"], client: { proxy: "http://10.0.0.1:3128" } }]`+"\n")
	if _, err := add(allowed).Pull(ctx); err != nil {
		t.Fatal(err)
	}
	row := d.Ent.GitSource.Query().Where(gitsource.Key(config.SiteSource("acme"))).OnlyX(ctx)
	if !strings.Contains(row.Error, "restricted network mode") {
		t.Errorf("error = %q", row.Error)
	}
}
