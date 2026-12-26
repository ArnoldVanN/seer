package admin_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/ArnoldVanN/argus/apps/server/ent/dashboard"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/admin"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/jobs"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/testdb"
	adminv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Two API sites with the same keys, and the refs between their items.
func TestSiteScopedRefs(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	cfg, err := config.Parse([]byte(`
endpoints: [{ key: web, url: "https://web.test", conditions: ["[STATUS] == 200"] }]
sites:
  - key: cfg
    hosts: [cfg.test]
    endpoints: [{ key: db, url: "tcp://db:5432", conditions: ["[CONNECTED] == true"] }]
    dashboards: [{ key: infra, sections: [{ endpoints: [db, web] }] }]
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	s := &admin.Service{DB: d}
	putEndpoint := func(site, key string) error {
		_, err := s.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Endpoint: &adminv1.Endpoint{
			Key: key, Site: site, Url: "https://" + site + ".test", Conditions: []string{"[STATUS] == 200"},
		}}))
		return err
	}
	putDashboard := func(site, key string, refs ...string) error {
		_, err := s.PutDashboard(ctx, connect.NewRequest(&adminv1.PutDashboardRequest{Dashboard: &adminv1.Dashboard{
			Key: key, Site: site, Sections: []*adminv1.DashboardSection{{EndpointKeys: refs}},
		}}))
		return err
	}
	for _, site := range []string{"a", "b"} {
		if _, err := s.PutSite(ctx, connect.NewRequest(&adminv1.PutSiteRequest{Site: &adminv1.Site{Key: site, Hosts: []string{site + ".test"}}})); err != nil {
			t.Fatal(err)
		}
		if err := putEndpoint(site, "api"); err != nil {
			t.Fatalf("site %s's api: %v", site, err)
		}
	}

	// A bare ref is stored as the canonical ref and read back bare.
	if err := putDashboard("a", "main", "api", "web"); err != nil {
		t.Fatal(err)
	}
	row := d.Ent.Dashboard.Query().Where(dashboard.Site("a"), dashboard.Key("main")).OnlyX(ctx)
	if got := row.Sections[0].Endpoints; !slices.Equal(got, []string{"a/api", "web"}) {
		t.Errorf("stored sections = %v, want a/api and web", got)
	}
	got, err := s.GetDashboard(ctx, connect.NewRequest(&adminv1.GetDashboardRequest{Site: "a", Key: "main"}))
	if err != nil || !slices.Equal(got.Msg.Dashboard.Sections[0].EndpointKeys, []string{"api", "web"}) {
		t.Errorf("get = %v, %v, want the bare refs", got, err)
	}
	if err := putDashboard("b", "main", "api"); err != nil {
		t.Fatalf("b's dashboard with a's key: %v", err)
	}

	for name, c := range map[string]struct {
		err  error
		want string
	}{
		"another API site's endpoint": {putDashboard("a", "other", "b/api"), "on another site"},
		"a config site's endpoint":    {putDashboard("a", "other", "cfg/db"), "on another site"},
		"a top-level key on a site":   {putEndpoint("a", "web"), "can't reuse top-level keys"},
		"a site's key at the top":     {putEndpoint("", "api"), "the top level can't reuse"},
		"an invalid ref":              {putDashboard("a", "other", "a/b/c"), "invalid endpoint"},
	} {
		if c.err == nil || !strings.Contains(c.err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, c.err, c.want)
		}
	}
	// Items of a site created before the site are held to the same rule.
	if err := putDashboard("later", "main", "b/api"); err == nil || !strings.Contains(err.Error(), "on another site") {
		t.Errorf("dashboard of a site without a row naming b's api: %v", err)
	}
	if _, err := s.PutMaintenanceWindow(ctx, connect.NewRequest(&adminv1.PutMaintenanceWindowRequest{Window: &adminv1.MaintenanceWindow{
		Key: "mute", Site: "later", EndpointKeys: []string{"b/api"},
		Schedule: &adminv1.MaintenanceWindow_Once{Once: &adminv1.OnceSchedule{Start: timestamppb.Now()}},
	}})); err == nil || !strings.Contains(err.Error(), "on another site") {
		t.Errorf("window of a site without a row covering b's api: %v", err)
	}

	// The top level can name any site's endpoints.
	if err := putDashboard("", "all", "a/api", "b/api", "cfg/db"); err != nil {
		t.Errorf("top-level dashboard naming site endpoints: %v", err)
	}

	// An API row stays writable after the config file adds its key on the
	// other level.
	if err := putEndpoint("", "solo"); err != nil {
		t.Fatal(err)
	}
	later, err := config.Parse([]byte(`
endpoints: [{ key: web, url: "https://web.test", conditions: ["[STATUS] == 200"] }]
sites:
  - key: cfg
    hosts: [cfg.test]
    endpoints:
      - { key: db, url: "tcp://db:5432", conditions: ["[CONNECTED] == true"] }
      - { key: solo, url: "https://solo.test", conditions: ["[STATUS] == 200"] }
    dashboards: [{ key: infra, sections: [{ endpoints: [db, web, solo] }] }]
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, later, 0, "test"); err != nil {
		t.Fatal(err)
	}
	if err := putEndpoint("", "solo"); err != nil {
		t.Errorf("put of the existing top-level solo: %v", err)
	}
	if err := putEndpoint("", "db"); err == nil {
		t.Error("new top-level db with a key site cfg uses was accepted")
	}

	// Deleting one site's endpoint leaves the other's.
	if _, err := s.DeleteEndpoint(ctx, connect.NewRequest(&adminv1.DeleteEndpointRequest{Site: "a", Key: "api", Purge: true})); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetEndpoint(ctx, connect.NewRequest(&adminv1.GetEndpointRequest{Site: "a", Key: "api"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("a's deleted api: %v", err)
	}
	if e, err := s.GetEndpoint(ctx, connect.NewRequest(&adminv1.GetEndpointRequest{Site: "b", Key: "api"})); err != nil || e.Msg.Endpoint.Site != "b" {
		t.Errorf("b's api = %v, %v", e, err)
	}
}
