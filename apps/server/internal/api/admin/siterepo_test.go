package admin_test

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/ArnoldVanN/argus/apps/server/ent/site"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/admin"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/gitops"
	"github.com/ArnoldVanN/argus/apps/server/internal/gitops/gitopstest"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/jobs"
	"github.com/ArnoldVanN/argus/apps/server/internal/secrets"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/testdb"
	adminv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1"
)

// A site from the admin API can have a repository, whose token is a
// reference to one of the site's secrets.
func TestPutSiteRepo(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	sec, err := secrets.New(d, strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	s := &admin.Service{DB: d, Secrets: sec}
	sv := admin.SecretService{Service: s}
	put := func(token string) error {
		_, err := s.PutSite(ctx, connect.NewRequest(&adminv1.PutSiteRequest{Site: &adminv1.Site{
			Key: "acme", Hosts: []string{"acme.test"},
			Gitops: &adminv1.SiteGitOps{Repo: "acme/status", Path: "argus.yaml", Token: token},
		}}))
		return err
	}
	for token, want := range map[string]string{
		"${secret:GH_TOKEN}": "isn't in site acme's secrets",
		"":                   "token is required",
	} {
		if err := put(token); connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), want) {
			t.Errorf("token %q: %v, want %q", token, err, want)
		}
	}
	// The deployment's secret with that name doesn't count.
	if err := sec.Set(ctx, "", "GH_TOKEN", "deployment-token"); err != nil {
		t.Fatal(err)
	}
	if err := put("${secret:GH_TOKEN}"); err == nil {
		t.Error("a site's repository used the deployment's secret")
	}

	// A pasted token is stored as one of the site's secrets.
	if err := put("ghp_pasted"); err != nil {
		t.Fatal(err)
	}
	get := func() *adminv1.SiteGitOps {
		t.Helper()
		got, err := s.GetSite(ctx, connect.NewRequest(&adminv1.GetSiteRequest{Key: "acme"}))
		if err != nil {
			t.Fatal(err)
		}
		return got.Msg.Site.Gitops
	}
	g := get()
	if g.GetToken() != "${secret:ACME_GITOPS_TOKEN}" || g.GetBranch() != "main" || g.GetPrBranch() != "argus/acme" || g.GetApiUrl() != "https://api.github.com" {
		t.Errorf("gitops = %+v", g)
	}
	if v, err := sec.Resolve(ctx, "acme", g.GetToken()); err != nil || v != "ghp_pasted" {
		t.Errorf("stored token = %q, %v", v, err)
	}
	// An empty token keeps the stored one.
	if err := put(""); err != nil || get().GetToken() != "${secret:ACME_GITOPS_TOKEN}" {
		t.Errorf("resave without a token: %v, token %q", err, get().GetToken())
	}

	// The site's token can't be deleted while the repository uses it, and the
	// deployment's secrets are unaffected.
	if _, err := sv.DeleteSecret(ctx, connect.NewRequest(&adminv1.DeleteSecretRequest{Site: "acme", Name: "ACME_GITOPS_TOKEN"})); err == nil || !strings.Contains(err.Error(), "site acme's repository") {
		t.Errorf("delete the site's token: %v", err)
	}
	if _, err := sv.DeleteSecret(ctx, connect.NewRequest(&adminv1.DeleteSecretRequest{Name: "GH_TOKEN"})); err != nil {
		t.Errorf("delete the deployment's secret: %v", err)
	}

	// Saving without a repository removes it.
	if _, err := s.PutSite(ctx, connect.NewRequest(&adminv1.PutSiteRequest{Site: &adminv1.Site{Key: "acme", Hosts: []string{"acme.test"}}})); err != nil {
		t.Fatal(err)
	}
	if d.Ent.Site.Query().Where(site.Key("acme"), site.GitopsNotNil()).ExistX(ctx) {
		t.Error("the repository is still stored")
	}
}

