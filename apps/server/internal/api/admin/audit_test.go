package admin_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/ArnoldVanN/argus/apps/server/internal/api/admin"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/auth"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/sessions"
	"github.com/ArnoldVanN/argus/apps/server/internal/audit"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/jobs"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/session"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/sites"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/testdb"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/users"
	adminv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1/adminv1connect"
	commonv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/common/v1"
	privatev1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/private/v1"
)

func TestAuditLog(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()

	cfg, err := config.Parse([]byte(`
endpoints:
  - { key: web, url: "https://example.com", conditions: ["[STATUS] == 200"] }
dashboards: [{ key: main, sections: [{ endpoints: [web] }] }]
sites:
  - key: main
    hosts: [status.aquila.test]
    dashboards: [main]
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}

	const secret = "fedcba9876543210fedcba9876543210"
	sessionStore, people := session.New(d), users.New(d)
	signed := &auth.Signed{Secret: secret, Sessions: sessionStore, Users: people}
	audited := admin.AuditInterceptor(d.Ent)
	mux := http.NewServeMux()
	mux.Handle(adminv1connect.NewAdminServiceHandler(
		&admin.Service{DB: d, SMTP: cfg.SMTP, Sites: sites.New(d, cfg.UI)},
		connect.WithInterceptors(auth.NewAdminInterceptor([]string{key}, signed, users.Editor), audited),
	))
	mux.Handle(adminv1connect.NewUserServiceHandler(
		&admin.UserService{Users: people, Sessions: sessionStore},
		connect.WithInterceptors(auth.NewAdminInterceptor([]string{key}, signed, users.Admin), audited),
	))
	mux.Handle(adminv1connect.NewAuditServiceHandler(
		admin.AuditService{Ent: d.Ent},
		connect.WithInterceptors(auth.NewAdminInterceptor([]string{key}, signed, users.Admin)),
	))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := adminv1connect.NewAdminServiceClient(http.DefaultClient, srv.URL, bearer(key))
	log := adminv1connect.NewAuditServiceClient(http.DefaultClient, srv.URL, bearer(key))
	list := func(t *testing.T, req *adminv1.ListAuditEntriesRequest) []*adminv1.AuditEntry {
		t.Helper()
		resp, err := log.ListAuditEntries(ctx, connect.NewRequest(req))
		if err != nil {
			t.Fatal(err)
		}
		return resp.Msg.Entries
	}
	latest := func(t *testing.T) *adminv1.AuditEntry {
		t.Helper()
		es := list(t, &adminv1.ListAuditEntriesRequest{PageSize: 1})
		if len(es) == 0 {
			t.Fatal("no entries")
		}
		return es[0]
	}
	changed := func(e *adminv1.AuditEntry, field string) *adminv1.AuditChange {
		for _, ch := range e.Changes {
			if ch.Field == field {
				return ch
			}
		}
		return nil
	}

	t.Run("config sync", func(t *testing.T) {
		es := list(t, &adminv1.ListAuditEntriesRequest{Actor: audit.SystemConfig})
		var kinds []string
		for _, e := range es {
			if e.Actor.Kind != adminv1.ActorKind_ACTOR_KIND_SYSTEM || e.Action != audit.ActionCreate {
				t.Errorf("entry %+v, want a system create", e)
			}
			kinds = append(kinds, e.Kind+" "+e.Key)
		}
		if got := strings.Join(kinds, ", "); !strings.Contains(got, "endpoint web") || !strings.Contains(got, "site main") {
			t.Errorf("config sync entries = %s, want endpoint web and site main", got)
		}

		cfg2, err := config.Parse([]byte(`
endpoints:
  - { key: web, url: "https://example.com", interval: 30s, conditions: ["[STATUS] == 200"] }
dashboards: [{ key: main, sections: [{ endpoints: [web] }] }]
sites:
  - key: main
    hosts: [status.aquila.test]
    dashboards: [main]
`))
		if err != nil {
			t.Fatal(err)
		}
		if err := jobs.SyncConfig(ctx, d, cfg2, 1, "test"); err != nil {
			t.Fatal(err)
		}
		e := latest(t)
		if e.Kind != audit.KindEndpoint || e.Action != audit.ActionUpdate || len(e.Changes) != 1 {
			t.Fatalf("after editing the config: %+v, want one change to endpoint web", e)
		}
		if ch := e.Changes[0]; ch.Field != "interval" || ch.OldValue != `"1m0s"` || ch.NewValue != `"30s"` {
			t.Errorf("change = %+v, want interval from 1m0s to 30s", ch)
		}
	})

	put := func(t *testing.T, e *adminv1.Endpoint) {
		t.Helper()
		if _, err := c.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Endpoint: e})); err != nil {
			t.Fatal(err)
		}
	}
	api := func() *adminv1.Endpoint {
		return &adminv1.Endpoint{
			Key: "api", Name: "API", Site: "main", Url: "https://api.example.com",
			Interval: durationpb.New(time.Minute), Conditions: []string{"[STATUS] == 200"},
			Headers: map[string]string{"X-Token": "first-value"},
		}
	}

	t.Run("api key writes", func(t *testing.T) {
		put(t, api())
		e := latest(t)
		if e.Action != audit.ActionCreate || e.Kind != audit.KindEndpoint || e.Key != "api" || e.Site != "main" || e.Name != "API" {
			t.Fatalf("create = %+v", e)
		}
		if e.Actor.Kind != adminv1.ActorKind_ACTOR_KIND_API_KEY || e.Actor.Id != "3eb1bd43" {
			t.Errorf("actor = %+v, want the key's fingerprint", e.Actor)
		}
		if ch := changed(e, "headers.X-Token"); ch == nil || !ch.Redacted || ch.NewValue != "" {
			t.Errorf("header change = %+v, want it redacted", ch)
		}

		put(t, api())
		if again := latest(t); again.Id != e.Id {
			t.Errorf("repeating the put recorded %+v", again)
		}

		ep := api()
		ep.Interval = durationpb.New(30 * time.Second)
		ep.Headers["X-Token"] = "second-value"
		put(t, ep)
		e = latest(t)
		if e.Action != audit.ActionUpdate || len(e.Changes) != 2 {
			t.Fatalf("update = %+v, want two changes", e)
		}
		if ch := changed(e, "interval"); ch == nil || ch.OldValue != `"1m0s"` || ch.NewValue != `"30s"` {
			t.Errorf("interval change = %+v", ch)
		}
		for _, ch := range e.Changes {
			if strings.Contains(ch.OldValue+ch.NewValue, "value") {
				t.Errorf("change %+v holds a header value", ch)
			}
		}

		ep = api()
		ep.Interval = durationpb.New(30 * time.Second)
		ep.Url = "https://bot:s3cret@api.example.com/health?key=abc"
		put(t, ep)
		e = latest(t)
		if ch := changed(e, "url"); ch == nil || strings.Contains(ch.NewValue, "s3cret") || strings.Contains(ch.NewValue, "abc") {
			t.Errorf("url change = %+v, want the credentials scrubbed", ch)
		}
		ep.Url = "https://bot:other@api.example.com/health?key=abc"
		put(t, ep)
		if ch := changed(latest(t), "url"); ch == nil || !ch.Redacted {
			t.Errorf("changing only the password: %+v, want a redacted url change", latest(t).Changes)
		}

		before := latest(t).Id
		bad := api()
		bad.Type = "nope"
		if _, err := c.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Endpoint: bad})); err == nil {
			t.Fatal("an invalid put succeeded")
		}
		if latest(t).Id != before {
			t.Errorf("a failed put recorded %+v", latest(t))
		}

		if _, err := c.DeleteEndpoint(ctx, connect.NewRequest(&adminv1.DeleteEndpointRequest{Site: "main", Key: "api"})); err != nil {
			t.Fatal(err)
		}
		e = latest(t)
		if ch := changed(e, "enabled"); e.Action != audit.ActionDelete || ch == nil || ch.NewValue != "false" {
			t.Errorf("delete without purge = %+v, want a delete with enabled false", e)
		}

		if _, err := c.DeleteEndpoint(ctx, connect.NewRequest(&adminv1.DeleteEndpointRequest{Site: "main", Key: "api", Purge: true})); err != nil {
			t.Fatal(err)
		}
		if e = latest(t); e.Action != audit.ActionDelete || e.Key != "api" || e.Name != "API" {
			t.Errorf("delete = %+v", e)
		}
	})

	t.Run("signed-in user", func(t *testing.T) {
		sessionRPC := &sessions.Service{Store: sessionStore, Users: people}
		if _, err := sessionRPC.CreateSession(ctx, connect.NewRequest(&privatev1.CreateSessionRequest{Subject: "oidc:ed", Name: "Ed"})); err != nil {
			t.Fatal(err)
		}
		admins := adminv1connect.NewUserServiceClient(http.DefaultClient, srv.URL, bearer(key))
		if _, err := admins.SetUserRole(ctx, connect.NewRequest(&adminv1.SetUserRoleRequest{Subject: "oidc:ed", Role: commonv1.Role_ROLE_EDITOR})); err != nil {
			t.Fatal(err)
		}
		e := latest(t)
		if e.Kind != audit.KindUser || e.Key != "oidc:ed" || e.Site != "" {
			t.Fatalf("role change = %+v", e)
		}
		if ch := changed(e, "role"); ch == nil || ch.OldValue != `"none"` || ch.NewValue != `"editor"` {
			t.Errorf("role change = %+v", e.Changes)
		}

		s, err := sessionRPC.CreateSession(ctx, connect.NewRequest(&privatev1.CreateSessionRequest{Subject: "oidc:ed", Name: "Ed"}))
		if err != nil {
			t.Fatal(err)
		}
		tok, err := auth.Mint(secret, s.Msg.Id, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		ed := adminv1connect.NewAdminServiceClient(http.DefaultClient, srv.URL, bearer(tok))
		if _, err := ed.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Endpoint: api()})); err != nil {
			t.Fatal(err)
		}
		e = latest(t)
		if e.Actor.Kind != adminv1.ActorKind_ACTOR_KIND_USER || e.Actor.Id != "oidc:ed" || e.Actor.Name != "Ed" {
			t.Errorf("actor = %+v, want Ed", e.Actor)
		}
		edLog := adminv1connect.NewAuditServiceClient(http.DefaultClient, srv.URL, bearer(tok))
		if _, err := edLog.ListAuditEntries(ctx, connect.NewRequest(&adminv1.ListAuditEntriesRequest{})); code(err) != connect.CodePermissionDenied {
			t.Errorf("an editor listed entries: %v, want permission denied", err)
		}
	})

	t.Run("filters and pages", func(t *testing.T) {
		for _, e := range list(t, &adminv1.ListAuditEntriesRequest{Site: "main", PageSize: 500}) {
			if e.Site != "main" {
				t.Errorf("site filter returned %+v", e)
			}
		}
		for _, e := range list(t, &adminv1.ListAuditEntriesRequest{DeploymentOnly: true, PageSize: 500}) {
			if e.Site != "" {
				t.Errorf("deployment filter returned %+v", e)
			}
		}
		all := list(t, &adminv1.ListAuditEntriesRequest{PageSize: 500})
		var paged []*adminv1.AuditEntry
		token := ""
		for {
			resp, err := log.ListAuditEntries(ctx, connect.NewRequest(&adminv1.ListAuditEntriesRequest{PageSize: 2, PageToken: token}))
			if err != nil {
				t.Fatal(err)
			}
			paged = append(paged, resp.Msg.Entries...)
			if token = resp.Msg.NextPageToken; token == "" {
				break
			}
		}
		if len(paged) != len(all) {
			t.Errorf("pages hold %d entries, want %d", len(paged), len(all))
		}
	})
}
