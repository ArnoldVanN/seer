package gitops_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ArnoldVanN/argus/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/argus/apps/server/ent/gitsource"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/gitops"
	"github.com/ArnoldVanN/argus/apps/server/internal/gitops/gitopstest"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/jobs"
	"github.com/ArnoldVanN/argus/apps/server/internal/secrets"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/testdb"
)

const path = "argus/editor.yaml"

func TestProposeMergePull(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	gh := gitopstest.New(t, "acme/ops", nil)
	cfg, err := config.Parse([]byte(`
gitops: { repo: acme/ops, path: ` + path + `, apiUrl: ` + gh.URL + `, token: t }
alertTargets: [{ key: ops, type: webhook, url: https://hooks.test }]
endpoints:
  - { key: web, url: https://web.test, conditions: ["[STATUS] == 200"] }
sites:
  - { key: acme, dashboards: [main] }
dashboards: [{ key: main, site: acme, sections: [{ endpoints: [web] }] }]
`))
	if err != nil {
		t.Fatal(err)
	}
	repos := gitops.New(d, cfg, nil)
	repo := repos.Deployment()
	if !repos.Elsewhere(config.KindEndpoint, "web") || repos.Elsewhere(config.KindEndpoint, "api") {
		t.Error("Elsewhere should hold the config files' keys only")
	}

	api := config.Endpoint{Key: "api", Site: "acme", URL: "https://api.test", Conditions: []string{"[STATUS] == 200"}, Alerts: []config.Alert{{Target: "ops"}}}
	pr, err := repo.Propose(ctx, "add api", gitops.PutEndpoint(api))
	if err != nil {
		t.Fatal(err)
	}
	if pr == nil || pr.Number != 1 || len(gh.Open()) != 1 {
		t.Fatalf("pull request = %+v, open = %v", pr, gh.Open())
	}
	file := gh.File("argus/editor", path)
	for _, want := range []string{"# Managed by argus", "key: api", "site: acme", "target: ops"} {
		if !strings.Contains(file, want) {
			t.Errorf("file missing %q:\n%s", want, file)
		}
	}
	if strings.Contains(file, "interval") || strings.Contains(file, "paused") {
		t.Errorf("file has defaults or zero values:\n%s", file)
	}
	if gh.File("main", path) != "" {
		t.Error("main changed before the merge")
	}

	// A second change goes to the same pull request.
	if pr, err = repo.Propose(ctx, "add hook", gitops.PutAlertTarget(config.AlertTarget{Key: "acme-hook", Site: "acme", Type: "webhook", URL: "https://acme.test"})); err != nil || pr.Number != 1 {
		t.Fatalf("second change: %+v, %v", pr, err)
	}
	var inv *gitops.InvalidError
	bad := config.Endpoint{Key: "bad", URL: "https://bad.test", Conditions: []string{"[STATUS] == 200"}, Alerts: []config.Alert{{Target: "acme/acme-hook"}}}
	if _, err := repo.Propose(ctx, "bad", gitops.PutEndpoint(bad)); !errors.As(err, &inv) || !strings.Contains(err.Error(), "belongs to site acme") {
		t.Errorf("top-level endpoint sending to a site's target: %v, want an invalid change", err)
	}
	if strings.Contains(gh.File("argus/editor", path), "key: bad") {
		t.Error("invalid change was committed")
	}

	// Until the merge, the pull shows nothing new.
	if changed, err := repo.Pull(ctx); err != nil || changed {
		t.Fatalf("pull before merge = %v, %v", changed, err)
	}
	gh.Merge(t)
	if changed, err := repo.Pull(ctx); err != nil || !changed {
		t.Fatalf("pull after merge = %v, %v", changed, err)
	}
	eff, err := gitops.Build(ctx, d, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(eff.Endpoints) != 2 || eff.OriginOf(config.KindEndpoint, "acme/api") != gitops.Deployment || eff.OriginOf(config.KindEndpoint, "web") != "" {
		t.Errorf("effective endpoints %v, origin of api %q", eff.Endpoints, eff.OriginOf(config.KindEndpoint, "acme/api"))
	}
	if eff.Hash == cfg.Hash {
		t.Error("effective config has the local config's hash")
	}

	// After the merge, the next change opens a new pull request from main.
	if pr, err = repo.Propose(ctx, "drop api", gitops.Delete(config.KindEndpoint, "acme/api")); err != nil || pr.Number != 2 {
		t.Fatalf("change after merge: %+v, %v", pr, err)
	}
	if f := gh.File("argus/editor", path); strings.Contains(f, "key: api") || !strings.Contains(f, "acme-hook") {
		t.Errorf("new pull request's file:\n%s", f)
	}

	// An invalid file pushed to main is reported and the last valid one kept.
	gh.Push("main", path, "ui: { title: nope }\n")
	if changed, err := repo.Pull(ctx); err != nil || changed {
		t.Fatalf("pull of an invalid file = %v, %v", changed, err)
	}
	row := d.Ent.GitSource.Query().Where(gitsource.Key(gitops.Deployment)).OnlyX(ctx)
	if !strings.Contains(row.Error, "can only hold") || !strings.Contains(string(row.Content), "key: api") {
		t.Errorf("source after invalid push: error %q, content %s", row.Error, row.Content)
	}

	// A deleted file keeps the last one too, and restoring it clears the
	// error.
	gh.Remove("main", path)
	if changed, err := repo.Pull(ctx); err != nil || changed {
		t.Fatalf("pull of a deleted file = %v, %v", changed, err)
	}
	row = d.Ent.GitSource.Query().Where(gitsource.Key(gitops.Deployment)).OnlyX(ctx)
	if !strings.Contains(row.Error, "isn't on main") || !strings.Contains(string(row.Content), "key: api") {
		t.Errorf("source after delete: error %q, content %s", row.Error, row.Content)
	}
	gh.Push("main", path, string(row.Content))
	if _, err := repo.Pull(ctx); err != nil {
		t.Fatal(err)
	}
	if row = d.Ent.GitSource.Query().Where(gitsource.Key(gitops.Deployment)).OnlyX(ctx); row.Error != "" {
		t.Errorf("error after restoring the file: %q", row.Error)
	}
}

func TestValidateRefs(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	cfg, err := config.Parse([]byte(`gitops: { repo: acme/ops, path: x.yaml, token: t }`))
	if err != nil {
		t.Fatal(err)
	}
	sec, err := secrets.New(d, strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	if err := sec.Set(ctx, "", "HOOK", "https://hooks.test"); err != nil {
		t.Fatal(err)
	}
	if err := sec.Set(ctx, "acme", "SITE_HOOK", "https://hooks.test"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARGUS_TEST_HOOK", "https://hooks.test")
	repo := gitops.New(d, cfg, sec).Deployment()
	file := func(url string) []byte {
		return []byte("alertTargets: [{ key: a, type: webhook, url: \"" + url + "\" }]\n")
	}
	for url, want := range map[string]string{
		"${secret:HOOK}":      "",
		"${secret:NOPE}":      "${secret:NOPE} isn't in the deployment's secrets",
		"${secret:SITE_HOOK}": "${secret:SITE_HOOK} isn't in the deployment's secrets",
		"${ARGUS_TEST_HOOK}":  "can't read argus's environment",
	} {
		err := repo.Validate(ctx, file(url))
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v, want %q", url, err, want)
		}
	}
	if err := gitops.New(d, cfg, nil).Deployment().Validate(ctx, file("${secret:HOOK}")); err == nil || !strings.Contains(err.Error(), "ARGUS_SECRETS_KEY") {
		t.Errorf("without a secrets key: %v", err)
	}
}

func TestSiteRepo(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	gh := gitopstest.New(t, "acme/status", map[string]string{"argus.yaml": `
endpoints:
  - { key: api, url: https://api.test, conditions: ["[STATUS] == 200"], alerts: [{ target: acme-hook }] }
alertTargets: [{ key: acme-hook, type: webhook, url: https://hooks.test }]
`})
	cfg, err := config.Parse([]byte(`
endpoints: [{ key: web, url: https://web.test, conditions: ["[STATUS] == 200"] }]
dashboards: [{ key: main, site: acme, sections: [{ endpoints: [web] }] }]
sites:
  - key: acme
    gitops: { repo: acme/status, path: argus.yaml, apiUrl: ` + gh.URL + `, token: t }
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	repos := gitops.New(d, cfg, nil)
	if repos.Deployment() != nil {
		t.Fatal("a config without a top-level gitops section has a deployment repository")
	}
	repo, err := repos.Site(ctx, "acme")
	if err != nil || repo == nil {
		t.Fatalf("site repository = %v, %v", repo, err)
	}
	if repo.Config().PRBranch != "argus/acme" || repo.Key() != config.SiteSource("acme") {
		t.Errorf("site repository %+v, key %s", repo.Config(), repo.Key())
	}
	if r, _ := repos.For(ctx, ""); r != nil {
		t.Error("an item without a site has a repository without a deployment repository")
	}

	if changed, err := repo.Pull(ctx); err != nil || !changed {
		t.Fatalf("first pull = %v, %v", changed, err)
	}
	eff, err := gitops.Build(ctx, d, cfg)
	if err != nil {
		t.Fatal(err)
	}
	api := eff.Endpoints[1]
	if api.Key != "api" || api.Site != "acme" || eff.OriginOf(config.KindEndpoint, "acme/api") != config.SiteSource("acme") || eff.AlertTargets[0].Site != "acme" {
		t.Errorf("site file's items: %+v, origin %q, targets %+v", api, eff.OriginOf(config.KindEndpoint, "acme/api"), eff.AlertTargets)
	}

	// The site is implied, so proposals leave it out of the file.
	db := config.Endpoint{Key: "db", Site: "acme", URL: "tcp://db.test:5432", Conditions: []string{"[CONNECTED] == true"}}
	if _, err := repo.Propose(ctx, "add db", gitops.PutEndpoint(db)); err != nil {
		t.Fatal(err)
	}
	if f := gh.File("argus/acme", "argus.yaml"); !strings.Contains(f, "key: db") || strings.Contains(f, "site:") {
		t.Errorf("proposed file:\n%s", f)
	}
	db.Site = "other"
	if _, err := repo.Propose(ctx, "move db", gitops.PutEndpoint(db)); err == nil || !strings.Contains(err.Error(), "only holds the site's items") {
		t.Errorf("moving an item to another site: %v", err)
	}
	if _, err := repo.Propose(ctx, "add site", gitops.PutSite(config.Site{Key: "beta"})); err == nil {
		t.Error("a site's repository accepted a site")
	}

	// What a site's file can't hold is reported, and the last valid file kept.
	for file, want := range map[string]string{
		"sites: [{ key: beta, hosts: [beta.test] }]\n":                                          "can't define sites",
		"endpoints: [{ key: x, site: beta, url: https://x.test }]\n":                            "only holds site acme's items",
		"endpoints: [{ key: web, url: https://web.test, conditions: [\"[STATUS] == 200\"] }]\n": "can't reuse top-level keys",
	} {
		gh.Push("main", "argus.yaml", file)
		if changed, err := repo.Pull(ctx); err != nil || changed {
			t.Fatalf("pull of %q = %v, %v", file, changed, err)
		}
		row := d.Ent.GitSource.Query().Where(gitsource.Key(config.SiteSource("acme"))).OnlyX(ctx)
		if !strings.Contains(row.Error, want) || !strings.Contains(string(row.Content), "key: api") {
			t.Errorf("%q: error %q, content %s", file, row.Error, row.Content)
		}
	}
}

func TestSiteRepoConflicts(t *testing.T) {
	for cfg, want := range map[string]string{
		// Two sources with one file.
		`
gitops: { repo: acme/ops, path: argus.yaml, token: t }
sites: [{ key: acme, gitops: { repo: acme/ops, path: argus.yaml, token: t } }]
dashboards: [{ key: main, site: acme }]
`: "is also the file of gitops",
		// Two sources with one pull request branch.
		`
gitops: { repo: acme/ops, path: argus.yaml, token: t }
sites: [{ key: acme, gitops: { repo: acme/ops, path: acme.yaml, prBranch: argus/editor, token: t } }]
dashboards: [{ key: main, site: acme }]
`: "is also the pull request branch of gitops",
		// The deployment's pull request branch is the one the site reads.
		`
gitops: { repo: acme/ops, path: argus.yaml, token: t }
sites: [{ key: acme, gitops: { repo: acme/ops, path: acme.yaml, branch: argus/editor, token: t } }]
dashboards: [{ key: main, site: acme }]
`: "gitops.prBranch: argus/editor in acme/ops is the branch sites.acme.gitops reads",
	} {
		if _, err := config.Parse([]byte(cfg)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", cfg, err, want)
		}
	}
	// The default pull request branch is the site's own.
	if _, err := config.Parse([]byte(`
gitops: { repo: acme/ops, path: argus.yaml, token: t }
sites: [{ key: acme, gitops: { repo: acme/ops, path: acme.yaml, token: t } }]
dashboards: [{ key: main, site: acme }]
`)); err != nil {
		t.Error(err)
	}
}

// Two sites' repositories can use the same keys.
func TestSiteRepoSameKey(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	api := "endpoints: [{ key: api, url: https://api.test, conditions: [\"[STATUS] == 200\"] }]\n"
	alpha := gitopstest.New(t, "acme/alpha", map[string]string{"argus.yaml": "endpoints: [{ key: web, url: https://web.test, conditions: [\"[STATUS] == 200\"] }]\n"})
	beta := gitopstest.New(t, "acme/beta", map[string]string{"argus.yaml": api})
	cfg, err := config.Parse([]byte(`
sites:
  - { key: alpha, hosts: [alpha.test], gitops: { repo: acme/alpha, path: argus.yaml, apiUrl: ` + alpha.URL + `, token: t } }
  - { key: beta, hosts: [beta.test], gitops: { repo: acme/beta, path: argus.yaml, apiUrl: ` + beta.URL + `, token: t } }
dashboards: [{ key: a, site: alpha }, { key: b, site: beta }]
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	repos := gitops.New(d, cfg, nil)
	pull := func(site string) (*gitops.Repo, bool) {
		t.Helper()
		r, err := repos.Site(ctx, site)
		if err != nil || r == nil {
			t.Fatalf("site %s repository = %v, %v", site, r, err)
		}
		changed, err := r.Pull(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return r, changed
	}
	pull("alpha")
	pull("beta")

	alpha.Push("main", "argus.yaml", api)
	if _, changed := pull("alpha"); !changed {
		row := d.Ent.GitSource.Query().Where(gitsource.Key(config.SiteSource("alpha"))).OnlyX(ctx)
		t.Fatalf("alpha's file with beta's key wasn't applied: %s", row.Error)
	}
	eff, err := gitops.Build(ctx, d, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if eff.OriginOf(config.KindEndpoint, "alpha/api") != config.SiteSource("alpha") || eff.OriginOf(config.KindEndpoint, "beta/api") != config.SiteSource("beta") {
		t.Errorf("origins: alpha/api %q, beta/api %q", eff.OriginOf(config.KindEndpoint, "alpha/api"), eff.OriginOf(config.KindEndpoint, "beta/api"))
	}
	if err := jobs.SyncConfig(ctx, d, eff, 0, "test"); err != nil {
		t.Fatal(err)
	}
	if n := d.Ent.Endpoint.Query().Where(endpoint.Key("api")).CountX(ctx); n != 2 {
		t.Errorf("%d endpoint rows with key api, want one per site", n)
	}
}

func TestSiteTokenInRepo(t *testing.T) {
	site := func(token string) []byte {
		return []byte("sites: [{ key: acme, hosts: [acme.test], gitops: { repo: acme/status, path: s.yaml, token: \"" + token + "\" } }]\n")
	}
	if _, err := gitops.Decode(site("${secret:ACME_GIT}")); err != nil {
		t.Error(err)
	}
	for _, token := range []string{"plain", "x${secret:ACME_GIT}"} {
		if _, err := gitops.Decode(site(token)); err == nil || !strings.Contains(err.Error(), "must be a ${secret:NAME} reference") {
			t.Errorf("token %q: %v", token, err)
		}
	}
}
