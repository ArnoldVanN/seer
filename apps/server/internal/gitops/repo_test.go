package gitops_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ArnoldVanN/seer/apps/server/ent/gitsource"
	"github.com/ArnoldVanN/seer/apps/server/internal/config"
	"github.com/ArnoldVanN/seer/apps/server/internal/gitops"
	"github.com/ArnoldVanN/seer/apps/server/internal/gitops/gitopstest"
	"github.com/ArnoldVanN/seer/apps/server/internal/secrets"
	"github.com/ArnoldVanN/seer/apps/server/internal/store/testdb"
)

const path = "seer/editor.yaml"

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
	repo := gitops.New(d, cfg, nil)
	if !repo.Elsewhere(config.KindEndpoint, "web") || repo.Elsewhere(config.KindEndpoint, "api") {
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
	file := gh.File("seer/editor", path)
	for _, want := range []string{"# Managed by seer", "key: api", "site: acme", "target: ops"} {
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
	bad := config.Endpoint{Key: "bad", URL: "https://bad.test", Conditions: []string{"[STATUS] == 200"}, Alerts: []config.Alert{{Target: "acme-hook"}}}
	if _, err := repo.Propose(ctx, "bad", gitops.PutEndpoint(bad)); !errors.As(err, &inv) || !strings.Contains(err.Error(), "belongs to site acme") {
		t.Errorf("top-level endpoint sending to a site's target: %v, want an invalid change", err)
	}
	if strings.Contains(gh.File("seer/editor", path), "key: bad") {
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
	if len(eff.Endpoints) != 2 || eff.OriginOf(config.KindEndpoint, "api") != gitops.Deployment || eff.OriginOf(config.KindEndpoint, "web") != "" {
		t.Errorf("effective endpoints %v, origin of api %q", eff.Endpoints, eff.OriginOf(config.KindEndpoint, "api"))
	}
	if eff.Hash == cfg.Hash {
		t.Error("effective config has the local config's hash")
	}

	// After the merge, the next change opens a new pull request from main.
	if pr, err = repo.Propose(ctx, "drop api", gitops.Delete(config.KindEndpoint, "api")); err != nil || pr.Number != 2 {
		t.Fatalf("change after merge: %+v, %v", pr, err)
	}
	if f := gh.File("seer/editor", path); strings.Contains(f, "key: api") || !strings.Contains(f, "acme-hook") {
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
	t.Setenv("SEER_TEST_HOOK", "https://hooks.test")
	repo := gitops.New(d, cfg, sec)
	file := func(url string) []byte {
		return []byte("alertTargets: [{ key: a, type: webhook, url: \"" + url + "\" }]\n")
	}
	for url, want := range map[string]string{
		"${secret:HOOK}":      "",
		"${secret:NOPE}":      "${secret:NOPE} isn't in the deployment's secrets",
		"${secret:SITE_HOOK}": "${secret:SITE_HOOK} isn't in the deployment's secrets",
		"${SEER_TEST_HOOK}":   "can't read seer's environment",
	} {
		err := repo.Validate(ctx, file(url))
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v, want %q", url, err, want)
		}
	}
	if err := gitops.New(d, cfg, nil).Validate(ctx, file("${secret:HOOK}")); err == nil || !strings.Contains(err.Error(), "SEER_SECRETS_KEY") {
		t.Errorf("without a secrets key: %v", err)
	}
}
