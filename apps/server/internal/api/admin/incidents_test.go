package admin_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ArnoldVanN/argus/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/admin"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/auth"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/status"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/jobs"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/events"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/sites"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/testdb"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/users"
	adminv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1/adminv1connect"
	commonv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/common/v1"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/public/v1/publicv1connect"
)

const (
	kindIncident     = commonv1.IncidentKind_INCIDENT_KIND_INCIDENT
	kindAnnouncement = commonv1.IncidentKind_INCIDENT_KIND_ANNOUNCEMENT
	investigating    = commonv1.IncidentStatus_INCIDENT_STATUS_INVESTIGATING
	monitoring       = commonv1.IncidentStatus_INCIDENT_STATUS_MONITORING
	resolved         = commonv1.IncidentStatus_INCIDENT_STATUS_RESOLVED
)

func siteHeader(key string) connect.ClientOption {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			req.Header().Set(status.SiteHeader, key)
			return next(ctx, req)
		}
	}))
}

func TestIncidents(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	cfg, err := config.Parse([]byte(`
endpoints:
  - { key: web, name: Website, url: "https://example.com", conditions: ["[STATUS] == 200"] }
  - { key: db, url: "https://db.example.com", conditions: ["[STATUS] == 200"] }
dashboards:
  - { key: main, sections: [{ endpoints: [web] }] }
  - { key: ops, visibility: private, sections: [{ endpoints: [db] }] }
sites:
  - { key: main, hosts: [status.main.test], dashboards: [main, ops] }
  - { key: other, hosts: [status.other.test], dashboards: [main] }
  - { key: locked, hosts: [status.locked.test], dashboards: [ops] }
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	st := sites.New(d, cfg.UI)
	mux := http.NewServeMux()
	mux.Handle(adminv1connect.NewIncidentServiceHandler(
		admin.IncidentService{Service: &admin.Service{DB: d, Sites: st}},
		connect.WithInterceptors(auth.NewAdminInterceptor([]string{key}, nil, users.Editor)),
	))
	pub := http.NewServeMux()
	pub.Handle(publicv1connect.NewStatusServiceHandler(status.NewPublic(d, events.NewBus(d.DSN), st)))
	mux.Handle("/", status.WithSite(st, pub))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := adminv1connect.NewIncidentServiceClient(http.DefaultClient, srv.URL, bearer(key))
	mainPage := publicv1connect.NewStatusServiceClient(http.DefaultClient, srv.URL, siteHeader("main"))
	otherPage := publicv1connect.NewStatusServiceClient(http.DefaultClient, srv.URL, siteHeader("other"))
	lockedPage := publicv1connect.NewStatusServiceClient(http.DefaultClient, srv.URL, siteHeader("locked"))

	create := func(r *adminv1.CreateIncidentRequest) (*adminv1.Incident, error) {
		resp, err := c.CreateIncident(ctx, connect.NewRequest(r))
		if err != nil {
			return nil, err
		}
		return resp.Msg.Incident, nil
	}
	post := func(id int64, s commonv1.IncidentStatus, msg string) *adminv1.Incident {
		t.Helper()
		resp, err := c.PostStatusUpdate(ctx, connect.NewRequest(&adminv1.PostStatusUpdateRequest{IncidentId: id, Status: s, Message: msg}))
		if err != nil {
			t.Fatal(err)
		}
		return resp.Msg.Incident
	}
	banners := func(page publicv1connect.StatusServiceClient) []*commonv1.Incident {
		t.Helper()
		resp, err := page.GetDashboard(ctx, connect.NewRequest(&commonv1.GetDashboardRequest{Key: "main"}))
		if err != nil {
			t.Fatal(err)
		}
		return resp.Msg.Dashboard.Incidents
	}
	history := func(page publicv1connect.StatusServiceClient) []int64 {
		t.Helper()
		resp, err := page.ListIncidents(ctx, connect.NewRequest(&commonv1.ListIncidentsRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for _, in := range resp.Msg.Incidents {
			ids = append(ids, in.Id)
		}
		return ids
	}

	t.Run("invalid", func(t *testing.T) {
		future := timestamppb.New(time.Now().Add(time.Hour))
		for name, r := range map[string]*adminv1.CreateIncidentRequest{
			"no kind":                  {Site: "main", Title: "x", Message: "x", Status: investigating},
			"incident without status":  {Site: "main", Kind: kindIncident, Title: "x", Message: "x"},
			"announcement with status": {Site: "main", Kind: kindAnnouncement, Title: "x", Message: "x", Status: investigating},
			"no title":                 {Site: "main", Kind: kindIncident, Message: "x", Status: investigating},
			"no message":               {Site: "main", Kind: kindIncident, Title: "x", Status: investigating},
			"no site":                  {Kind: kindIncident, Title: "x", Message: "x", Status: investigating},
			"unknown site":             {Site: "nope", Kind: kindIncident, Title: "x", Message: "x", Status: investigating},
			"unknown endpoint":         {Site: "main", Kind: kindIncident, Title: "x", Message: "x", Status: investigating, EndpointKeys: []string{"nope"}},
			"future incident":          {Site: "main", Kind: kindIncident, Title: "x", Message: "x", Status: investigating, StartedAt: future},
			"incident with an end":     {Site: "main", Kind: kindIncident, Title: "x", Message: "x", Status: investigating, EndsAt: future},
		} {
			if _, err := create(r); code(err) != connect.CodeInvalidArgument {
				t.Errorf("%s: %v, want invalid argument", name, err)
			}
		}
	})

	var outage *adminv1.Incident
	t.Run("lifecycle", func(t *testing.T) {
		outage, err = create(&adminv1.CreateIncidentRequest{
			Site: "main", Kind: kindIncident, Title: "Website down", Message: "Looking into it", Status: investigating, EndpointKeys: []string{"web"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if outage.Status != investigating || len(outage.Updates) != 1 || outage.ResolvedAt != nil {
			t.Fatalf("created %v, want one investigating update", outage)
		}
		got := banners(mainPage)
		if len(got) != 1 || got[0].Id != outage.Id || len(got[0].Endpoints) != 1 || got[0].Endpoints[0].Name != "Website" {
			t.Errorf("main site banners = %v, want the outage naming Website", got)
		}
		if got := banners(otherPage); len(got) != 0 {
			t.Errorf("other site banners = %v, want none: incidents belong to one site", got)
		}
		if _, err := otherPage.GetIncident(ctx, connect.NewRequest(&commonv1.GetIncidentRequest{Id: outage.Id})); code(err) != connect.CodeNotFound {
			t.Errorf("get on other site: %v, want not found", err)
		}

		post(outage.Id, monitoring, "Fix deployed")
		done := post(outage.Id, resolved, "All good")
		if done.Status != resolved || done.ResolvedAt == nil || len(done.Updates) != 3 || done.Updates[0].Message != "All good" {
			t.Errorf("after resolving = %v, want resolved with the newest update first", done)
		}
		if got := banners(mainPage); len(got) != 0 {
			t.Errorf("banners after resolving = %v, want none", got)
		}
		if ids := history(mainPage); len(ids) != 1 || ids[0] != outage.Id {
			t.Errorf("history = %v, want the resolved outage", ids)
		}

		again := post(outage.Id, investigating, "It's back")
		if again.ResolvedAt != nil || again.Status != investigating {
			t.Errorf("after reopening = %v, want open again", again)
		}
		resp, err := c.EditStatusUpdate(ctx, connect.NewRequest(&adminv1.EditStatusUpdateRequest{Id: again.Updates[0].Id, Status: resolved, Message: "False alarm"}))
		if err != nil {
			t.Fatal(err)
		}
		if in := resp.Msg.Incident; in.Status != resolved || in.ResolvedAt == nil || in.Updates[0].Message != "False alarm" {
			t.Errorf("after editing the latest update = %v, want resolved by it", in)
		}
	})

	t.Run("only update", func(t *testing.T) {
		in, err := create(&adminv1.CreateIncidentRequest{Site: "main", Kind: kindIncident, Title: "Blip", Message: "x", Status: investigating})
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.DeleteStatusUpdate(ctx, connect.NewRequest(&adminv1.DeleteStatusUpdateRequest{Id: in.Updates[0].Id}))
		if code(err) != connect.CodeFailedPrecondition {
			t.Errorf("delete only update: %v, want failed precondition", err)
		}
		if _, err := c.DeleteIncident(ctx, connect.NewRequest(&adminv1.DeleteIncidentRequest{Id: in.Id})); err != nil {
			t.Fatal(err)
		}
		if _, err := c.GetIncident(ctx, connect.NewRequest(&adminv1.GetIncidentRequest{Id: in.Id})); code(err) != connect.CodeNotFound {
			t.Errorf("get deleted: %v, want not found", err)
		}
	})

	t.Run("private endpoints", func(t *testing.T) {
		in, err := create(&adminv1.CreateIncidentRequest{
			Site: "main", Kind: kindIncident, Title: "DB slow", Message: "x", Status: investigating, EndpointKeys: []string{"db"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := mainPage.GetIncident(ctx, connect.NewRequest(&commonv1.GetIncidentRequest{Id: in.Id})); code(err) != connect.CodeNotFound {
			t.Errorf("public get of an incident on private endpoints: %v, want not found", err)
		}
		for _, id := range history(mainPage) {
			if id == in.Id {
				t.Error("public history lists an incident on private endpoints")
			}
		}
	})

	t.Run("announcements", func(t *testing.T) {
		now := time.Now()
		ended, err := create(&adminv1.CreateIncidentRequest{
			Site: "main", Kind: kindAnnouncement, Title: "Old news", Message: "x",
			StartedAt: timestamppb.New(now.Add(-2 * time.Hour)), EndsAt: timestamppb.New(now.Add(-time.Hour)),
		})
		if err != nil {
			t.Fatal(err)
		}
		scheduled, err := create(&adminv1.CreateIncidentRequest{
			Site: "main", Kind: kindAnnouncement, Title: "Coming soon", Message: "x", StartedAt: timestamppb.New(now.Add(time.Hour)),
		})
		if err != nil {
			t.Fatal(err)
		}
		live, err := create(&adminv1.CreateIncidentRequest{Site: "main", Kind: kindAnnouncement, Title: "New look", Message: "x"})
		if err != nil {
			t.Fatal(err)
		}
		got := banners(mainPage)
		if len(got) != 1 || got[0].Id != live.Id {
			t.Errorf("banners = %v, want only the live announcement", got)
		}
		for _, id := range history(mainPage) {
			if id == scheduled.Id {
				t.Error("history lists an announcement that hasn't started")
			}
		}
		if _, err := c.PostStatusUpdate(ctx, connect.NewRequest(&adminv1.PostStatusUpdateRequest{IncidentId: live.Id, Status: monitoring, Message: "x"})); code(err) != connect.CodeInvalidArgument {
			t.Errorf("announcement update with a status: %v, want invalid argument", err)
		}
		if in := post(live.Id, resolved, "Done"); in.ResolvedAt == nil {
			t.Errorf("ending the announcement = %v, want it resolved", in)
		}
		open, err := c.ListIncidents(ctx, connect.NewRequest(&adminv1.ListIncidentsRequest{Site: "main", OpenOnly: true}))
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range open.Msg.Incidents {
			if in.Id == ended.Id || in.Id == live.Id {
				t.Errorf("open list has %d (%s)", in.Id, in.Title)
			}
		}
	})

	t.Run("created resolved", func(t *testing.T) {
		in, err := create(&adminv1.CreateIncidentRequest{
			Site: "main", Kind: kindIncident, Title: "Past outage", Message: "x", Status: resolved, EndpointKeys: []string{"web"},
			StartedAt: timestamppb.New(time.Now().Add(-48 * time.Hour)),
		})
		if err != nil {
			t.Fatal(err)
		}
		if in.ResolvedAt == nil {
			t.Errorf("created resolved = %v, want resolved_at set", in)
		}
		for _, b := range banners(mainPage) {
			if b.Id == in.Id {
				t.Error("a resolved incident is shown as a banner")
			}
		}
	})

	t.Run("scheduled announcement", func(t *testing.T) {
		in, err := create(&adminv1.CreateIncidentRequest{
			Site: "main", Kind: kindAnnouncement, Title: "Next week", Message: "x", StartedAt: timestamppb.New(time.Now().Add(7 * 24 * time.Hour)),
		})
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.EditStatusUpdate(ctx, connect.NewRequest(&adminv1.EditStatusUpdateRequest{Id: in.Updates[0].Id, Message: "Fixed typo"}))
		if err != nil {
			t.Fatalf("edit the first update without a time: %v", err)
		}
		if got := resp.Msg.Incident.Updates[0]; got.Message != "Fixed typo" || !got.PostedAt.AsTime().Equal(in.Updates[0].PostedAt.AsTime()) {
			t.Errorf("edited update = %v, want the new message at the old time", got)
		}
		if ended := post(in.Id, resolved, "Cancelled"); ended.ResolvedAt == nil {
			t.Errorf("ending before it starts = %v, want it resolved", ended)
		}
	})

	t.Run("disabled endpoint", func(t *testing.T) {
		in, err := create(&adminv1.CreateIncidentRequest{
			Site: "main", Kind: kindIncident, Title: "Website paused", Message: "x", Status: investigating, EndpointKeys: []string{"web"},
		})
		if err != nil {
			t.Fatal(err)
		}
		setEnabled := func(on bool) {
			t.Helper()
			if err := d.Ent.Endpoint.Update().Where(endpoint.Site(""), endpoint.Key("web")).SetEnabled(on).Exec(ctx); err != nil {
				t.Fatal(err)
			}
		}
		setEnabled(false)
		defer setEnabled(true)
		found := false
		for _, b := range banners(mainPage) {
			found = found || b.Id == in.Id
		}
		if !found {
			t.Error("banners leave out the incident of a disabled endpoint on the dashboard")
		}
		got, err := mainPage.GetIncident(ctx, connect.NewRequest(&commonv1.GetIncidentRequest{Id: in.Id}))
		if err != nil {
			t.Fatal(err)
		}
		if eps := got.Msg.Incident.Endpoints; len(eps) != 1 || eps[0].Enabled {
			t.Errorf("affected endpoints = %v, want web marked disabled, since its page isn't served", eps)
		}
		post(in.Id, resolved, "Back")
	})

	t.Run("endpoints that change", func(t *testing.T) {
		in, err := create(&adminv1.CreateIncidentRequest{
			Site: "main", Kind: kindIncident, Title: "Old API", Message: "x", Status: investigating, EndpointKeys: []string{"web"},
		})
		if err != nil {
			t.Fatal(err)
		}
		getPublic := func() error {
			_, err := mainPage.GetIncident(ctx, connect.NewRequest(&commonv1.GetIncidentRequest{Id: in.Id}))
			return err
		}
		if _, err := d.Ent.Endpoint.Update().Where(endpoint.Key("web")).SetEnabled(false).Save(ctx); err != nil {
			t.Fatal(err)
		}
		if err := getPublic(); err != nil {
			t.Errorf("public get with the endpoint disabled: %v, want it shown", err)
		}
		if _, err := d.Ent.Endpoint.Delete().Where(endpoint.Key("web")).Exec(ctx); err != nil {
			t.Fatal(err)
		}
		if err := getPublic(); code(err) != connect.CodeNotFound {
			t.Errorf("public get with the endpoint deleted: %v, want not found, since it may have been private", err)
		}
		_, err = c.EditIncident(ctx, connect.NewRequest(&adminv1.EditIncidentRequest{Id: in.Id, Title: "Legacy API", EndpointKeys: []string{"web"}}))
		if err != nil {
			t.Errorf("edit keeping a deleted endpoint: %v", err)
		}
		_, err = c.EditIncident(ctx, connect.NewRequest(&adminv1.EditIncidentRequest{Id: in.Id, Title: "Legacy API", EndpointKeys: []string{"web", "nope"}}))
		if code(err) != connect.CodeInvalidArgument {
			t.Errorf("edit adding an unknown endpoint: %v, want invalid argument", err)
		}
	})

	t.Run("timeline order", func(t *testing.T) {
		now := time.Now()
		in, err := create(&adminv1.CreateIncidentRequest{
			Site: "main", Kind: kindIncident, Title: "Slow", Message: "x", Status: investigating, StartedAt: timestamppb.New(now.Add(-2 * time.Hour)),
		})
		if err != nil {
			t.Fatal(err)
		}
		post(in.Id, monitoring, "Watching")
		_, err = c.PostStatusUpdate(ctx, connect.NewRequest(&adminv1.PostStatusUpdateRequest{
			IncidentId: in.Id, Status: resolved, Message: "Fixed", PostedAt: timestamppb.New(now.Add(-time.Hour)),
		}))
		if code(err) != connect.CodeInvalidArgument {
			t.Errorf("post before the latest update: %v, want invalid argument", err)
		}
		_, err = c.EditIncident(ctx, connect.NewRequest(&adminv1.EditIncidentRequest{Id: in.Id, Title: "Slow", StartedAt: timestamppb.New(now.Add(-time.Hour))}))
		if code(err) != connect.CodeInvalidArgument {
			t.Errorf("start after the first update: %v, want invalid argument", err)
		}
		_, err = c.EditStatusUpdate(ctx, connect.NewRequest(&adminv1.EditStatusUpdateRequest{
			Id: in.Updates[0].Id, Status: investigating, Message: "x", PostedAt: timestamppb.New(now.Add(-3 * time.Hour)),
		}))
		if code(err) != connect.CodeInvalidArgument {
			t.Errorf("update moved before the start: %v, want invalid argument", err)
		}
		done := post(in.Id, resolved, "Fixed")
		_, err = c.EditIncident(ctx, connect.NewRequest(&adminv1.EditIncidentRequest{Id: in.Id, Title: "Slow", StartedAt: timestamppb.New(done.ResolvedAt.AsTime().Add(time.Minute))}))
		if code(err) != connect.CodeInvalidArgument {
			t.Errorf("start after resolving: %v, want invalid argument", err)
		}
	})

	t.Run("concurrent deletes", func(t *testing.T) {
		in, err := create(&adminv1.CreateIncidentRequest{Site: "main", Kind: kindIncident, Title: "Flaky", Message: "x", Status: investigating})
		if err != nil {
			t.Fatal(err)
		}
		in = post(in.Id, monitoring, "y")
		errs := make(chan error, 2)
		for _, u := range in.Updates {
			go func() {
				_, err := c.DeleteStatusUpdate(ctx, connect.NewRequest(&adminv1.DeleteStatusUpdateRequest{Id: u.Id}))
				errs <- err
			}()
		}
		var refused int
		for range 2 {
			if err := <-errs; code(err) == connect.CodeFailedPrecondition {
				refused++
			} else if err != nil {
				t.Fatal(err)
			}
		}
		got, err := c.GetIncident(ctx, connect.NewRequest(&adminv1.GetIncidentRequest{Id: in.Id}))
		if err != nil {
			t.Fatal(err)
		}
		if refused != 1 || len(got.Msg.Incident.Updates) != 1 {
			t.Errorf("deleting both updates at once: %d refused, %d left, want 1 and 1", refused, len(got.Msg.Incident.Updates))
		}
	})

	t.Run("site-wide on private dashboards", func(t *testing.T) {
		in, err := create(&adminv1.CreateIncidentRequest{Site: "locked", Kind: kindIncident, Title: "Credentials rotated", Message: "x", Status: investigating})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := lockedPage.GetIncident(ctx, connect.NewRequest(&commonv1.GetIncidentRequest{Id: in.Id})); code(err) != connect.CodeNotFound {
			t.Errorf("public get of a site-wide incident on a site with only private dashboards: %v, want not found", err)
		}
		if ids := history(lockedPage); len(ids) != 0 {
			t.Errorf("public history = %v, want none", ids)
		}
	})

	t.Run("deleted own endpoint", func(t *testing.T) {
		d.Ent.Endpoint.Create().SetSite("main").SetKey("cache").SetName("Cache").SetType("push").SetIntervalSeconds(60).SetSpec([]byte("{}")).ExecX(ctx)
		in, err := create(&adminv1.CreateIncidentRequest{
			Site: "main", Kind: kindIncident, Title: "Cache", Message: "x", Status: investigating, EndpointKeys: []string{"cache"},
		})
		if err != nil {
			t.Fatal(err)
		}
		d.Ent.Endpoint.Delete().Where(endpoint.Site("main"), endpoint.Key("cache")).ExecX(ctx)
		got, err := c.GetIncident(ctx, connect.NewRequest(&adminv1.GetIncidentRequest{Id: in.Id}))
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.EditIncident(ctx, connect.NewRequest(&adminv1.EditIncidentRequest{Id: in.Id, Title: "Cache down", EndpointKeys: got.Msg.Incident.EndpointKeys}))
		if err != nil {
			t.Fatalf("edit keeping the deleted own endpoint %v: %v", got.Msg.Incident.EndpointKeys, err)
		}
		if refs := d.Ent.Incident.GetX(ctx, int(in.Id)).Endpoints; !slices.Equal(refs, []string{"main/cache"}) {
			t.Errorf("endpoints = %v, want main/cache kept", refs)
		}
		post(in.Id, resolved, "Back")
	})

	t.Run("removed config site", func(t *testing.T) {
		in, err := create(&adminv1.CreateIncidentRequest{Site: "other", Kind: kindAnnouncement, Title: "Hello", Message: "x"})
		if err != nil {
			t.Fatal(err)
		}
		without, err := config.Parse([]byte(`
endpoints:
  - { key: db, url: "https://db.example.com", conditions: ["[STATUS] == 200"] }
dashboards:
  - { key: ops, visibility: private, sections: [{ endpoints: [db] }] }
sites:
  - { key: main, hosts: [status.main.test], dashboards: [ops] }
`))
		if err != nil {
			t.Fatal(err)
		}
		if err := jobs.SyncConfig(ctx, d, without, 0, "test"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.GetIncident(ctx, connect.NewRequest(&adminv1.GetIncidentRequest{Id: in.Id})); err != nil {
			t.Errorf("incident of a removed site: %v, want it kept for when the site is added back", err)
		}
		svc := &admin.Service{DB: d, Sites: st}
		if _, err := svc.PutSite(ctx, connect.NewRequest(&adminv1.PutSiteRequest{Site: &adminv1.Site{Key: "other", Hosts: []string{"other.test"}}})); err != nil {
			t.Fatal(err)
		}
		if _, err := c.GetIncident(ctx, connect.NewRequest(&adminv1.GetIncidentRequest{Id: in.Id})); code(err) != connect.CodeNotFound {
			t.Errorf("incident of a removed site after the API creates a site with its key: %v, want not found", err)
		}
	})

	t.Run("paging", func(t *testing.T) {
		far := func(year int) *timestamppb.Timestamp {
			return timestamppb.New(time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC))
		}
		for _, r := range []*adminv1.CreateIncidentRequest{
			{Site: "main", Kind: kindAnnouncement, Title: "Far ahead", Message: "x", StartedAt: far(2300)},
			{Site: "main", Kind: kindIncident, Title: "Long ago", Message: "x", Status: resolved, StartedAt: far(1600)},
		} {
			if _, err := create(r); err != nil {
				t.Fatal(err)
			}
		}
		all, err := c.ListIncidents(ctx, connect.NewRequest(&adminv1.ListIncidentsRequest{Site: "main", PageSize: 100}))
		if err != nil {
			t.Fatal(err)
		}
		var want, paged []int64
		for _, in := range all.Msg.Incidents {
			want = append(want, in.Id)
		}
		for token := ""; ; {
			resp, err := c.ListIncidents(ctx, connect.NewRequest(&adminv1.ListIncidentsRequest{Site: "main", PageSize: 1, PageToken: token}))
			if err != nil {
				t.Fatal(err)
			}
			for _, in := range resp.Msg.Incidents {
				paged = append(paged, in.Id)
			}
			if token = resp.Msg.NextPageToken; token == "" || len(paged) > len(want) {
				break
			}
		}
		if !slices.Equal(paged, want) {
			t.Errorf("admin pages = %v, want %v", paged, want)
		}

		var seen []int64
		token := ""
		for range 20 {
			resp, err := mainPage.ListIncidents(ctx, connect.NewRequest(&commonv1.ListIncidentsRequest{PageSize: 1, PageToken: token}))
			if err != nil {
				t.Fatal(err)
			}
			for _, in := range resp.Msg.Incidents {
				seen = append(seen, in.Id)
			}
			if token = resp.Msg.NextPageToken; token == "" {
				break
			}
		}
		if want := history(mainPage); len(seen) != len(want) {
			t.Errorf("paged %v, want %v", seen, want)
		}
	})
}
