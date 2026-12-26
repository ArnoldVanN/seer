package admin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/ArnoldVanN/argus/apps/server/ent/alerttarget"
	"github.com/ArnoldVanN/argus/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/admin"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/push"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/scheduler"
	"github.com/ArnoldVanN/argus/apps/server/internal/secrets"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/testdb"
	adminv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1"
)

func TestEditorSecrets(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	sec, err := secrets.New(d, strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	s := &admin.Service{DB: d, Secrets: sec}
	spec := func(key string) config.Endpoint {
		var e config.Endpoint
		json.Unmarshal(d.Ent.Endpoint.Query().Where(endpoint.Key(key)).OnlyX(ctx).Spec, &e) //nolint:errcheck
		return e
	}
	put := func(e *adminv1.Endpoint) *adminv1.Endpoint {
		t.Helper()
		res, err := s.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Endpoint: e}))
		if err != nil {
			t.Fatal(err)
		}
		return res.Msg.Endpoint
	}

	// A generated token is stored as a secret. The response and Get carry
	// its value, for the push URL.
	tok := put(&adminv1.Endpoint{Key: "cron", Type: "push"}).Token
	if len(tok) < config.MinPushToken || spec("cron").Token != "${secret:CRON_TOKEN}" {
		t.Fatalf("generated token %q, stored %q", tok, spec("cron").Token)
	}
	got, err := s.GetEndpoint(ctx, connect.NewRequest(&adminv1.GetEndpointRequest{Key: "cron"}))
	if err != nil || got.Msg.Endpoint.Token != tok {
		t.Fatalf("get token = %q, %v", got.Msg.GetEndpoint().GetToken(), err)
	}
	// Saving the form as shown keeps the secret.
	put(&adminv1.Endpoint{Key: "cron", Type: "push", Name: "Cron", Token: tok})
	if spec("cron").Token != "${secret:CRON_TOKEN}" {
		t.Errorf("resaved token = %q", spec("cron").Token)
	}
	if n := len(mustList(t, s)); n != 1 {
		t.Errorf("%d secrets after resaving, want 1", n)
	}

	h := push.New(d, &scheduler.Recorder{DB: d})
	h.Secrets = sec
	ping := func(token string) int {
		req := httptest.NewRequest("POST", "/push/cron", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := ping(tok); code != http.StatusOK {
		t.Errorf("ping with the secret's value: %d", code)
	}
	if code := ping("${secret:CRON_TOKEN}"); code != http.StatusNotFound {
		t.Errorf("ping with the reference: %d", code)
	}

	// A failed save restores the secret it replaced.
	_, err = s.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{CreateOnly: true,
		Endpoint: &adminv1.Endpoint{Key: "cron", Type: "push", Token: "ffffffffffffffffffff"}}))
	if connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Fatalf("create-only on a taken key: %v", err)
	}
	if v, err := sec.Resolve(ctx, "", "${secret:CRON_TOKEN}"); err != nil || v != tok {
		t.Errorf("token after a failed save = %q, %v", v, err)
	}
	// A token that references another secret isn't shown resolved.
	if err := sec.Set(ctx, "", "SLACK", "https://hooks.slack.test/T0/B0/abc"); err != nil {
		t.Fatal(err)
	}
	if got := put(&adminv1.Endpoint{Key: "leak", Type: "push", Token: "${secret:SLACK}"}).Token; got != "${secret:SLACK}" {
		t.Errorf("put token = %q, want the reference", got)
	}
	if got, err := s.GetEndpoint(ctx, connect.NewRequest(&adminv1.GetEndpointRequest{Key: "leak"})); err != nil || got.Msg.Endpoint.Token != "${secret:SLACK}" {
		t.Errorf("get token = %q, %v", got.Msg.GetEndpoint().GetToken(), err)
	}
	if _, err := s.DeleteEndpoint(ctx, connect.NewRequest(&adminv1.DeleteEndpointRequest{Key: "leak", Purge: true})); err != nil {
		t.Fatal(err)
	}
	if _, err := sec.Delete(ctx, "", "SLACK"); err != nil {
		t.Fatal(err)
	}
	// Two fields whose names map to one secret get one each.
	put(&adminv1.Endpoint{Key: "twin", Url: "https://twin.test", Conditions: []string{"[STATUS] == 200"},
		Headers: map[string]string{"X-Api-Key": "first-value", "X_Api_Key": "second-value"}})
	if h := spec("twin").Headers; h["X-Api-Key"] == h["X_Api_Key"] {
		t.Errorf("both headers reference %s", h["X-Api-Key"])
	} else if a, _ := sec.Resolve(ctx, "", h["X-Api-Key"]); a != "first-value" {
		t.Errorf("X-Api-Key = %q", a)
	} else if b, _ := sec.Resolve(ctx, "", h["X_Api_Key"]); b != "second-value" {
		t.Errorf("X_Api_Key = %q", b)
	}
	for _, k := range []string{"twin"} {
		if _, err := s.DeleteEndpoint(ctx, connect.NewRequest(&adminv1.DeleteEndpointRequest{Key: k, Purge: true})); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []struct{ site, name string }{{"", "TWIN_X_API_KEY"}, {"", "TWIN_X_API_KEY_2"}} {
		if _, err := sec.Delete(ctx, n.site, n.name); err != nil {
			t.Fatal(err)
		}
	}

	// A reference to the deployment's secrets doesn't resolve on a site.
	if err := sec.Set(ctx, "", "SHARED", "0123456789abcdef0123"); err != nil {
		t.Fatal(err)
	}
	_, err = s.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Endpoint: &adminv1.Endpoint{Key: "cron", Type: "push", Site: "acme", Token: "${secret:SHARED}"}}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "isn't in site acme's secrets") {
		t.Errorf("deployment secret on a site: %v", err)
	}

	// A credential header becomes a reference, and other headers stay.
	web := put(&adminv1.Endpoint{Key: "web", Url: "https://web.test", Conditions: []string{"[STATUS] == 200"},
		Headers: map[string]string{"Authorization": "Bearer abc123", "Accept": "text/html"}})
	if h := spec("web").Headers; h["Authorization"] != "${secret:WEB_AUTHORIZATION}" || h["Accept"] != "text/html" {
		t.Errorf("stored headers = %v", h)
	}
	if web.Headers["Authorization"] != "${secret:WEB_AUTHORIZATION}" {
		t.Errorf("response headers = %v", web.Headers)
	}

	// A pasted webhook URL is stored as a secret, and Get shows the
	// reference and the URL's host.
	_, err = s.PutAlertTarget(ctx, connect.NewRequest(&adminv1.PutAlertTargetRequest{Target: &adminv1.AlertTarget{
		Key: "ops", Kind: &adminv1.AlertTarget_Slack{Slack: &adminv1.ChatTarget{WebhookUrl: "https://hooks.slack.test/T0/B0/xyz"}},
	}}))
	if err != nil {
		t.Fatal(err)
	}
	if raw := string(d.Ent.AlertTarget.Query().Where(alerttarget.Key("ops")).OnlyX(ctx).Spec); strings.Contains(raw, "xyz") {
		t.Errorf("target spec holds the URL: %s", raw)
	}
	tg, err := s.GetAlertTarget(ctx, connect.NewRequest(&adminv1.GetAlertTargetRequest{Key: "ops"}))
	if err != nil || tg.Msg.Target.GetSlack().WebhookUrl != "${secret:OPS_URL}" || tg.Msg.UrlHost != "hooks.slack.test" {
		t.Errorf("get target = %v, %v", tg, err)
	}

	list := mustList(t, s)
	var uses []string
	for _, x := range list {
		for _, u := range x.UsedBy {
			uses = append(uses, x.Site+"/"+x.Name+" "+u.Kind+" "+u.Key)
		}
	}
	want := "/CRON_TOKEN endpoint cron,/OPS_URL alert_target ops,/WEB_AUTHORIZATION endpoint web"
	if strings.Join(uses, ",") != want {
		t.Errorf("uses = %v, want %s", uses, want)
	}
	if _, err := (admin.SecretService{Service: s}).DeleteSecret(ctx, connect.NewRequest(&adminv1.DeleteSecretRequest{Name: "OPS_URL"})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("deleting a referenced secret: %v", err)
	}
	if _, err := (admin.SecretService{Service: s}).DeleteSecret(ctx, connect.NewRequest(&adminv1.DeleteSecretRequest{Name: "SHARED"})); err != nil {
		t.Errorf("deleting an unreferenced secret: %v", err)
	}
	if _, err := (admin.SecretService{Service: s}).PutSecret(ctx, connect.NewRequest(&adminv1.PutSecretRequest{Name: "OPS_URL", Value: "x", CreateOnly: true})); connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Errorf("creating a taken name: %v", err)
	}

	// Without ARGUS_SECRETS_KEY, the editor stores values as before.
	plain := &admin.Service{DB: d}
	if _, err := plain.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Endpoint: &adminv1.Endpoint{Key: "nokey", Type: "push", Token: "0123456789abcdef0123"}})); err != nil {
		t.Fatal(err)
	}
	if spec("nokey").Token != "0123456789abcdef0123" {
		t.Errorf("token without a key = %q", spec("nokey").Token)
	}
	if _, err := (admin.SecretService{Service: plain}).PutSecret(ctx, connect.NewRequest(&adminv1.PutSecretRequest{Name: "X", Value: "x"})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("put secret without a key: %v", err)
	}
}

