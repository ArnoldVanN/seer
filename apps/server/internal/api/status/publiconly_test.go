package status

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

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
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/private/v1/privatev1connect"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/public/v1/publicv1connect"
)

// A public-only site's private dashboards are served by the admin API alone,
// not to signed-in viewers, and its site config reports no private area.
func TestPublicOnly(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	cfg, err := config.Parse([]byte(`
sites:
  - { key: home, hosts: [status.home.test], dashboards: [home, home-ops] }
  - { key: acme, hosts: [status.acme.test], dashboards: [acme, acme-ops], publicOnly: true }
endpoints:
  - { key: blog, url: "http://x", conditions: ["[STATUS] == 200"] }
  - { key: api, url: "http://y", conditions: ["[STATUS] == 200"] }
dashboards:
  - { key: home,     sections: [{ endpoints: [blog] }] }
  - { key: home-ops, sections: [{ endpoints: [blog] }], visibility: private }
  - { key: acme,     sections: [{ endpoints: [api] }] }
  - { key: acme-ops, sections: [{ endpoints: [api] }], visibility: private }
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	st := sites.New(d, cfg.UI)
	bus := events.NewBus(d.DSN)
	sessions := session.New(d)
	tok := viewerToken(t, sessions, []string{"sre"})
	const adminKey = "test-admin-key"

	mux := http.NewServeMux()
	mux.Handle(publicv1connect.NewStatusServiceHandler(NewPublic(d, bus, st)))
	mux.Handle(privatev1connect.NewPrivateStatusServiceHandler(NewPrivate(d, bus, st, sessions),
		connect.WithInterceptors(auth.NewInterceptor(secret, sessions))))
	mux.Handle(adminv1connect.NewAdminStatusServiceHandler(NewAdmin(d, bus, st, sessions),
		connect.WithInterceptors(auth.NewAdminInterceptor([]string{adminKey}, nil, users.Editor), RequireSite(st))))
	srv := httptest.NewServer(WithSite(st, mux))
	defer srv.Close()

	headers := func(site, bearer string) connect.ClientOption {
		return connect.WithInterceptors(connect.UnaryInterceptorFunc(
			func(next connect.UnaryFunc) connect.UnaryFunc {
				return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
					req.Header().Set(SiteHeader, site)
					if bearer != "" {
						req.Header().Set("Authorization", "Bearer "+bearer)
					}
					return next(ctx, req)
				}
			}))
	}

	for _, c := range []struct {
		site                   string
		publicOnly, hasPrivate bool
		viewer                 []string
	}{
		{"home", false, true, []string{"home", "home-ops"}},
		{"acme", true, false, []string{"acme"}},
	} {
		pub := publicv1connect.NewStatusServiceClient(http.DefaultClient, srv.URL, headers(c.site, ""))
		res, err := pub.GetSiteConfig(ctx, connect.NewRequest(&commonv1.GetSiteConfigRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		if s := res.Msg.Site; s.PublicOnly != c.publicOnly || s.HasPrivate != c.hasPrivate {
			t.Errorf("%s: publicOnly %v hasPrivate %v, want %v %v", c.site, s.PublicOnly, s.HasPrivate, c.publicOnly, c.hasPrivate)
		}

		priv := privatev1connect.NewPrivateStatusServiceClient(http.DefaultClient, srv.URL, headers(c.site, tok))
		list, err := priv.ListDashboards(ctx, connect.NewRequest(&commonv1.ListDashboardsRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		if got := keys(list.Msg); !equal(got, c.viewer) {
			t.Errorf("%s: viewer sees %v, want %v", c.site, got, c.viewer)
		}
	}

	priv := privatev1connect.NewPrivateStatusServiceClient(http.DefaultClient, srv.URL, headers("acme", tok))
	if _, err := priv.GetDashboard(ctx, connect.NewRequest(&commonv1.GetDashboardRequest{Key: "acme-ops"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("viewer GetDashboard(acme-ops) err = %v, want not found", err)
	}

	admin := adminv1connect.NewAdminStatusServiceClient(http.DefaultClient, srv.URL, headers("acme", adminKey))
	list, err := admin.ListDashboards(ctx, connect.NewRequest(&commonv1.ListDashboardsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := keys(list.Msg), []string{"acme", "acme-ops"}; !equal(got, want) {
		t.Errorf("admin API lists %v, want %v", got, want)
	}
}
