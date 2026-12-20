package admin_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/ArnoldVanN/seer/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/seer/apps/server/ent/site"
	"github.com/ArnoldVanN/seer/apps/server/internal/api/admin"
	"github.com/ArnoldVanN/seer/apps/server/internal/api/auth"
	"github.com/ArnoldVanN/seer/apps/server/internal/config"
	"github.com/ArnoldVanN/seer/apps/server/internal/gitops"
	"github.com/ArnoldVanN/seer/apps/server/internal/gitops/gitopstest"
	"github.com/ArnoldVanN/seer/apps/server/internal/monitor/jobs"
	"github.com/ArnoldVanN/seer/apps/server/internal/secrets"
	"github.com/ArnoldVanN/seer/apps/server/internal/store/testdb"
	"github.com/ArnoldVanN/seer/apps/server/internal/store/users"
	adminv1 "github.com/ArnoldVanN/seer/packages/protos/gen/go/seer/admin/v1"
	"github.com/ArnoldVanN/seer/packages/protos/gen/go/seer/admin/v1/adminv1connect"
)

func TestPropose(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	const path = "seer/editor.yaml"
	gh := gitopstest.New(t, "acme/ops", nil)
	cfg, err := config.Parse([]byte(`
gitops: { repo: acme/ops, path: ` + path + `, apiUrl: ` + gh.URL + `, token: t }
endpoints:
  - { key: web, url: https://web.test, conditions: ["[STATUS] == 200"] }
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	d.Ent.Endpoint.Create().SetKey("api-made").SetName("x").SetType("push").SetIntervalSeconds(60).
		SetSpec([]byte(`{}`)).SetSource(endpoint.SourceAPI).ExecX(ctx)

	sec, err := secrets.New(d, strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	if err := sec.Set(ctx, "", "PUSH", "0123456789abcdef0123"); err != nil {
		t.Fatal(err)
	}
	if err := sec.Set(ctx, "acme", "SITE_PUSH", "0123456789abcdef0123"); err != nil {
		t.Fatal(err)
	}
	repo := gitops.New(d, cfg, sec)
	mux := http.NewServeMux()
	svc := &admin.Service{DB: d, GitOps: repo, Secrets: sec}
	editors := connect.WithInterceptors(auth.NewAdminInterceptor([]string{key}, nil, users.Editor))
	mux.Handle(adminv1connect.NewAdminServiceHandler(svc, editors))
	mux.Handle(adminv1connect.NewSecretServiceHandler(admin.SecretService{Service: svc}, editors))
	mux.Handle(adminv1connect.NewGitOpsServiceHandler(admin.GitOpsService{Service: svc}, editors))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := adminv1connect.NewAdminServiceClient(http.DefaultClient, srv.URL, bearer(key))
	secretClient := adminv1connect.NewSecretServiceClient(http.DefaultClient, srv.URL, bearer(key))
	gitopsClient := adminv1connect.NewGitOpsServiceClient(http.DefaultClient, srv.URL, bearer(key))

	st, err := gitopsClient.GetGitOps(ctx, connect.NewRequest(&adminv1.GetGitOpsRequest{}))
	if err != nil || !st.Msg.Enabled || st.Msg.Repo != "acme/ops" || st.Msg.PullRequest != nil {
		t.Fatalf("gitops before a change = %v, %v", st.Msg, err)
	}

	putEndpoint := func(e *adminv1.Endpoint) (*adminv1.PutEndpointResponse, error) {
		res, err := c.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Endpoint: e, Propose: true}))
		if err != nil {
			return nil, err
		}
		return res.Msg, nil
	}
	for name, tc := range map[string]struct {
		ep   *adminv1.Endpoint
		code connect.Code
		msg  string
	}{
		"short push token":   {&adminv1.Endpoint{Key: "cron", Type: "push", Token: "short"}, connect.CodeInvalidArgument, "at least 16"},
		"unknown secret":     {&adminv1.Endpoint{Key: "cron", Type: "push", Token: "${secret:NOPE}"}, connect.CodeInvalidArgument, "isn't in the deployment's secrets"},
		"site's secret":      {&adminv1.Endpoint{Key: "cron", Type: "push", Token: "${secret:SITE_PUSH}"}, connect.CodeInvalidArgument, "isn't in the deployment's secrets"},
		"config file key":    {&adminv1.Endpoint{Key: "web", Url: "https://web.test", Conditions: []string{"[STATUS] == 200"}}, connect.CodeFailedPrecondition, "config file"},
		"database key":       {&adminv1.Endpoint{Key: "api-made", Type: "push", Token: "${secret:PUSH}"}, connect.CodeFailedPrecondition, "stored in the database"},
		"unknown alert dest": {&adminv1.Endpoint{Key: "x", Url: "https://x.test", Conditions: []string{"[STATUS] == 200"}, Alerts: []*adminv1.Alert{{Target: "nope"}}}, connect.CodeInvalidArgument, "unknown alert target"},
	} {
		if _, err := putEndpoint(tc.ep); code(err) != tc.code || !strings.Contains(err.Error(), tc.msg) {
			t.Errorf("%s: %v, want %v with %q", name, err, tc.code, tc.msg)
		}
	}
	if len(gh.Open()) != 0 {
		t.Fatalf("rejected changes opened %v", gh.Open())
	}

	// A pasted URL is stored as a secret, and the file references it.
	tg, err := c.PutAlertTarget(ctx, connect.NewRequest(&adminv1.PutAlertTargetRequest{Propose: true, Target: &adminv1.AlertTarget{
		Key: "hook", Kind: &adminv1.AlertTarget_Webhook{Webhook: &adminv1.WebhookTarget{Url: "https://hooks.test/secret"}},
	}}))
	if err != nil || tg.Msg.ProposedIn.GetNumber() != 1 || tg.Msg.Target.GetWebhook().Url != "${secret:HOOK_URL}" {
		t.Fatalf("target: %v, %v", tg, err)
	}
	if v, err := sec.Resolve(ctx, "", "${secret:HOOK_URL}"); err != nil || v != "https://hooks.test/secret" {
		t.Errorf("stored URL = %q, %v", v, err)
	}
	// The pending target is usable by the next proposed change, and an empty
	// token keeps the one in the file.
	if _, err := putEndpoint(&adminv1.Endpoint{Key: "cron", Type: "push", Token: "fedcba9876543210fedc", Alerts: []*adminv1.Alert{{Target: "hook"}}}); err != nil {
		t.Fatal(err)
	}
	res, err := putEndpoint(&adminv1.Endpoint{Key: "cron", Type: "push", Name: "Cron", Alerts: []*adminv1.Alert{{Target: "hook"}}})
	if err != nil || res.ProposedIn.GetNumber() != 1 || res.Endpoint.Token != "fedcba9876543210fedc" {
		t.Fatalf("edit keeping the token: %v, %v", res, err)
	}
	// A new value goes to a new secret, so the applied file's reference
	// keeps working until the merge.
	if _, err := putEndpoint(&adminv1.Endpoint{Key: "cron", Type: "push", Name: "Cron", Token: "0000000000000000cafe", Alerts: []*adminv1.Alert{{Target: "hook"}}}); err != nil {
		t.Fatal(err)
	}
	if v, err := sec.Resolve(ctx, "", "${secret:CRON_TOKEN_2}"); err != nil || v != "0000000000000000cafe" {
		t.Errorf("new token = %q, %v", v, err)
	}
	if v, err := sec.Resolve(ctx, "", "${secret:CRON_TOKEN}"); err != nil || v != "fedcba9876543210fedc" {
		t.Errorf("previous token = %q, %v", v, err)
	}
	// An empty token on a new endpoint is generated and stored.
	gen, err := putEndpoint(&adminv1.Endpoint{Key: "gen", Type: "push"})
	if err != nil || len(gen.Endpoint.Token) < config.MinPushToken {
		t.Fatalf("generated token: %v, %v", gen, err)
	}
	if v, err := sec.Resolve(ctx, "", "${secret:GEN_TOKEN}"); err != nil || v != gen.Endpoint.Token {
		t.Errorf("stored generated token = %q, %v", v, err)
	}
	// The pull request's references count as uses, so its secrets can't be
	// deleted before the merge.
	if _, err := secretClient.DeleteSecret(ctx, connect.NewRequest(&adminv1.DeleteSecretRequest{Name: "GEN_TOKEN"})); code(err) != connect.CodeFailedPrecondition {
		t.Errorf("deleting a secret the pull request references: %v", err)
	}
	// The response keeps references outside the token.
	ref, err := putEndpoint(&adminv1.Endpoint{Key: "keyed", Url: "https://api.test/?key=${secret:PUSH}", Conditions: []string{"[STATUS] == 200"}})
	if err != nil || ref.Endpoint.Url != "https://api.test/?key=${secret:PUSH}" {
		t.Errorf("proposed url = %q, %v", ref.GetEndpoint().GetUrl(), err)
	}
	file := gh.File("seer/editor", path)
	if !strings.Contains(file, "${secret:HOOK_URL}") || !strings.Contains(file, "${secret:CRON_TOKEN_2}") || !strings.Contains(file, "${secret:GEN_TOKEN}") ||
		strings.Contains(file, "hooks.test/secret") || strings.Contains(file, "cafe") || !strings.Contains(file, "name: Cron") {
		t.Errorf("file:\n%s", file)
	}

	// Until the merge, Get shows the pull request's definition, so the next
	// edit builds on it.
	pend, err := c.GetEndpoint(ctx, connect.NewRequest(&adminv1.GetEndpointRequest{Key: "cron"}))
	if err != nil || pend.Msg.ProposedIn.GetNumber() != 1 || pend.Msg.Endpoint.Name != "Cron" || pend.Msg.Repo != "acme/ops" {
		t.Fatalf("pending endpoint = %v, %v", pend, err)
	}
	if web, err := c.GetEndpoint(ctx, connect.NewRequest(&adminv1.GetEndpointRequest{Key: "web"})); err != nil || web.Msg.ProposedIn != nil {
		t.Errorf("config file endpoint while a pull request is open = %v, %v", web, err)
	}

	gh.Merge(t)
	if _, err := repo.Deployment().Pull(ctx); err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	got, err := c.GetEndpoint(ctx, connect.NewRequest(&adminv1.GetEndpointRequest{Key: "cron"}))
	// The token is resolved, for the push URL.
	if err != nil || got.Msg.Repo != "acme/ops" || got.Msg.Endpoint.Alerts[0].Target != "hook" || got.Msg.ProposedIn != nil ||
		got.Msg.Endpoint.Token != "0000000000000000cafe" {
		t.Fatalf("merged endpoint = %v, %v", got, err)
	}
	if web, err := c.GetEndpoint(ctx, connect.NewRequest(&adminv1.GetEndpointRequest{Key: "web"})); err != nil || web.Msg.Repo != "" {
		t.Errorf("config file endpoint repo = %q, %v", web.Msg.GetRepo(), err)
	}

	// Deleting a repository definition proposes its removal. A database row
	// is deleted from the database.
	del, err := c.DeleteEndpoint(ctx, connect.NewRequest(&adminv1.DeleteEndpointRequest{Key: "cron", Propose: true}))
	if err != nil || del.Msg.ProposedIn.GetNumber() != 2 || strings.Contains(gh.File("seer/editor", path), "key: cron") {
		t.Fatalf("delete repository endpoint: %v, %v", del, err)
	}
	if _, err := c.DeleteEndpoint(ctx, connect.NewRequest(&adminv1.DeleteEndpointRequest{Key: "api-made", Propose: true, Purge: true})); err != nil {
		t.Fatal(err)
	}
	if d.Ent.Endpoint.Query().Where(endpoint.Key("api-made")).ExistX(ctx) {
		t.Error("database endpoint not deleted")
	}

	// Creating takes a new key, as in the database.
	_, err = c.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Propose: true, CreateOnly: true,
		Endpoint: &adminv1.Endpoint{Key: "cron", Type: "push", Token: "${secret:PUSH}"}}))
	if code(err) != connect.CodeAlreadyExists {
		t.Errorf("creating a key the repository has: %v, want already exists", err)
	}
	if _, err := c.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Propose: true, CreateOnly: true,
		Endpoint: &adminv1.Endpoint{Key: "fresh", Type: "push", Token: "${secret:PUSH}"}})); err != nil {
		t.Errorf("creating a new key: %v", err)
	}

	d.Ent.Site.Create().SetKey("shop").SetHosts([]string{"shop.test"}).SetPosition(1000).SetUI([]byte(`{}`)).SetSource(site.SourceAPI).ExecX(ctx)
	_, err = c.PutSite(ctx, connect.NewRequest(&adminv1.PutSiteRequest{Propose: true, Site: &adminv1.Site{Key: "acme", Hosts: []string{"shop.test"}}}))
	if code(err) != connect.CodeAlreadyExists || !strings.Contains(err.Error(), "already on site") {
		t.Errorf("proposing a database site's host: %v, want already exists", err)
	}

	plain := &admin.Service{DB: d}
	if _, err := plain.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Propose: true, Endpoint: &adminv1.Endpoint{Key: "y", Type: "push", Token: "${secret:PUSH}"}})); code(err) != connect.CodeFailedPrecondition {
		t.Errorf("propose without gitops: %v, want failed precondition", err)
	}
	d.Ent.Endpoint.Create().SetKey("api-kept").SetName("api-kept").SetType("push").
		SetIntervalSeconds(60).SetSpec([]byte(`{}`)).SetSource(endpoint.SourceAPI).ExecX(ctx)
	if _, err := plain.DeleteEndpoint(ctx, connect.NewRequest(&adminv1.DeleteEndpointRequest{Key: "api-kept", Propose: true})); code(err) != connect.CodeFailedPrecondition {
		t.Errorf("propose a delete without gitops: %v, want failed precondition", err)
	}
	if !d.Ent.Endpoint.Query().Where(endpoint.Key("api-kept")).ExistX(ctx) {
		t.Error("proposing a delete without gitops deleted the database endpoint")
	}
	keyless := &admin.Service{DB: d, GitOps: gitops.New(d, cfg, nil)}
	if _, err := keyless.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Propose: true, Endpoint: &adminv1.Endpoint{Key: "y", Type: "push", Token: "0123456789abcdef0123"}})); code(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "SEER_SECRETS_KEY") {
		t.Errorf("pasted token without a secrets key: %v, want invalid argument", err)
	}
}

// Items of a site with its own repository are proposed there, and resolve
// their references in the site's secrets.
func TestProposeSiteRepo(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	ops := gitopstest.New(t, "acme/ops", nil)
	status := gitopstest.New(t, "acme/status", nil)
	cfg, err := config.Parse([]byte(`
gitops: { repo: acme/ops, path: seer.yaml, apiUrl: ` + ops.URL + `, token: t }
endpoints: [{ key: web, url: https://web.test, conditions: ["[STATUS] == 200"] }]
dashboards: [{ key: main, site: acme, sections: [{ endpoints: [web] }] }]
sites:
  - key: acme
    gitops: { repo: acme/status, path: seer.yaml, apiUrl: ` + status.URL + `, token: t }
  - { key: beta, hosts: [beta.test] }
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
	if err := sec.Set(ctx, "acme", "ACME_PUSH", "0123456789abcdef0123"); err != nil {
		t.Fatal(err)
	}
	repos := gitops.New(d, cfg, sec)
	svc := &admin.Service{DB: d, GitOps: repos, Secrets: sec}
	editors := connect.WithInterceptors(auth.NewAdminInterceptor([]string{key}, nil, users.Editor))
	mux := http.NewServeMux()
	mux.Handle(adminv1connect.NewAdminServiceHandler(svc, editors))
	mux.Handle(adminv1connect.NewGitOpsServiceHandler(admin.GitOpsService{Service: svc}, editors))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := adminv1connect.NewAdminServiceClient(http.DefaultClient, srv.URL, bearer(key))
	gitopsClient := adminv1connect.NewGitOpsServiceClient(http.DefaultClient, srv.URL, bearer(key))

	put := func(site, token string) (*connect.Response[adminv1.PutEndpointResponse], error) {
		return c.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Propose: true, CreateOnly: true,
			Endpoint: &adminv1.Endpoint{Key: "cron-" + site, Type: "push", Token: token, Site: site}}))
	}
	// The site's secrets, not the deployment's.
	res, err := put("acme", "${secret:ACME_PUSH}")
	if err != nil || res.Msg.ProposedIn.GetNumber() != 1 || res.Msg.Endpoint.Token != "${secret:ACME_PUSH}" {
		t.Fatalf("put to the site's repository: %v, %v", res, err)
	}
	if f := status.File("seer/acme", "seer.yaml"); !strings.Contains(f, "key: cron-acme") || strings.Contains(f, "site:") {
		t.Errorf("site's file:\n%s", f)
	}
	// A site without a repository goes to the deployment's.
	if _, err := put("beta", ""); err != nil {
		t.Fatal(err)
	}
	if f := ops.File("seer/editor", "seer.yaml"); !strings.Contains(f, "key: cron-beta") || strings.Contains(f, "cron-acme") {
		t.Errorf("deployment's file:\n%s", f)
	}

	got, err := c.GetEndpoint(ctx, connect.NewRequest(&adminv1.GetEndpointRequest{Key: "cron-acme"}))
	if err != nil || got.Msg.Repo != "acme/status" || got.Msg.ProposedIn.GetNumber() != 1 || got.Msg.Endpoint.Site != "acme" {
		t.Fatalf("get from the site's pull request: %v, %v", got, err)
	}
	st, err := gitopsClient.GetGitOps(ctx, connect.NewRequest(&adminv1.GetGitOpsRequest{}))
	if err != nil || len(st.Msg.Sites) != 1 || st.Msg.Sites[0].Site != "acme" || st.Msg.Sites[0].PullRequest.GetNumber() != 1 {
		t.Fatalf("gitops = %v, %v", st, err)
	}

	// After the merge, the row records the site's repository.
	status.Merge(t)
	site, err := repos.Site(ctx, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := site.Pull(ctx); err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	row := d.Ent.Endpoint.Query().Where(endpoint.Key("cron-acme")).OnlyX(ctx)
	if row.Site != "acme" || row.Origin != config.SiteSource("acme") {
		t.Errorf("row after the merge: site %q, origin %q", row.Site, row.Origin)
	}
	list, err := c.ListEndpoints(ctx, connect.NewRequest(&adminv1.ListEndpointsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range list.Msg.Endpoints {
		if e.Key == "cron-acme" && e.Repo != "acme/status" {
			t.Errorf("listed repository %q", e.Repo)
		}
	}

	// Moving it to another site would leave the site's repository.
	_, err = c.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Propose: true,
		Endpoint: &adminv1.Endpoint{Key: "cron-acme", Type: "push", Token: "${secret:ACME_PUSH}", Site: "beta"}}))
	if err == nil || !strings.Contains(err.Error(), "only holds the site's items") {
		t.Errorf("move to another site: %v", err)
	}
	// Deleting proposes in the site's repository.
	del, err := c.DeleteEndpoint(ctx, connect.NewRequest(&adminv1.DeleteEndpointRequest{Key: "cron-acme", Propose: true}))
	if err != nil || del.Msg.ProposedIn.GetNumber() != 2 || strings.Contains(status.File("seer/acme", "seer.yaml"), "cron-acme") {
		t.Errorf("delete: %v, %v", del, err)
	}
}
