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
	"github.com/ArnoldVanN/seer/apps/server/internal/store/testdb"
	"github.com/ArnoldVanN/seer/apps/server/internal/store/users"
	adminv1 "github.com/ArnoldVanN/seer/packages/protos/gen/go/seer/admin/v1"
	"github.com/ArnoldVanN/seer/packages/protos/gen/go/seer/admin/v1/adminv1connect"
)

func TestPropose(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	t.Setenv("SEER_TEST_PUSH", "0123456789abcdef0123")
	t.Setenv("SEER_TEST_HOOK", "https://hooks.test/secret")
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

	repo := gitops.New(d, cfg)
	mux := http.NewServeMux()
	mux.Handle(adminv1connect.NewAdminServiceHandler(
		&admin.Service{DB: d, GitOps: repo},
		connect.WithInterceptors(auth.NewAdminInterceptor([]string{key}, nil, users.Editor)),
	))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := adminv1connect.NewAdminServiceClient(http.DefaultClient, srv.URL, bearer(key))

	st, err := c.GetGitOps(ctx, connect.NewRequest(&adminv1.GetGitOpsRequest{}))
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
		"plain push token":   {&adminv1.Endpoint{Key: "cron", Type: "push", Token: "0123456789abcdef0123"}, connect.CodeInvalidArgument, "${VAR} reference"},
		"unset variable":     {&adminv1.Endpoint{Key: "cron", Type: "push", Token: "${SEER_TEST_NOPE}"}, connect.CodeInvalidArgument, "isn't set"},
		"config file key":    {&adminv1.Endpoint{Key: "web", Url: "https://web.test", Conditions: []string{"[STATUS] == 200"}}, connect.CodeFailedPrecondition, "config file"},
		"database key":       {&adminv1.Endpoint{Key: "api-made", Type: "push", Token: "${SEER_TEST_PUSH}"}, connect.CodeFailedPrecondition, "stored in the database"},
		"unknown alert dest": {&adminv1.Endpoint{Key: "x", Url: "https://x.test", Conditions: []string{"[STATUS] == 200"}, Alerts: []*adminv1.Alert{{Target: "nope"}}}, connect.CodeInvalidArgument, "unknown alert target"},
	} {
		if _, err := putEndpoint(tc.ep); code(err) != tc.code || !strings.Contains(err.Error(), tc.msg) {
			t.Errorf("%s: %v, want %v with %q", name, err, tc.code, tc.msg)
		}
	}
	if len(gh.Open()) != 0 {
		t.Fatalf("rejected changes opened %v", gh.Open())
	}

	_, err = c.PutAlertTarget(ctx, connect.NewRequest(&adminv1.PutAlertTargetRequest{Propose: true, Target: &adminv1.AlertTarget{
		Key: "hook", Kind: &adminv1.AlertTarget_Webhook{Webhook: &adminv1.WebhookTarget{Url: "https://hooks.test/plain"}},
	}}))
	if code(err) != connect.CodeInvalidArgument {
		t.Errorf("target with a plain URL: %v, want invalid argument", err)
	}
	tg, err := c.PutAlertTarget(ctx, connect.NewRequest(&adminv1.PutAlertTargetRequest{Propose: true, Target: &adminv1.AlertTarget{
		Key: "hook", Kind: &adminv1.AlertTarget_Webhook{Webhook: &adminv1.WebhookTarget{Url: "${SEER_TEST_HOOK}"}},
	}}))
	if err != nil || tg.Msg.ProposedIn.GetNumber() != 1 {
		t.Fatalf("target: %v, %v", tg, err)
	}
	// The pending target is usable by the next proposed change, and an empty
	// token keeps the one in the file.
	if _, err := putEndpoint(&adminv1.Endpoint{Key: "cron", Type: "push", Token: "${SEER_TEST_PUSH}", Alerts: []*adminv1.Alert{{Target: "hook"}}}); err != nil {
		t.Fatal(err)
	}
	res, err := putEndpoint(&adminv1.Endpoint{Key: "cron", Type: "push", Name: "Cron", Alerts: []*adminv1.Alert{{Target: "hook"}}})
	if err != nil || res.ProposedIn.GetNumber() != 1 || res.Endpoint.Token != "${SEER_TEST_PUSH}" {
		t.Fatalf("edit keeping the token: %v, %v", res, err)
	}
	file := gh.File("seer/editor", path)
	if !strings.Contains(file, "${SEER_TEST_HOOK}") || strings.Contains(file, "hooks.test/secret") || !strings.Contains(file, "name: Cron") {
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
	if _, err := repo.Pull(ctx); err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	got, err := c.GetEndpoint(ctx, connect.NewRequest(&adminv1.GetEndpointRequest{Key: "cron"}))
	// Served from the file, so the token is the reference, not its value.
	if err != nil || got.Msg.Repo != "acme/ops" || got.Msg.Endpoint.Alerts[0].Target != "hook" || got.Msg.ProposedIn != nil ||
		got.Msg.Endpoint.Token != "${SEER_TEST_PUSH}" {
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
		Endpoint: &adminv1.Endpoint{Key: "cron", Type: "push", Token: "${SEER_TEST_PUSH}"}}))
	if code(err) != connect.CodeAlreadyExists {
		t.Errorf("creating a key the repository has: %v, want already exists", err)
	}
	if _, err := c.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Propose: true, CreateOnly: true,
		Endpoint: &adminv1.Endpoint{Key: "fresh", Type: "push", Token: "${SEER_TEST_PUSH}"}})); err != nil {
		t.Errorf("creating a new key: %v", err)
	}

	d.Ent.Site.Create().SetKey("shop").SetHosts([]string{"shop.test"}).SetPosition(1000).SetUI([]byte(`{}`)).SetSource(site.SourceAPI).ExecX(ctx)
	_, err = c.PutSite(ctx, connect.NewRequest(&adminv1.PutSiteRequest{Propose: true, Site: &adminv1.Site{Key: "acme", Hosts: []string{"shop.test"}}}))
	if code(err) != connect.CodeAlreadyExists || !strings.Contains(err.Error(), "already on site") {
		t.Errorf("proposing a database site's host: %v, want already exists", err)
	}

	plain := &admin.Service{DB: d}
	if _, err := plain.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Propose: true, Endpoint: &adminv1.Endpoint{Key: "y", Type: "push", Token: "${SEER_TEST_PUSH}"}})); code(err) != connect.CodeFailedPrecondition {
		t.Errorf("propose without gitops: %v, want failed precondition", err)
	}
}
