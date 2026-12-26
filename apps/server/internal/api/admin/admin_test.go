package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ArnoldVanN/argus/apps/server/ent/alerttarget"
	"github.com/ArnoldVanN/argus/apps/server/ent/dashboard"
	"github.com/ArnoldVanN/argus/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/admin"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/auth"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/push"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/status"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/jobs"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/scheduler"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/events"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/session"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/sites"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/testdb"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/users"
	adminv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1/adminv1connect"
	commonv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/common/v1"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/public/v1/publicv1connect"
)

const key = "0123456789abcdef0123456789abcdef"

func bearer(tok string) connect.ClientOption {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if tok != "" {
				req.Header().Set("Authorization", "Bearer "+tok)
			}
			return next(ctx, req)
		}
	}))
}

func code(err error) connect.Code {
	var ce *connect.Error
	if errors.As(err, &ce) {
		return ce.Code()
	}
	return 0
}

func TestAdmin(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()

	cfg, err := config.Parse([]byte(`
alertTargets:
  - { key: hook, type: webhook, url: "https://hooks.test" }
endpoints:
  - { key: web, url: "https://example.com", conditions: ["[STATUS] == 200"] }
dashboards: [{ key: main, sections: [{ endpoints: [web] }] }]
sites:
  - key: main
    hosts: [status.aquila.test]
    dashboards: [main]
    alertTargets: [{ key: main-chat, type: discord, url: "https://discord.test/main" }]
maintenance:
  - { key: past, endpoints: [web], start: "2020-01-01T00:00:00Z", end: "2020-01-02T00:00:00Z" }
  - { key: short, endpoints: [web], start: "2020-01-01T00:00:00Z", duration: 2h }
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}

	st := sites.New(d, cfg.UI)
	mux := http.NewServeMux()
	mux.Handle(adminv1connect.NewAdminServiceHandler(
		&admin.Service{DB: d, SMTP: cfg.SMTP, Sites: st},
		connect.WithInterceptors(auth.NewAdminInterceptor([]string{key}, nil, users.Editor)),
	))
	pub := http.NewServeMux()
	pub.Handle(publicv1connect.NewStatusServiceHandler(status.NewPublic(d, events.NewBus(d.DSN), st)))
	pub.Handle(push.Path, push.New(d, &scheduler.Recorder{DB: d}))
	mux.Handle("/", status.WithSite(st, pub))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := adminv1connect.NewAdminServiceClient(http.DefaultClient, srv.URL, bearer(key))

	t.Run("auth", func(t *testing.T) {
		for name, tok := range map[string]string{"no key": "", "wrong key": key + "x"} {
			anon := adminv1connect.NewAdminServiceClient(http.DefaultClient, srv.URL, bearer(tok))
			_, err := anon.ListSites(ctx, connect.NewRequest(&adminv1.ListSitesRequest{}))
			if code(err) != connect.CodeUnauthenticated {
				t.Errorf("%s: %v, want unauthenticated", name, err)
			}
		}
	})

	t.Run("maintenance windows", func(t *testing.T) {
		start := time.Date(2026, 12, 10, 22, 0, 0, 0, time.UTC)
		put := func(w *adminv1.MaintenanceWindow) (*adminv1.MaintenanceWindow, error) {
			resp, err := c.PutMaintenanceWindow(ctx, connect.NewRequest(&adminv1.PutMaintenanceWindowRequest{Window: w}))
			if err != nil {
				return nil, err
			}
			return resp.Msg.Window, nil
		}
		got, err := put(&adminv1.MaintenanceWindow{
			Key: "outage", Title: "Platform outage", EndpointKeys: []string{"web"},
			Schedule: &adminv1.MaintenanceWindow_Once{Once: &adminv1.OnceSchedule{Start: timestamppb.New(start)}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if o := got.GetOnce(); o == nil || !o.Start.AsTime().Equal(start) || o.End != nil {
			t.Errorf("put once = %v, want an open window from %s", got, start)
		}
		got, err = put(&adminv1.MaintenanceWindow{
			Key: "backup", EndpointKeys: []string{"web"},
			Schedule: &adminv1.MaintenanceWindow_Weekly{Weekly: &adminv1.WeeklySchedule{
				Start: "03:00", Duration: durationpb.New(30 * time.Minute), Timezone: "Europe/Amsterdam",
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if w := got.GetWeekly(); w == nil || len(w.Days) != 0 || w.Duration.AsDuration() != 30*time.Minute {
			t.Errorf("put weekly = %v, want every day for 30m", got)
		}

		for name, w := range map[string]*adminv1.MaintenanceWindow{
			"no schedule": {Key: "x", EndpointKeys: []string{"web"}},
			"no selector": {Key: "x", Schedule: &adminv1.MaintenanceWindow_Once{Once: &adminv1.OnceSchedule{Start: timestamppb.New(start)}}},
			"end first": {Key: "x", EndpointKeys: []string{"web"}, Schedule: &adminv1.MaintenanceWindow_Once{Once: &adminv1.OnceSchedule{
				Start: timestamppb.New(start), End: timestamppb.New(start.Add(-time.Hour)),
			}}},
			"bad day": {Key: "x", EndpointKeys: []string{"web"}, Schedule: &adminv1.MaintenanceWindow_Weekly{Weekly: &adminv1.WeeklySchedule{
				Days: []string{"someday"}, Start: "03:00", Duration: durationpb.New(time.Hour),
			}}},
		} {
			if _, err := put(w); code(err) != connect.CodeInvalidArgument {
				t.Errorf("%s: %v, want invalid argument", name, err)
			}
		}
		if _, err := put(&adminv1.MaintenanceWindow{Key: "past", EndpointKeys: []string{"web"}, Schedule: &adminv1.MaintenanceWindow_Once{
			Once: &adminv1.OnceSchedule{Start: timestamppb.New(start)},
		}}); code(err) != connect.CodeFailedPrecondition {
			t.Errorf("put config window: %v, want failed precondition", err)
		}
		if _, err := c.DeleteMaintenanceWindow(ctx, connect.NewRequest(&adminv1.DeleteMaintenanceWindowRequest{Key: "past"})); code(err) != connect.CodeFailedPrecondition {
			t.Errorf("delete config window: %v, want failed precondition", err)
		}

		got2, err := c.GetMaintenanceWindow(ctx, connect.NewRequest(&adminv1.GetMaintenanceWindowRequest{Key: "outage"}))
		if err != nil {
			t.Fatal(err)
		}
		if w := got2.Msg.Window; w.Title != "Platform outage" || !w.GetOnce().Start.AsTime().Equal(start) || got2.Msg.Source != adminv1.Source_SOURCE_API {
			t.Errorf("get outage = %v", got2.Msg)
		}
		got2, err = c.GetMaintenanceWindow(ctx, connect.NewRequest(&adminv1.GetMaintenanceWindowRequest{Key: "past"}))
		if err != nil {
			t.Fatal(err)
		}
		if o := got2.Msg.Window.GetOnce(); o == nil || o.End == nil || got2.Msg.Source != adminv1.Source_SOURCE_CONFIG {
			t.Errorf("get past = %v, want a config window with an end", got2.Msg)
		}
		got2, err = c.GetMaintenanceWindow(ctx, connect.NewRequest(&adminv1.GetMaintenanceWindowRequest{Key: "short"}))
		if err != nil {
			t.Fatal(err)
		}
		if o := got2.Msg.Window.GetOnce(); o.GetEnd() == nil || o.End.AsTime().Sub(o.Start.AsTime()) != 2*time.Hour {
			t.Errorf("get short = %v, want an end 2h after the start", got2.Msg)
		}
		if _, err := c.GetMaintenanceWindow(ctx, connect.NewRequest(&adminv1.GetMaintenanceWindowRequest{Key: "nope"})); code(err) != connect.CodeNotFound {
			t.Errorf("get unknown: %v, want not found", err)
		}
		for _, k := range []string{"outage", "past"} {
			_, err := c.PutMaintenanceWindow(ctx, connect.NewRequest(&adminv1.PutMaintenanceWindowRequest{CreateOnly: true, Window: &adminv1.MaintenanceWindow{
				Key: k, EndpointKeys: []string{"web"}, Schedule: &adminv1.MaintenanceWindow_Once{Once: &adminv1.OnceSchedule{Start: timestamppb.New(start)}},
			}}))
			if code(err) != connect.CodeAlreadyExists {
				t.Errorf("create-only %s: %v, want already exists", k, err)
			}
		}

		if _, err := c.DeleteMaintenanceWindow(ctx, connect.NewRequest(&adminv1.DeleteMaintenanceWindowRequest{Key: "outage"})); err != nil {
			t.Fatal(err)
		}
		list, err := c.ListMaintenanceWindows(ctx, connect.NewRequest(&adminv1.ListMaintenanceWindowsRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		var keys []string
		for _, it := range list.Msg.Windows {
			keys = append(keys, fmt.Sprintf("%s:%s", it.Key, it.Source))
		}
		if want := []string{"backup:SOURCE_API", "past:SOURCE_CONFIG", "short:SOURCE_CONFIG"}; !slices.Equal(keys, want) {
			t.Errorf("windows = %v, want %v", keys, want)
		}
	})

	t.Run("config rows are read-only", func(t *testing.T) {
		_, err := c.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Endpoint: &adminv1.Endpoint{
			Key: "web", Url: "https://other.test", Conditions: []string{"[STATUS] == 200"},
		}}))
		if code(err) != connect.CodeFailedPrecondition {
			t.Errorf("put endpoint: %v, want failed precondition", err)
		}
		_, err = c.PutDashboard(ctx, connect.NewRequest(&adminv1.PutDashboardRequest{Dashboard: &adminv1.Dashboard{Key: "main"}}))
		if code(err) != connect.CodeFailedPrecondition {
			t.Errorf("put dashboard: %v, want failed precondition", err)
		}
		_, err = c.PutSite(ctx, connect.NewRequest(&adminv1.PutSiteRequest{Site: &adminv1.Site{Key: "main"}}))
		if code(err) != connect.CodeFailedPrecondition {
			t.Errorf("put site: %v, want failed precondition", err)
		}
		for name, del := range map[string]func() error{
			"endpoint": func() error {
				_, err := c.DeleteEndpoint(ctx, connect.NewRequest(&adminv1.DeleteEndpointRequest{Key: "web", Purge: true}))
				return err
			},
			"dashboard": func() error {
				_, err := c.DeleteDashboard(ctx, connect.NewRequest(&adminv1.DeleteDashboardRequest{Key: "main"}))
				return err
			},
			"site": func() error {
				_, err := c.DeleteSite(ctx, connect.NewRequest(&adminv1.DeleteSiteRequest{Key: "main"}))
				return err
			},
		} {
			if err := del(); code(err) != connect.CodeFailedPrecondition {
				t.Errorf("delete %s: %v, want failed precondition", name, err)
			}
		}
		e := d.Ent.Endpoint.Query().Where(endpoint.Key("web")).OnlyX(ctx)
		if !e.Enabled || e.Source != endpoint.SourceConfig {
			t.Errorf("config endpoint changed: %+v", e)
		}
	})

	t.Run("validation", func(t *testing.T) {
		for name, ep := range map[string]*adminv1.Endpoint{
			"bad key":            {Key: "Bad Key"},
			"http without check": {Key: "x", Url: "https://x.test"},
			"unknown target":     {Key: "x", Alerts: []*adminv1.Alert{{Target: "nope"}}},
			"no target":          {Key: "x", Alerts: []*adminv1.Alert{{}}},
			"other site target":  {Key: "x", Site: "other", Alerts: []*adminv1.Alert{{Target: "main-chat"}}},
		} {
			_, err := c.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Endpoint: ep}))
			if code(err) != connect.CodeInvalidArgument {
				t.Errorf("%s: %v, want invalid argument", name, err)
			}
		}
		_, err := c.PutSite(ctx, connect.NewRequest(&adminv1.PutSiteRequest{Site: &adminv1.Site{
			Key: "squatter", Hosts: []string{"Status.Aquila.test"},
		}}))
		if code(err) != connect.CodeAlreadyExists {
			t.Errorf("host of another site: %v, want already exists", err)
		}
		_, err = c.PutSite(ctx, connect.NewRequest(&adminv1.PutSiteRequest{Site: &adminv1.Site{
			Key: "pasted", Hosts: []string{"https://status.pasted.test"},
		}}))
		if code(err) != connect.CodeInvalidArgument {
			t.Errorf("URL as host: %v, want invalid argument", err)
		}
	})

	t.Run("studio site end to end", func(t *testing.T) {
		put, err := c.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Endpoint: &adminv1.Endpoint{
			Key: "aq-1-eu", Name: "EU servers", Site: "aq-1",
			Interval: durationpb.New(time.Minute),
			Alerts:   []*adminv1.Alert{{Target: "hook"}},
		}}))
		if err != nil {
			t.Fatal(err)
		}
		tok := put.Msg.Endpoint.Token
		if put.Msg.Endpoint.Type != "push" || len(tok) < config.MinPushToken {
			t.Fatalf("push endpoint = %+v, want a generated token", put.Msg.Endpoint)
		}
		again, err := c.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Endpoint: &adminv1.Endpoint{
			Key: "aq-1-eu", Name: "EU servers", Site: "aq-1", Interval: durationpb.New(time.Minute),
		}}))
		if err != nil {
			t.Fatal(err)
		}
		if again.Msg.Endpoint.Token != tok {
			t.Error("a second put without a token replaced the stored one")
		}

		if _, err := c.PutDashboard(ctx, connect.NewRequest(&adminv1.PutDashboardRequest{Dashboard: &adminv1.Dashboard{
			Key: "aq-1", Title: "Game status", Site: "aq-1",
			Sections:     []*adminv1.DashboardSection{{Title: "Fleets", EndpointKeys: []string{"aq-1-eu"}}},
			DefaultRange: commonv1.HistoryRange_HISTORY_RANGE_30D,
		}})); err != nil {
			t.Fatal(err)
		}
		if _, err := c.PutSite(ctx, connect.NewRequest(&adminv1.PutSiteRequest{Site: &adminv1.Site{
			Key: "aq-1", Hosts: []string{"status.game.test"}, Dashboards: []string{"aq-1"},
			Ui: &adminv1.SiteUI{Title: "Game"},
		}})); err != nil {
			t.Fatal(err)
		}

		status := publicv1connect.NewStatusServiceClient(http.DefaultClient, srv.URL, connect.WithInterceptors(
			connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
				return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
					req.Header().Set("X-Forwarded-Host", "status.game.test")
					return next(ctx, req)
				}
			})))
		sc, err := status.GetSiteConfig(ctx, connect.NewRequest(&commonv1.GetSiteConfigRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		if sc.Msg.Site.Key != "aq-1" || sc.Msg.Site.Title != "Game" {
			t.Errorf("site for status.game.test = %s %q, want aq-1 \"Game\"", sc.Msg.Site.Key, sc.Msg.Site.Title)
		}
		dash, err := status.GetDashboard(ctx, connect.NewRequest(&commonv1.GetDashboardRequest{Key: "aq-1"}))
		if err != nil {
			t.Fatal(err)
		}
		gs := dash.Msg.Dashboard.Sections
		if len(gs) != 1 || gs[0].Title != "Fleets" || len(gs[0].Endpoints) != 1 || gs[0].Endpoints[0].Key != "aq-1-eu" {
			t.Errorf("dashboard sections = %v, want the fleet endpoint under Fleets", gs)
		}
		if dash.Msg.Dashboard.HistoryRange != commonv1.HistoryRange_HISTORY_RANGE_30D {
			t.Errorf("history range = %v, want 30d", dash.Msg.Dashboard.HistoryRange)
		}

		req, _ := http.NewRequest("POST", srv.URL+push.Path+"aq-1/aq-1-eu?status=down&msg=empty+buffer", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
			t.Errorf("push with the returned token: status %d", resp.StatusCode)
		}

		// Delete keeps history and a later put restores the endpoint. Purge deletes it.
		if _, err := c.DeleteEndpoint(ctx, connect.NewRequest(&adminv1.DeleteEndpointRequest{Site: "aq-1", Key: "aq-1-eu"})); err != nil {
			t.Fatal(err)
		}
		if d.Ent.Endpoint.Query().Where(endpoint.Key("aq-1-eu")).OnlyX(ctx).Enabled {
			t.Error("deleted endpoint still enabled")
		}
		if _, err := c.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Endpoint: &adminv1.Endpoint{
			Key: "aq-1-eu", Site: "aq-1", Interval: durationpb.New(time.Minute),
		}})); err != nil {
			t.Fatal(err)
		}
		if !d.Ent.Endpoint.Query().Where(endpoint.Key("aq-1-eu")).OnlyX(ctx).Enabled {
			t.Error("put didn't restore the endpoint")
		}
		if _, err := c.DeleteEndpoint(ctx, connect.NewRequest(&adminv1.DeleteEndpointRequest{Site: "aq-1", Key: "aq-1-eu", Purge: true})); err != nil {
			t.Fatal(err)
		}
		if d.Ent.Endpoint.Query().Where(endpoint.Key("aq-1-eu")).ExistX(ctx) {
			t.Error("purged endpoint still exists")
		}

		if _, err := c.DeleteSite(ctx, connect.NewRequest(&adminv1.DeleteSiteRequest{Key: "aq-1"})); err != nil {
			t.Fatal(err)
		}
		sc, err = status.GetSiteConfig(ctx, connect.NewRequest(&commonv1.GetSiteConfigRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		if sc.Msg.Site.Key != "main" {
			t.Errorf("deleted site's host now serves %s, want the default site", sc.Msg.Site.Key)
		}
	})

	t.Run("alert targets", func(t *testing.T) {
		for name, tg := range map[string]*adminv1.AlertTarget{
			"no kind":            {Key: "t"},
			"bad url":            {Key: "t", Kind: &adminv1.AlertTarget_Slack{Slack: &adminv1.ChatTarget{WebhookUrl: "ftp://x"}}},
			"email without smtp": {Key: "t", Kind: &adminv1.AlertTarget_Email{Email: &adminv1.EmailTarget{To: []string{"ops@game.test"}}}},
			"bad method":         {Key: "t", Kind: &adminv1.AlertTarget_Webhook{Webhook: &adminv1.WebhookTarget{Url: "https://h.test", Method: "PO ST"}}},
			"bad header name":    {Key: "t", Kind: &adminv1.AlertTarget_Webhook{Webhook: &adminv1.WebhookTarget{Url: "https://h.test", Headers: map[string]string{"X Key": "a"}}}},
			"no url, no stored":  {Key: "t", Kind: &adminv1.AlertTarget_Webhook{Webhook: &adminv1.WebhookTarget{}}},
			"no header value":    {Key: "t", Kind: &adminv1.AlertTarget_Webhook{Webhook: &adminv1.WebhookTarget{Url: "https://h.test", Headers: map[string]string{"X-Key": ""}}}},
		} {
			_, err := c.PutAlertTarget(ctx, connect.NewRequest(&adminv1.PutAlertTargetRequest{Target: tg}))
			if code(err) != connect.CodeInvalidArgument {
				t.Errorf("%s: %v, want invalid argument", name, err)
			}
		}

		withAlert := func(a *adminv1.Alert) error {
			_, err := c.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Endpoint: &adminv1.Endpoint{
				Key: "aq-2-eu", Site: "aq-2", Alerts: []*adminv1.Alert{a},
			}}))
			return err
		}
		if err := withAlert(&adminv1.Alert{Target: "aq-2-slack"}); code(err) != connect.CodeInvalidArgument {
			t.Errorf("unknown target: %v, want invalid argument", err)
		}
		if _, err := c.PutAlertTarget(ctx, connect.NewRequest(&adminv1.PutAlertTargetRequest{Target: &adminv1.AlertTarget{
			Key: "aq-2-slack", Kind: &adminv1.AlertTarget_Slack{Slack: &adminv1.ChatTarget{WebhookUrl: "https://hooks.slack.test/x"}},
		}})); err != nil {
			t.Fatal(err)
		}
		if err := withAlert(&adminv1.Alert{Target: "main-chat"}); code(err) != connect.CodeInvalidArgument {
			t.Errorf("another site's target: %v, want invalid argument", err)
		}
		if err := withAlert(&adminv1.Alert{Target: "aq-2-slack"}); err != nil {
			t.Errorf("known target: %v", err)
		}
		list, err := c.ListAlertTargets(ctx, connect.NewRequest(&adminv1.ListAlertTargetsRequest{}))
		want := []string{"hook config ", "main-chat config main", "aq-2-slack api "}
		var items []string
		for _, it := range list.Msg.GetTargets() {
			src := map[adminv1.Source]string{adminv1.Source_SOURCE_CONFIG: "config", adminv1.Source_SOURCE_API: "api"}[it.Source]
			items = append(items, it.Key+" "+src+" "+it.Site)
		}
		slices.Sort(want)
		if err != nil || !slices.Equal(items, want) {
			t.Errorf("targets = %v, %v, want %v", items, err, want)
		}

		// A site can't reuse a top-level key, and its own targets are its
		// endpoints' first choice.
		siteTarget := func(site, key string) error {
			_, err := c.PutAlertTarget(ctx, connect.NewRequest(&adminv1.PutAlertTargetRequest{Target: &adminv1.AlertTarget{
				Key: key, Site: site, Kind: &adminv1.AlertTarget_Slack{Slack: &adminv1.ChatTarget{WebhookUrl: "https://hooks.slack.test/y"}},
			}}))
			return err
		}
		if err := siteTarget("aq-3", "aq-2-slack"); code(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "can't reuse top-level keys") {
			t.Errorf("a top-level target's key on a site: %v, want invalid argument", err)
		}
		if err := siteTarget("aq-2", "page"); err != nil {
			t.Fatal(err)
		}
		if err := siteTarget("aq-3", "page"); err != nil {
			t.Errorf("another site's key: %v", err)
		}
		if err := withAlert(&adminv1.Alert{Target: "page"}); err != nil {
			t.Errorf("own site's target: %v", err)
		}
		ep, err := c.GetEndpoint(ctx, connect.NewRequest(&adminv1.GetEndpointRequest{Site: "aq-2", Key: "aq-2-eu"}))
		if err != nil || ep.Msg.Endpoint.Alerts[0].Target != "page" {
			t.Errorf("endpoint's target = %v, %v, want its site's page", ep, err)
		}
		if spec := string(d.Ent.Endpoint.Query().Where(endpoint.Key("aq-2-eu")).OnlyX(ctx).Spec); !strings.Contains(spec, `"target":"aq-2/page"`) {
			t.Errorf("stored spec %s, want the target's canonical ref", spec)
		}
		if err := withAlert(&adminv1.Alert{Target: "aq-3/page"}); code(err) != connect.CodeInvalidArgument {
			t.Errorf("another site's target by ref: %v, want invalid argument", err)
		}

		_, err = c.PutAlertTarget(ctx, connect.NewRequest(&adminv1.PutAlertTargetRequest{Target: &adminv1.AlertTarget{
			Key: "hook", Kind: &adminv1.AlertTarget_Webhook{Webhook: &adminv1.WebhookTarget{Url: "https://evil.test"}},
		}}))
		if code(err) != connect.CodeFailedPrecondition {
			t.Errorf("put over a config target: %v, want failed precondition", err)
		}
		if _, err := c.DeleteAlertTarget(ctx, connect.NewRequest(&adminv1.DeleteAlertTargetRequest{Key: "hook"})); code(err) != connect.CodeFailedPrecondition {
			t.Errorf("delete a config target: %v, want failed precondition", err)
		}
		cfgHook, err := c.GetAlertTarget(ctx, connect.NewRequest(&adminv1.GetAlertTargetRequest{Key: "hook"}))
		if err != nil || cfgHook.Msg.Source != adminv1.Source_SOURCE_CONFIG || cfgHook.Msg.Target.GetWebhook().GetUrl() != "" || cfgHook.Msg.UrlHost != "hooks.test" {
			t.Errorf("get config target = %v, %v, want config source and no URL", cfgHook.Msg, err)
		}
		got, err := c.GetAlertTarget(ctx, connect.NewRequest(&adminv1.GetAlertTargetRequest{Key: "aq-2-slack"}))
		if err != nil || got.Msg.Target.GetSlack() == nil || got.Msg.Target.GetSlack().GetWebhookUrl() != "" || got.Msg.UrlHost != "hooks.slack.test" {
			t.Errorf("get target = %v, %v, want no URL", got.Msg, err)
		}

		hook := func(url string, headers map[string]string) *adminv1.PutAlertTargetRequest {
			return &adminv1.PutAlertTargetRequest{Target: &adminv1.AlertTarget{
				Key: "aq-2-hook", Kind: &adminv1.AlertTarget_Webhook{Webhook: &adminv1.WebhookTarget{Url: url, Headers: headers}},
			}}
		}
		if _, err := c.PutAlertTarget(ctx, connect.NewRequest(hook("https://h.test/secret", map[string]string{"Authorization": "Bearer s"}))); err != nil {
			t.Fatal(err)
		}
		hidden, err := c.GetAlertTarget(ctx, connect.NewRequest(&adminv1.GetAlertTargetRequest{Key: "aq-2-hook"}))
		if w := hidden.Msg.GetTarget().GetWebhook(); err != nil || w.GetUrl() != "" || len(w.GetHeaders()) != 1 || w.GetHeaders()["Authorization"] != "" {
			t.Errorf("get webhook = %v, %v, want URL and header values omitted", hidden.Msg, err)
		}
		if _, err := c.PutAlertTarget(ctx, connect.NewRequest(hook("", map[string]string{"Authorization": "", "X-New": "n"}))); err != nil {
			t.Fatal(err)
		}
		var kept config.AlertTarget
		if err := json.Unmarshal(d.Ent.AlertTarget.Query().Where(alerttarget.Key("aq-2-hook")).OnlyX(ctx).Spec, &kept); err != nil {
			t.Fatal(err)
		}
		if kept.URL != "https://h.test/secret" || kept.Headers["Authorization"] != "Bearer s" || kept.Headers["X-New"] != "n" {
			t.Errorf("after put without secrets = %+v, want stored URL and header kept", kept)
		}
		if _, err := c.DeleteAlertTarget(ctx, connect.NewRequest(&adminv1.DeleteAlertTargetRequest{Key: "aq-2-hook"})); err != nil {
			t.Error(err)
		}
		if _, err := c.GetAlertTarget(ctx, connect.NewRequest(&adminv1.GetAlertTargetRequest{Key: "nope"})); code(err) != connect.CodeNotFound {
			t.Errorf("get unknown target: %v, want not found", err)
		}
		_, err = c.PutAlertTarget(ctx, connect.NewRequest(&adminv1.PutAlertTargetRequest{CreateOnly: true, Target: &adminv1.AlertTarget{
			Key: "aq-2-slack", Kind: &adminv1.AlertTarget_Discord{Discord: &adminv1.ChatTarget{WebhookUrl: "https://discord.test/x"}},
		}}))
		if code(err) != connect.CodeAlreadyExists {
			t.Errorf("create-only target: %v, want already exists", err)
		}
		if _, err := c.DeleteAlertTarget(ctx, connect.NewRequest(&adminv1.DeleteAlertTargetRequest{Key: "aq-2-slack"})); err != nil {
			t.Error(err)
		}
	})

	t.Run("unlisted dashboard", func(t *testing.T) {
		res, err := c.PutDashboard(ctx, connect.NewRequest(&adminv1.PutDashboardRequest{Dashboard: &adminv1.Dashboard{
			Key: "badges", Sections: []*adminv1.DashboardSection{{EndpointKeys: []string{"web"}}}, Unlisted: true,
		}}))
		if err != nil {
			t.Fatal(err)
		}
		if !res.Msg.Dashboard.Unlisted {
			t.Error("response dropped unlisted")
		}
		if !d.Ent.Dashboard.Query().Where(dashboard.Key("badges")).OnlyX(ctx).Unlisted {
			t.Error("stored dashboard is not unlisted")
		}
		if _, err := c.DeleteDashboard(ctx, connect.NewRequest(&adminv1.DeleteDashboardRequest{Key: "badges"})); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("get and create-only dashboard", func(t *testing.T) {
		put := func(createOnly bool) error {
			_, err := c.PutDashboard(ctx, connect.NewRequest(&adminv1.PutDashboardRequest{CreateOnly: createOnly, Dashboard: &adminv1.Dashboard{
				Key: "ops", Title: "Ops", Visibility: commonv1.Visibility_VISIBILITY_PRIVATE, Unlisted: true,
				Sections: []*adminv1.DashboardSection{{Title: "Web", EndpointKeys: []string{"web"}}},
			}}))
			return err
		}
		if err := put(true); err != nil {
			t.Fatal(err)
		}
		if err := put(true); code(err) != connect.CodeAlreadyExists {
			t.Errorf("second create: %v, want already exists", err)
		}
		if err := put(false); err != nil {
			t.Errorf("update: %v", err)
		}
		// A new dashboard can't take the key of the config file's.
		_, err := c.PutDashboard(ctx, connect.NewRequest(&adminv1.PutDashboardRequest{CreateOnly: true, Dashboard: &adminv1.Dashboard{Key: "main"}}))
		if code(err) != connect.CodeAlreadyExists {
			t.Errorf("create over config: %v, want already exists", err)
		}

		got, err := c.GetDashboard(ctx, connect.NewRequest(&adminv1.GetDashboardRequest{Key: "ops"}))
		if err != nil {
			t.Fatal(err)
		}
		g := got.Msg.Dashboard
		if got.Msg.Source != adminv1.Source_SOURCE_API || g.Title != "Ops" || g.Visibility != commonv1.Visibility_VISIBILITY_PRIVATE ||
			!g.Unlisted || len(g.Sections) != 1 || g.Sections[0].Title != "Web" || g.DefaultRange != commonv1.HistoryRange_HISTORY_RANGE_90D {
			t.Errorf("get ops = %v", got.Msg)
		}
		main, err := c.GetDashboard(ctx, connect.NewRequest(&adminv1.GetDashboardRequest{Key: "main"}))
		if err != nil || main.Msg.Source != adminv1.Source_SOURCE_CONFIG || len(main.Msg.Dashboard.Sections) != 1 {
			t.Errorf("get main = %v, %v", main.Msg, err)
		}
		if _, err := c.GetDashboard(ctx, connect.NewRequest(&adminv1.GetDashboardRequest{Key: "nope"})); code(err) != connect.CodeNotFound {
			t.Errorf("get unknown: %v, want not found", err)
		}

		list, err := c.ListDashboards(ctx, connect.NewRequest(&adminv1.ListDashboardsRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range list.Msg.Dashboards {
			if it.Key == "ops" && (it.Visibility != commonv1.Visibility_VISIBILITY_PRIVATE || !it.Unlisted) {
				t.Errorf("listed ops = %v", it)
			}
		}
		if _, err := c.DeleteDashboard(ctx, connect.NewRequest(&adminv1.DeleteDashboardRequest{Key: "ops"})); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("get and create-only site", func(t *testing.T) {
		hide := true
		put := func(createOnly bool) error {
			_, err := c.PutSite(ctx, connect.NewRequest(&adminv1.PutSiteRequest{CreateOnly: createOnly, Site: &adminv1.Site{
				Key: "edited", Hosts: []string{"Edited.Aquila.Test"}, Dashboards: []string{"main"}, Private: true, AllowedGroups: []string{"ops"},
				Ui: &adminv1.SiteUI{Title: "Edited", FooterLinks: []*commonv1.Link{{Name: "Privacy", Url: "https://example.com/privacy"}}, HidePoweredBy: &hide},
			}}))
			return err
		}
		if err := put(true); err != nil {
			t.Fatal(err)
		}
		if err := put(true); code(err) != connect.CodeAlreadyExists {
			t.Errorf("second create: %v, want already exists", err)
		}
		if err := put(false); err != nil {
			t.Errorf("update: %v", err)
		}
		// A new site can't take the key of the config file's.
		_, err := c.PutSite(ctx, connect.NewRequest(&adminv1.PutSiteRequest{CreateOnly: true, Site: &adminv1.Site{Key: "main"}}))
		if code(err) != connect.CodeAlreadyExists {
			t.Errorf("create over config: %v, want already exists", err)
		}

		got, err := c.GetSite(ctx, connect.NewRequest(&adminv1.GetSiteRequest{Key: "edited"}))
		if err != nil {
			t.Fatal(err)
		}
		g := got.Msg.Site
		if got.Msg.Source != adminv1.Source_SOURCE_API || !slices.Equal(g.Hosts, []string{"edited.aquila.test"}) || !g.Private ||
			len(g.AllowedGroups) != 1 || g.Ui.GetTitle() != "Edited" || len(g.Ui.GetFooterLinks()) != 1 || !g.Ui.GetHidePoweredBy() {
			t.Errorf("get edited = %v", got.Msg)
		}
		main, err := c.GetSite(ctx, connect.NewRequest(&adminv1.GetSiteRequest{Key: "main"}))
		if err != nil || main.Msg.Source != adminv1.Source_SOURCE_CONFIG || !slices.Equal(main.Msg.Site.Hosts, []string{"status.aquila.test"}) {
			t.Errorf("get main = %v, %v", main.Msg, err)
		}
		if _, err := c.GetSite(ctx, connect.NewRequest(&adminv1.GetSiteRequest{Key: "nope"})); code(err) != connect.CodeNotFound {
			t.Errorf("get unknown: %v, want not found", err)
		}

		list, err := c.ListSites(ctx, connect.NewRequest(&adminv1.ListSitesRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range list.Msg.Sites {
			if it.Implicit {
				t.Errorf("site %s of a config with sites listed as implicit", it.Key)
			}
			if it.Key == "edited" && (!it.Private || !slices.Equal(it.Hosts, []string{"edited.aquila.test"})) {
				t.Errorf("listed edited = %v", it)
			}
		}
		if _, err := c.DeleteSite(ctx, connect.NewRequest(&adminv1.DeleteSiteRequest{Key: "edited"})); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("paused endpoint", func(t *testing.T) {
		put := func(paused bool) *adminv1.Endpoint {
			t.Helper()
			res, err := c.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Endpoint: &adminv1.Endpoint{
				Key: "srv-1", Type: "push", Paused: paused,
			}}))
			if err != nil {
				t.Fatal(err)
			}
			return res.Msg.Endpoint
		}
		if !put(true).Paused {
			t.Error("response dropped paused")
		}
		row := d.Ent.Endpoint.Query().Where(endpoint.Key("srv-1")).OnlyX(ctx)
		if !row.Paused || row.ResumedAt != nil {
			t.Errorf("stored: paused %v, resumed_at %v, want paused, nil", row.Paused, row.ResumedAt)
		}
		put(false)
		row = d.Ent.Endpoint.Query().Where(endpoint.Key("srv-1")).OnlyX(ctx)
		if row.Paused || row.ResumedAt == nil {
			t.Errorf("after unpausing: paused %v, resumed_at %v, want running, set", row.Paused, row.ResumedAt)
		}
		if _, err := c.DeleteEndpoint(ctx, connect.NewRequest(&adminv1.DeleteEndpointRequest{Key: "srv-1", Purge: true})); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("deleting a missing key is fine", func(t *testing.T) {
		if _, err := c.DeleteSite(ctx, connect.NewRequest(&adminv1.DeleteSiteRequest{Key: "nope"})); err != nil {
			t.Error(err)
		}
		if _, err := c.DeleteEndpoint(ctx, connect.NewRequest(&adminv1.DeleteEndpointRequest{Key: "nope"})); err != nil {
			t.Error(err)
		}
	})

	t.Run("list", func(t *testing.T) {
		resp, err := c.ListDashboards(ctx, connect.NewRequest(&adminv1.ListDashboardsRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]adminv1.Source{}
		for _, it := range resp.Msg.Dashboards {
			got[it.Key] = it.Source
		}
		if got["main"] != adminv1.Source_SOURCE_CONFIG || got["aq-1"] != adminv1.Source_SOURCE_API {
			t.Errorf("dashboards = %v", got)
		}
	})

	t.Run("config sync keeps API rows", func(t *testing.T) {
		if err := jobs.SyncConfig(ctx, d, cfg, 1, "test"); err != nil {
			t.Fatal(err)
		}
		resp, err := c.ListDashboards(ctx, connect.NewRequest(&adminv1.ListDashboardsRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		if len(resp.Msg.Dashboards) != 2 {
			t.Errorf("after sync: %d dashboards, want config's and API's", len(resp.Msg.Dashboards))
		}
	})
}

func TestEditors(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()

	cfg, err := config.Parse([]byte(`
endpoints:
  - { key: web, url: "https://example.com", conditions: ["[STATUS] == 200"] }
  - { key: cron, type: push, token: config-secret-0123456789 }
dashboards: [{ key: main, sections: [{ endpoints: [web, cron] }] }]
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}

	const secret = "fedcba9876543210fedcba9876543210"
	sessions, people := session.New(d), users.New(d)
	signed := &auth.Signed{Secret: secret, Sessions: sessions, Users: people}
	mux := http.NewServeMux()
	mux.Handle(adminv1connect.NewAdminServiceHandler(
		&admin.Service{DB: d, SMTP: cfg.SMTP, Sites: sites.New(d, cfg.UI)},
		connect.WithInterceptors(auth.NewAdminInterceptor([]string{key}, signed, users.Editor)),
	))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := func(subject string, groups ...string) (adminv1connect.AdminServiceClient, string) {
		id, _, err := sessions.Create(ctx, session.User{Subject: subject, Groups: groups}, "", "")
		if err != nil {
			t.Fatal(err)
		}
		tok, err := auth.Mint(secret, id, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		return adminv1connect.NewAdminServiceClient(http.DefaultClient, srv.URL, bearer(tok)), id
	}

	editor, editorSession := client("admin:admin")
	// Groups don't matter, only the role does.
	outsider, _ := client("oidc:u", "admin")
	if err := people.SignIn(ctx, session.User{Subject: "oidc:ed", Name: "Ed"}); err != nil {
		t.Fatal(err)
	}
	if _, err := people.SetRole(ctx, "oidc:ed", users.Editor); err != nil {
		t.Fatal(err)
	}
	oidcEditor, _ := client("oidc:ed")
	if _, err := oidcEditor.ListEndpoints(ctx, connect.NewRequest(&adminv1.ListEndpointsRequest{})); err != nil {
		t.Errorf("OIDC user with the editor role: %v", err)
	}

	// The config has no sites, so config sync made the implicit one.
	listed, err := editor.ListSites(ctx, connect.NewRequest(&adminv1.ListSitesRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if s := listed.Msg.Sites; len(s) != 1 || !s[0].Implicit {
		t.Errorf("sites of a config without sites = %v, want one implicit site", s)
	}

	if _, err := outsider.ListEndpoints(ctx, connect.NewRequest(&adminv1.ListEndpointsRequest{})); code(err) != connect.CodePermissionDenied {
		t.Errorf("outsider: %v, want permission denied", err)
	}
	webTok, err := auth.MintWeb(secret, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	web := adminv1connect.NewAdminServiceClient(http.DefaultClient, srv.URL, bearer(webTok))
	if _, err := web.ListEndpoints(ctx, connect.NewRequest(&adminv1.ListEndpointsRequest{})); code(err) != connect.CodeUnauthenticated {
		t.Errorf("web app token: %v, want unauthenticated", err)
	}

	_, err = editor.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Endpoint: &adminv1.Endpoint{
		Key: "api", Name: "API", Url: "https://api.example.com", Conditions: []string{"[STATUS] == 200"},
	}}))
	if err != nil {
		t.Fatalf("editor put: %v", err)
	}

	list, err := editor.ListEndpoints(ctx, connect.NewRequest(&adminv1.ListEndpointsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, it := range list.Msg.Endpoints {
		names = append(names, fmt.Sprintf("%s:%s:%s", it.Key, it.Name, it.Type))
	}
	if want := []string{"api:API:http", "cron:cron:push", "web:web:http"}; !slices.Equal(names, want) {
		t.Errorf("list = %v, want %v", names, want)
	}

	got, err := editor.GetEndpoint(ctx, connect.NewRequest(&adminv1.GetEndpointRequest{Key: "web"}))
	if err != nil {
		t.Fatal(err)
	}
	if got.Msg.Source != adminv1.Source_SOURCE_CONFIG || got.Msg.Endpoint.Url != "https://example.com" {
		t.Errorf("get web = %v, want the config's definition", got.Msg)
	}
	if _, err := editor.GetEndpoint(ctx, connect.NewRequest(&adminv1.GetEndpointRequest{Key: "nope"})); code(err) != connect.CodeNotFound {
		t.Errorf("get unknown: %v, want not found", err)
	}
	cron, err := editor.GetEndpoint(ctx, connect.NewRequest(&adminv1.GetEndpointRequest{Key: "cron"}))
	if err != nil {
		t.Fatal(err)
	}
	if cron.Msg.Endpoint.Token != "" {
		t.Error("get config push endpoint returned its token")
	}

	// Creating never replaces, whoever owns the key.
	for _, k := range []string{"api", "web"} {
		_, err := editor.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{CreateOnly: true, Endpoint: &adminv1.Endpoint{
			Key: k, Url: "https://other.example.com", Conditions: []string{"[STATUS] == 200"},
		}}))
		if code(err) != connect.CodeAlreadyExists {
			t.Errorf("create %s: %v, want already exists", k, err)
		}
	}

	// A delete without purge keeps the row, disabled: Get reports it and the
	// export omits it.
	if _, err := editor.DeleteEndpoint(ctx, connect.NewRequest(&adminv1.DeleteEndpointRequest{Key: "api"})); err != nil {
		t.Fatal(err)
	}
	got, err = editor.GetEndpoint(ctx, connect.NewRequest(&adminv1.GetEndpointRequest{Key: "api"}))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Msg.Deleted || got.Msg.Endpoint.Disabled || got.Msg.Source != adminv1.Source_SOURCE_API {
		t.Errorf("get deleted api = %v, want deleted (not disabled) and API-owned", got.Msg)
	}
	if _, err := editor.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Endpoint: &adminv1.Endpoint{
		Key: "api", Url: "https://api.example.com", Conditions: []string{"[STATUS] == 200"},
	}})); err != nil {
		t.Fatal(err)
	}
	got, err = editor.GetEndpoint(ctx, connect.NewRequest(&adminv1.GetEndpointRequest{Key: "api"}))
	if err != nil {
		t.Fatal(err)
	}
	if got.Msg.Deleted || got.Msg.Endpoint.Disabled {
		t.Errorf("get restored api = %v, want neither deleted nor disabled", got.Msg)
	}

	// Signing out revokes edit access along with the session.
	if err := sessions.Revoke(ctx, editorSession); err != nil {
		t.Fatal(err)
	}
	if _, err := editor.ListEndpoints(ctx, connect.NewRequest(&adminv1.ListEndpointsRequest{})); code(err) != connect.CodeUnauthenticated {
		t.Errorf("revoked session: %v, want unauthenticated", err)
	}
	// The API key still works alongside editors.
	keyed := adminv1connect.NewAdminServiceClient(http.DefaultClient, srv.URL, bearer(key))
	if _, err := keyed.ListEndpoints(ctx, connect.NewRequest(&adminv1.ListEndpointsRequest{})); err != nil {
		t.Errorf("API key: %v", err)
	}
}