// GetSite blanks a config site's token, which config sync stores expanded
// from argus's environment. An API site's repository can't take another
// repository's file or pull request branch. An API site the deployment's
// repository still has items on can't be deleted.
func TestSiteRepoGuards(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	ops := gitopstest.New(t, "acme/ops", nil)
	cfg, err := config.Parse([]byte(`
gitops: { repo: acme/ops, path: argus.yaml, apiUrl: ` + ops.URL + `, token: t }
endpoints: [{ key: web, url: https://web.test, conditions: ["[STATUS] == 200"] }]
dashboards: [{ key: main, site: acme, sections: [{ endpoints: [web] }] }]
sites:
  - key: acme
    gitops: { repo: acme/status, path: argus.yaml, token: ghp_expanded }
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	sec, err := secrets.New(d, strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	s := &admin.Service{DB: d, Secrets: sec, GitOps: gitops.New(d, cfg, sec)}

	got, err := s.GetSite(ctx, connect.NewRequest(&adminv1.GetSiteRequest{Key: "acme"}))
	if err != nil {
		t.Fatal(err)
	}
	if g := got.Msg.Site.Gitops; g.GetRepo() != "acme/status" || g.GetToken() != "" {
		t.Errorf("config site's gitops = %+v, want the token blanked", g)
	}

	if err := sec.Set(ctx, "beta", "T", "token"); err != nil {
		t.Fatal(err)
	}
	put := func(g *adminv1.SiteGitOps) error {
		_, err := s.PutSite(ctx, connect.NewRequest(&adminv1.PutSiteRequest{Site: &adminv1.Site{Key: "beta", Hosts: []string{"beta.test"}, Gitops: g}}))
		return err
	}
	if err := put(&adminv1.SiteGitOps{Repo: "acme/ops", Path: "argus.yaml", ApiUrl: ops.URL, PrBranch: "argus/editor", Token: "${secret:T}"}); connect.CodeOf(err) != connect.CodeInvalidArgument ||
		!strings.Contains(err.Error(), "also the file of the deployment's repository") || !strings.Contains(err.Error(), "also the pull request branch of the deployment's repository") {
		t.Errorf("the deployment's file and branch: %v", err)
	}
	if err := put(&adminv1.SiteGitOps{Repo: "acme/ops", Path: "beta.yaml", ApiUrl: ops.URL, Branch: "release", PrBranch: "main", Token: "${secret:T}"}); connect.CodeOf(err) != connect.CodeInvalidArgument ||
		!strings.Contains(err.Error(), "is the branch the deployment's repository reads") {
		t.Errorf("the deployment's branch as the pull request branch: %v", err)
	}
	if err := put(&adminv1.SiteGitOps{Repo: "acme/ops", Path: "beta.yaml", ApiUrl: ops.URL, Branch: "argus/editor", Token: "${secret:T}"}); connect.CodeOf(err) != connect.CodeInvalidArgument ||
		!strings.Contains(err.Error(), "is the pull request branch of the deployment's repository") {
		t.Errorf("the deployment's pull request branch as the branch: %v", err)
	}
	if err := put(&adminv1.SiteGitOps{Repo: "acme/ops", Path: "beta.yaml", ApiUrl: ops.URL, Token: "${secret:T}"}); err != nil {
		t.Errorf("another file in the deployment's repository: %v", err)
	}

	d.Ent.GitSource.Create().SetKey(gitops.Deployment).SetRepo("acme/ops").SetPath("argus.yaml").SetBranch("main").
		SetCommit("c1").SetContentCommit("c1").SetContent([]byte(`endpoints: [{ key: b, site: beta, type: push, token: 0123456789abcdef }]`)).ExecX(ctx)
	if _, err := s.DeleteSite(ctx, connect.NewRequest(&adminv1.DeleteSiteRequest{Key: "beta"})); connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "endpoint b") {
		t.Errorf("delete a site the deployment's repository uses: %v", err)
	}
	if !d.Ent.Site.Query().Where(site.Key("beta")).ExistX(ctx) {
		t.Error("the site was deleted")
	}
}
