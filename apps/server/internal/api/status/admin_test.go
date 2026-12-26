package status

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/ArnoldVanN/argus/apps/server/internal/api/auth"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/jobs"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/events"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/session"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/sites"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/testdb"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/users"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1/adminv1connect"
	commonv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/common/v1"
)

func TestAdminStatus(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	cfg, err := config.Parse([]byte(`
sites:
  - { key: home, hosts: [status.home.test], dashboards: [home] }
  - { key: acme, hosts: [status.acme.test], dashboards: [acme, acme-ops] }
  - { key: internal, hosts: [internal.test], dashboards: [internal], private: true, allowedGroups: [sre] }
endpoints:
  - { key: blog, url: "http://x", conditions: ["[STATUS] == 200"] }
  - { key: api, url: "http://y", conditions: ["[STATUS] == 200"] }
  - { key: db, url: "tcp://z:5432", conditions: ["[CONNECTED] == true"] }
dashboards:
  - { key: home,     sections: [{ endpoints: [blog] }] }
  - { key: acme,     sections: [{ endpoints: [api] }] }
  - { key: acme-ops, sections: [{ endpoints: [api, db] }], visibility: private, allowedGroups: [sre] }
  - { key: internal, sections: [{ endpoints: [db] }] }
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	const key = "test-admin-key"
	st := sites.New(d, cfg.UI)
	mux := http.NewServeMux()
	mux.Handle(adminv1connect.NewAdminStatusServiceHandler(NewAdmin(d, events.NewBus(d.DSN), st, session.New(d)),
		connect.WithInterceptors(auth.NewAdminInterceptor([]string{key}, nil, users.Editor), RequireSite(st))))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := func(bearer, site string) adminv1connect.AdminStatusServiceClient {
		return adminv1connect.NewAdminStatusServiceClient(http.DefaultClient, srv.URL,
			connect.WithInterceptors(connect.UnaryInterceptorFunc(
				func(next connect.UnaryFunc) connect.UnaryFunc {
					return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
						if bearer != "" {
							req.Header().Set("Authorization", "Bearer "+bearer)
						}
						if site != "" {
							req.Header().Set(SiteHeader, site)
						}
						return next(ctx, req)
					}
				})))
	}
	list := func(c adminv1connect.AdminStatusServiceClient) ([]string, error) {
		res, err := c.ListDashboards(ctx, connect.NewRequest(&commonv1.ListDashboardsRequest{}))
		if err != nil {
			return nil, err
		}
		return keys(res.Msg), nil
	}

	for site, want := range map[string][]string{
		"acme":     {"acme", "acme-ops"},
		"internal": {"internal"},
		"home":     {"home"},
	} {
		got, err := list(client(key, site))
		if err != nil {
			t.Fatalf("%s: %v", site, err)
		}
		if !equal(got, want) {
			t.Errorf("%s: dashboards = %v, want %v, private ones included", site, got, want)
		}
	}

	acme := client(key, "acme")
	if _, err := acme.GetEndpointHistory(ctx, connect.NewRequest(&commonv1.GetEndpointHistoryRequest{Key: "db"})); err != nil {
		t.Errorf("history of an endpoint only a private dashboard shows: %v", err)
	}
	if _, err := acme.GetDashboard(ctx, connect.NewRequest(&commonv1.GetDashboardRequest{Key: "home"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("another site's dashboard err = %v, want not found", err)
	}

	for name, c := range map[string]struct {
		client adminv1connect.AdminStatusServiceClient
		code   connect.Code
	}{
		"no site":         {client(key, ""), connect.CodeInvalidArgument},
		"unknown site":    {client(key, "nope"), connect.CodeNotFound},
		"no key":          {client("", "acme"), connect.CodeUnauthenticated},
		"no key, unknown": {client("", "nope"), connect.CodeUnauthenticated},
		"wrong key":       {client("wrong", "acme"), connect.CodeUnauthenticated},
	} {
		if _, err := list(c.client); connect.CodeOf(err) != c.code {
			t.Errorf("%s: err = %v, want %v", name, err, c.code)
		}
	}
}

// A web app session token opens admin streams too, so revoking the session
// has to end them.
func TestAdminStreamRevoked(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	cfg, err := config.Parse([]byte(`
sites:
  - { key: acme, hosts: [status.acme.test], dashboards: [acme-ops] }
endpoints:
  - { key: api, url: "http://y", conditions: ["[STATUS] == 200"] }
dashboards:
  - { key: acme-ops, sections: [{ endpoints: [api] }], visibility: private }
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	defer func(was time.Duration) { refreshKeysEvery = was }(refreshKeysEvery)
	refreshKeysEvery = 50 * time.Millisecond

	const secret = "fedcba9876543210fedcba9876543210"
	sessions, people := session.New(d), users.New(d)
	editor := session.User{Subject: "ed", Name: "ed"}
	if err := people.SignIn(ctx, editor); err != nil {
		t.Fatal(err)
	}
	if _, err := people.SetRole(ctx, editor.Subject, users.Editor); err != nil {
		t.Fatal(err)
	}
	id, _, err := sessions.Create(ctx, editor, "test", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	tok, err := auth.Mint(secret, id, time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	st := sites.New(d, cfg.UI)
	signed := &auth.Signed{Secret: secret, Sessions: sessions, Users: people}
	mux := http.NewServeMux()
	mux.Handle(adminv1connect.NewAdminStatusServiceHandler(NewAdmin(d, events.NewBus(d.DSN), st, sessions),
		connect.WithInterceptors(auth.NewAdminInterceptor(nil, signed, users.Editor), RequireSite(st))))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req := connect.NewRequest(&commonv1.WatchStatusRequest{DashboardKey: "acme-ops"})
	req.Header().Set("Authorization", "Bearer "+tok)
	req.Header().Set(SiteHeader, "acme")
	stream, err := adminv1connect.NewAdminStatusServiceClient(http.DefaultClient, srv.URL).WatchStatus(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if !stream.Receive() {
		t.Fatalf("stream didn't open: %v", stream.Err())
	}

	if err := sessions.Revoke(ctx, id); err != nil {
		t.Fatal(err)
	}
	for stream.Receive() {
	}
	if connect.CodeOf(stream.Err()) != connect.CodeUnauthenticated {
		t.Errorf("after revoking the session, stream err = %v, want unauthenticated", stream.Err())
	}
}