func mustList(t *testing.T, s *admin.Service) []*adminv1.Secret {
	t.Helper()
	res, err := (admin.SecretService{Service: s}).ListSecrets(context.Background(), connect.NewRequest(&adminv1.ListSecretsRequest{}))
	if err != nil || !res.Msg.Enabled {
		t.Fatalf("list secrets = %v, %v", res, err)
	}
	return res.Msg.Secrets
}

func TestListSecretsKeyRotation(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	oldKey, newKey := strings.Repeat("o", 32), strings.Repeat("n", 32)
	old, err := secrets.New(d, oldKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := old.Set(ctx, "", "TOKEN", "value"); err != nil {
		t.Fatal(err)
	}
	list := func(sec *secrets.Store) *adminv1.KeyRotation {
		t.Helper()
		res, err := (admin.SecretService{Service: &admin.Service{DB: d, Secrets: sec}}).ListSecrets(ctx, connect.NewRequest(&adminv1.ListSecretsRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		return res.Msg.KeyRotation
	}
	if r := list(old); r != nil {
		t.Errorf("without a rotation = %v, want unset", r)
	}

	rotating, err := secrets.New(d, newKey, oldKey)
	if err != nil {
		t.Fatal(err)
	}
	d.Ent.Replica.Create().SetID("a").SetHostname("a").SetKeyID(rotating.KeyID()).SetLastHeartbeat(time.Now()).ExecX(ctx)
	d.Ent.Replica.Create().SetID("b").SetHostname("b").SetKeyID(old.KeyID()).SetLastHeartbeat(time.Now()).ExecX(ctx)
	if r := list(rotating); !r.GetPreviousKey() || r.GetReplicas() != 2 || r.GetReplicasOnKey() != 1 || r.GetPending() != 1 || r.GetUnreadable() != 0 {
		t.Errorf("while rotating = %v", r)
	}

	changed, err := secrets.New(d, newKey)
	if err != nil {
		t.Fatal(err)
	}
	if r := list(changed); r.GetPreviousKey() || r.GetUnreadable() != 1 {
		t.Errorf("after changing the key without the previous one = %v", r)
	}
}
