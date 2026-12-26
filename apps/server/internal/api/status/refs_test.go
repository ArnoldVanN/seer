package status

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"connectrpc.com/connect"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/jobs"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/events"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/sites"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/testdb"
	commonv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/common/v1"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/public/v1/publicv1connect"
)

// Two sites with the same keys each see their own items under the bare
// key, and a site that lists another site's dashboard names it site/key.
func TestSiteScopedKeys(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	cfg, err := config.Parse([]byte(`
endpoints: [{ key: web, url: "http://web", conditions: ["[STATUS] == 200"] }]
sites:
  - key: a
    endpoints: [{ key: api, name: A api, url: "http://a", conditions: ["[STATUS] == 200"] }]
    dashboards: [{ key: main, title: A, sections: [{ endpoints: [api, web] }] }]
    maintenance: [{ key: deploy, endpoints: [api], start: "2026-01-01T00:00:00Z" }]
  - key: b
    hosts: [b.test]
    endpoints: [{ key: api, name: B api, url: "http://b", conditions: ["[STATUS] == 200"] }]
    dashboards: [{ key: main, title: B, sections: [{ endpoints: [api] }] }, a/main]
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle(publicv1connect.NewStatusServiceHandler(NewPublic(d, events.NewBus(d.DSN), sites.New(d, cfg.UI))))
	srv := httptest.NewServer(WithSite(sites.New(d, cfg.UI), mux))
	defer srv.Close()
	client := func(site string) publicv1connect.StatusServiceClient {
		return publicv1connect.NewStatusServiceClient(http.DefaultClient, srv.URL,
			connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
				return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
					req.Header().Set(SiteHeader, site)
					return next(ctx, req)
				}
			})))
	}
	endpoints := func(dash *commonv1.Dashboard) []string {
		var out []string
		for _, sec := range dash.Sections {
			for _, e := range sec.Endpoints {
				out = append(out, e.Key+" "+e.Name)
			}
		}
		return out
	}

	a, b := client("a"), client("b")
	for _, c := range []struct {
		client     publicv1connect.StatusServiceClient
		ref, title string
		want       []string
	}{
		{a, "main", "A", []string{"api A api", "web web"}},
		{b, "main", "B", []string{"api B api"}},
		{b, "a/main", "A", []string{"a/api A api", "web web"}},
	} {
		got, err := c.client.GetDashboard(ctx, connect.NewRequest(&commonv1.GetDashboardRequest{Key: c.ref}))
		if err != nil {
			t.Fatalf("%s: %v", c.ref, err)
		}
		if got.Msg.Dashboard.Title != c.title || !slices.Equal(endpoints(got.Msg.Dashboard), c.want) {
			t.Errorf("%s = %s %v, want %s %v", c.ref, got.Msg.Dashboard.Title, endpoints(got.Msg.Dashboard), c.title, c.want)
		}
	}
	list, err := b.ListDashboards(ctx, connect.NewRequest(&commonv1.ListDashboardsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if got := keys(list.Msg); !slices.Equal(got, []string{"main", "a/main"}) {
		t.Errorf("b's dashboards = %v", got)
	}

	if h, err := b.GetEndpointHistory(ctx, connect.NewRequest(&commonv1.GetEndpointHistoryRequest{Key: "api"})); err != nil || h.Msg.Endpoint.Name != "B api" || len(h.Msg.Maintenance) != 0 {
		t.Errorf("b's api = %v, %v", h, err)
	}
	if h, err := a.GetEndpointHistory(ctx, connect.NewRequest(&commonv1.GetEndpointHistoryRequest{Key: "api"})); err != nil || h.Msg.Endpoint.Name != "A api" ||
		len(h.Msg.Maintenance) != 1 || h.Msg.Maintenance[0].Key != "deploy" || !slices.Equal(h.Msg.Maintenance[0].EndpointKeys, []string{"api"}) {
		t.Errorf("a's api = %v, %v", h, err)
	}
	if _, err := a.GetEndpointHistory(ctx, connect.NewRequest(&commonv1.GetEndpointHistoryRequest{Key: "b/api"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("b's api on a: %v, want not found", err)
	}
	if _, err := a.GetDashboard(ctx, connect.NewRequest(&commonv1.GetDashboardRequest{Key: "b/main"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("b's dashboard on a: %v, want not found", err)
	}
}
