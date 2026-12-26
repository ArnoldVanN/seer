// Package status implements the status services that dashboards read. One
// Service type serves the public port, the private port and the admin API,
// and its access decides which dashboards are visible.
package status

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/dashboard"
	"github.com/ArnoldVanN/argus/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/argus/apps/server/ent/endpointstate"
	"github.com/ArnoldVanN/argus/apps/server/ent/result"
	"github.com/ArnoldVanN/argus/apps/server/ent/rollup"
	"github.com/ArnoldVanN/argus/apps/server/ent/schema"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/auth"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/maintenance"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/db"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/events"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/session"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/sites"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1/adminv1connect"
	commonv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/common/v1"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/private/v1/privatev1connect"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/public/v1/publicv1connect"
)

type Service struct {
	DB    *db.DB
	Bus   *events.Bus
	Sites *sites.Store
	// Open streams check their session again on refresh. Nil on the public
	// port, where no call carries a session.
	Sessions *session.Store
	// Created on first use when nil.
	Maintenance *maintenance.Cache
	// Called after queueing an email, so a worker on this replica sends it
	// before its next poll. Nil on an API-only replica.
	Wake   func()
	access access

	subscribeLimit *clientLimit

	once sync.Once
}

func (s *Service) windows(ctx context.Context) *maintenance.Set {
	s.once.Do(func() {
		if s.Maintenance == nil {
			s.Maintenance = maintenance.NewCache(s.DB.Ent)
		}
	})
	return s.Maintenance.Get(ctx)
}

// upcomingWithin is how far ahead dashboards list maintenance.
const upcomingWithin = 7 * 24 * time.Hour

func notices(site *sites.Site, set *maintenance.Set, eps []*ent.Endpoint, now time.Time) []*commonv1.MaintenanceNotice {
	refs := make([]string, len(eps))
	for i, e := range eps {
		refs[i] = endpointRef(e)
	}
	var out []*commonv1.MaintenanceNotice
	for _, o := range set.Upcoming(refs, now, upcomingWithin) {
		n := &commonv1.MaintenanceNotice{
			Key:         shown(site, config.Ref(o.Site, o.Key)),
			Title:       o.Title,
			Description: o.Description,
			Start:       timestamppb.New(o.Start),
		}
		for _, r := range o.Endpoints {
			n.EndpointKeys = append(n.EndpointKeys, shown(site, r))
		}
		if !o.End.IsZero() {
			n.End = timestamppb.New(o.End)
		}
		out = append(out, n)
	}
	return out
}

// access is who the service answers, which decides what it shows.
type access int

const (
	// Anyone, on the public port: public dashboards, and check errors only
	// as a category.
	publicAccess access = iota
	// Signed-in viewers on the private port: also the private dashboards
	// their groups allow.
	viewerAccess
	// Callers of the admin API: every dashboard of the site.
	adminAccess
)

var (
	_ publicv1connect.StatusServiceHandler         = (*Service)(nil)
	_ privatev1connect.PrivateStatusServiceHandler = (*Service)(nil)
	_ adminv1connect.AdminStatusServiceHandler     = (*Service)(nil)
)

func NewPublic(d *db.DB, bus *events.Bus, st *sites.Store) *Service {
	return &Service{DB: d, Bus: bus, Sites: st, subscribeLimit: newSubscribeLimit()}
}

func NewPrivate(d *db.DB, bus *events.Bus, st *sites.Store, sessions *session.Store) *Service {
	return &Service{DB: d, Bus: bus, Sites: st, Sessions: sessions, access: viewerAccess, subscribeLimit: newSubscribeLimit()}
}

// NewAdmin serves AdminStatusService. Its handler needs RequireSite.
func NewAdmin(d *db.DB, bus *events.Bus, st *sites.Store, sessions *session.Store) *Service {
	return &Service{DB: d, Bus: bus, Sites: st, Sessions: sessions, access: adminAccess, subscribeLimit: newSubscribeLimit()}
}

var errNotFound = connect.NewError(connect.CodeNotFound, errors.New("not found"))

// canView is the single place visibility is decided. A dashboard must be on
// the request's site, the caller must be allowed on the site if it's private,
// and then the dashboard must be public or allowed for the caller. Only the
// admin API sees the private dashboards of a public-only site.
func (s *Service) canView(ctx context.Context, site *sites.Site, d *ent.Dashboard) bool {
	if !slices.Contains(site.Dashboards, dashboardRef(d)) {
		return false
	}
	if site.Private && !s.allowed(ctx, site.AllowedGroups) {
		return false
	}
	if d.Visibility == dashboard.VisibilityPublic {
		return true
	}
	if site.PublicOnly && s.access != adminAccess {
		return false
	}
	return s.allowed(ctx, d.AllowedGroups)
}

// allowed reports whether the caller is the admin API, or a signed-in viewer
// in one of groups. Empty groups admits any signed-in viewer.
func (s *Service) allowed(ctx context.Context, groups []string) bool {
	switch s.access {
	case adminAccess:
		return true
	case publicAccess:
		return false
	}
	v, ok := auth.FromContext(ctx)
	if !ok {
		return false
	}
	if len(groups) == 0 {
		return true
	}
	for _, g := range v.Groups {
		if slices.Contains(groups, g) {
			return true
		}
	}
	return false
}

// visibleDashboards returns what the caller can see, in the site's order.
func (s *Service) visibleDashboards(ctx context.Context) ([]*ent.Dashboard, error) {
	site, err := s.siteFrom(ctx)
	if err != nil {
		return nil, err
	}
	order := site.Dashboards
	all, err := s.DB.Ent.Dashboard.Query().Where(dashboardsIn(order)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, d := range all {
		if s.canView(ctx, site, d) {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b *ent.Dashboard) int {
		return slices.Index(order, dashboardRef(a)) - slices.Index(order, dashboardRef(b))
	})
	return out, nil
}

// dashboard returns the dashboard ref names on the request's site.
func (s *Service) dashboard(ctx context.Context, ref string) (*ent.Dashboard, error) {
	site, err := s.siteFrom(ctx)
	if err != nil {
		return nil, err
	}
	refs := candidates(site, ref)
	ds, err := s.DB.Ent.Dashboard.Query().Where(dashboardsIn(refs)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range refs {
		for _, d := range ds {
			if dashboardRef(d) != r {
				continue
			}
			if !s.canView(ctx, site, d) {
				// Hidden dashboards look missing rather than forbidden.
				return nil, errNotFound
			}
			return d, nil
		}
	}
	return nil, errNotFound
}

// endpointsOf returns a dashboard's sections and its enabled endpoints by
// canonical ref. Disabled and unknown refs in its sections have no
// endpoint.
func (s *Service) endpointsOf(ctx context.Context, d *ent.Dashboard) ([]schema.Section, map[string]*ent.Endpoint, error) {
	q := s.DB.Ent.Endpoint.Query().Where(endpoint.Enabled(true))
	if d.TopLevelEndpoints {
		q = q.Where(endpoint.Site("")).Order(ent.Asc(endpoint.FieldName), ent.Asc(endpoint.FieldKey))
	} else {
		var refs []string
		for _, sec := range d.Sections {
			refs = append(refs, sec.Endpoints...)
		}
		q = q.Where(endpointsIn(refs))
	}
	eps, err := q.WithState().All(ctx)
	if err != nil {
		return nil, nil, err
	}
	sections := d.Sections
	if d.TopLevelEndpoints {
		sections = []schema.Section{{}}
		for _, e := range eps {
			sections[0].Endpoints = append(sections[0].Endpoints, endpointRef(e))
		}
	}
	byKey := make(map[string]*ent.Endpoint, len(eps))
	for _, e := range eps {
		byKey[endpointRef(e)] = e
	}
	return sections, byKey, nil
}

func (s *Service) ListDashboards(ctx context.Context, _ *connect.Request[commonv1.ListDashboardsRequest]) (*connect.Response[commonv1.ListDashboardsResponse], error) {
	site, err := s.siteFrom(ctx)
	if err != nil {
		return nil, err
	}
	ds, err := s.visibleDashboards(ctx)
	if err != nil {
		return nil, err
	}
	resp := &commonv1.ListDashboardsResponse{}
	for _, d := range ds {
		if d.Unlisted {
			continue
		}
		resp.Dashboards = append(resp.Dashboards, &commonv1.DashboardSummary{
			Key: shown(site, dashboardRef(d)), Title: d.Title, Visibility: visibility(d.Visibility),
		})
	}
	return connect.NewResponse(resp), nil
}

func (s *Service) GetDashboard(ctx context.Context, req *connect.Request[commonv1.GetDashboardRequest]) (*connect.Response[commonv1.GetDashboardResponse], error) {
	site, err := s.siteFrom(ctx)
	if err != nil {
		return nil, err
	}
	d, err := s.dashboard(ctx, req.Msg.Key)
	if err != nil {
		return nil, err
	}
	sections, byKey, err := s.endpointsOf(ctx, d)
	if err != nil {
		return nil, err
	}
	var eps []*ent.Endpoint
	for _, sec := range sections {
		for _, k := range sec.Endpoints {
			if e, ok := byKey[k]; ok {
				eps = append(eps, e)
			}
		}
	}
	out := &commonv1.Dashboard{
		Key:          shown(site, dashboardRef(d)),
		Title:        d.Title,
		Visibility:   visibility(d.Visibility),
		Description:  d.Description,
		CustomCss:    d.CustomCSS,
		HistoryRange: req.Msg.HistoryRange,
	}
	if out.HistoryRange == commonv1.HistoryRange_HISTORY_RANGE_UNSPECIFIED {
		out.HistoryRange = historyRange(d.DefaultRange)
	}
	hist, err := s.history(ctx, eps, out.HistoryRange)
	if err != nil {
		return nil, err
	}
	set, now := s.windows(ctx), time.Now()
	out.Maintenance = notices(site, set, eps, now)
	if out.Incidents, err = s.openIncidents(ctx, site, onDashboard(d), now); err != nil {
		return nil, err
	}

	for _, sec := range sections {
		cur := &commonv1.Section{Title: sec.Title}
		for _, k := range sec.Endpoints {
			if e, ok := byKey[k]; ok {
				cur.Endpoints = append(cur.Endpoints, s.toEndpoint(site, e, hist[e.ID], set, now))
			}
		}
		// A section whose endpoints are all disabled or gone is left out.
		if len(cur.Endpoints) > 0 {
			out.Sections = append(out.Sections, cur)
		}
	}
	return connect.NewResponse(&commonv1.GetDashboardResponse{Dashboard: out}), nil
}

// shows reports whether a dashboard includes the endpoint.
func shows(d *ent.Dashboard, e *ent.Endpoint) bool {
	if d.TopLevelEndpoints {
		return e.Site == ""
	}
	for _, sec := range d.Sections {
		if slices.Contains(sec.Endpoints, endpointRef(e)) {
			return true
		}
	}
	return false
}

// visibleEndpoint finds the endpoint ref names on the request's site, if
// it's on at least one dashboard the caller can see. Endpoints have no
// visibility of their own.
func (s *Service) visibleEndpoint(ctx context.Context, site *sites.Site, ref string) (*ent.Endpoint, error) {
	refs := candidates(site, ref)
	eps, err := s.DB.Ent.Endpoint.Query().Where(endpointsIn(refs), endpoint.Enabled(true)).WithState().All(ctx)
	if err != nil {
		return nil, err
	}
	ds, err := s.visibleDashboards(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range refs {
		for _, e := range eps {
			if endpointRef(e) != r {
				continue
			}
			for _, d := range ds {
				if shows(d, e) {
					return e, nil
				}
			}
			return nil, errNotFound
		}
	}
	return nil, errNotFound
}

func (s *Service) GetEndpointHistory(ctx context.Context, req *connect.Request[commonv1.GetEndpointHistoryRequest]) (*connect.Response[commonv1.GetEndpointHistoryResponse], error) {
	site, err := s.siteFrom(ctx)
	if err != nil {
		return nil, err
	}
	e, err := s.visibleEndpoint(ctx, site, req.Msg.Key)
	if err != nil {
		return nil, err
	}
	hist, err := s.history(ctx, []*ent.Endpoint{e}, req.Msg.HistoryRange)
	if err != nil {
		return nil, err
	}
	recent, err := s.DB.Ent.Result.Query().
		Where(result.EndpointID(e.ID)).
		Order(ent.Desc(result.FieldCheckedAt)).
		Limit(50).
		All(ctx)
	if err != nil {
		return nil, err
	}
	set, now := s.windows(ctx), time.Now()
	resp := &commonv1.GetEndpointHistoryResponse{
		Endpoint:    s.toEndpoint(site, e, hist[e.ID], set, now),
		Maintenance: notices(site, set, []*ent.Endpoint{e}, now),
	}
	ref := endpointRef(e)
	if resp.Incidents, err = s.openIncidents(ctx, site, func(r string) bool { return r == ref }, now); err != nil {
		return nil, err
	}
	for _, r := range recent {
		resp.RecentResults = append(resp.RecentResults, &commonv1.Result{
			CheckedAt:      timestamppb.New(r.CheckedAt),
			Success:        r.Success,
			ResponseTimeMs: r.ResponseTimeMs,
			Error:          s.resultError(r.Error),
			Maintenance:    r.Maintenance,
		})
	}
	return connect.NewResponse(resp), nil
}

// resultError shows the public port only a category. Raw errors can carry
// the target URL (and any token in its query), internal addresses and
// values from the response body.
func (s *Service) resultError(err string) string {
	if s.access != publicAccess || err == "" {
		return err
	}
	return publicError(err)
}

// publicErrors are matched in order against the lowercased error.
var publicErrors = []struct{ match, category string }{
	{"deadline exceeded", "timeout"},
	{"timeout", "timeout"},
	{"connection refused", "connection refused"},
	{"connection reset", "connection reset"},
	{"no such host", "DNS lookup failed"},
	{"no route to host", "host unreachable"},
	{"network is unreachable", "network unreachable"},
	{"x509:", "TLS certificate error"},
	{"tls:", "TLS error"},
	{"eof", "connection closed"},
}

func publicError(err string) string {
	lower := strings.ToLower(err)
	for _, e := range publicErrors {
		if strings.Contains(lower, e.match) {
			return e.category
		}
	}
	return "check failed"
}

func (s *Service) GetSiteConfig(ctx context.Context, _ *connect.Request[commonv1.GetSiteConfigRequest]) (*connect.Response[commonv1.GetSiteConfigResponse], error) {
	cur, err := s.siteFrom(ctx)
	if err != nil {
		return nil, err
	}
	hasPrivate, err := s.DB.Ent.Dashboard.Query().
		Where(dashboardsIn(cur.Dashboards), dashboard.VisibilityEQ(dashboard.VisibilityPrivate)).
		Exist(ctx)
	if err != nil {
		return nil, err
	}
	ui := cur.UI
	site := &commonv1.SiteConfig{
		Key:         cur.Key,
		Private:     cur.Private,
		HasPrivate:  hasPrivate && !cur.PublicOnly,
		PublicOnly:  cur.PublicOnly,
		Title:       ui.Title,
		Description: ui.Description,
		LogoUrl:     ui.Logo,
		LogoDarkUrl: ui.LogoDark,
		HomeUrl:     ui.HomeURL,
		FaviconUrl:  ui.Favicon,
		CustomCss:   ui.CustomCSS,
		Footer:      ui.Footer,
		FooterLinks: links(ui.FooterLinks),
		// Unset and false both keep the credit.
		HidePoweredBy:    ui.HidePoweredBy != nil && *ui.HidePoweredBy,
		EmailSubscribers: cur.Subscribers.Email && !cur.Private,
	}
	return connect.NewResponse(&commonv1.GetSiteConfigResponse{Site: site}), nil
}

const heartbeatEvery = 15 * time.Second

// A var so tests can shorten it.
var refreshKeysEvery = 30 * time.Second

func (s *Service) WatchStatus(ctx context.Context, req *connect.Request[commonv1.WatchStatusRequest], stream *connect.ServerStream[commonv1.StatusEvent]) error {
	site, err := s.siteFrom(ctx)
	if err != nil {
		return err
	}
	keysOf := func() (map[string]bool, error) {
		d, err := s.dashboard(ctx, req.Msg.DashboardKey)
		if err != nil {
			return nil, err
		}
		_, byKey, err := s.endpointsOf(ctx, d)
		if err != nil {
			return nil, err
		}
		keys := make(map[string]bool, len(byKey))
		for k := range byKey {
			keys[k] = true
		}
		return keys, nil
	}
	keys, err := keysOf()
	if err != nil {
		return err
	}

	updates, unsubscribe := s.Bus.Subscribe()
	defer unsubscribe()

	heartbeat := time.NewTicker(heartbeatEvery)
	defer heartbeat.Stop()
	refresh := time.NewTicker(refreshKeysEvery)
	defer refresh.Stop()

	// Send a heartbeat right away so clients and proxies see the stream open.
	if err := stream.Send(heartbeatEvent()); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-heartbeat.C:
			if err := stream.Send(heartbeatEvent()); err != nil {
				return err
			}
		case <-refresh.C:
			// Picks up config changes, and ends the stream if the session
			// ended, the dashboard was removed or the caller lost access.
			if err := s.sessionActive(ctx); err != nil {
				return err
			}
			if keys, err = keysOf(); err != nil {
				return err
			}
		case u := <-updates:
			if !keys[u.Key] {
				continue
			}
			if err := stream.Send(&commonv1.StatusEvent{Event: &commonv1.StatusEvent_EndpointUpdate{
				EndpointUpdate: &commonv1.EndpointUpdate{
					Key:            shown(site, u.Key),
					Status:         status(u.Status),
					CheckedAt:      timestamppb.New(u.CheckedAt),
					ResponseTimeMs: u.ResponseTimeMs,
					Success:        u.Success,
				},
			}}); err != nil {
				return err
			}
		}
	}
}

// sessionActive checks a viewer's session again: the interceptor only checks
// it when a stream opens. Admin streams opened with a web app session token
// carry a viewer too, while admin API keys carry none.
func (s *Service) sessionActive(ctx context.Context) error {
	v, ok := auth.FromContext(ctx)
	if !ok || v.SessionID == "" {
		return nil
	}
	_, err := s.Sessions.Active(ctx, v.SessionID)
	if errors.Is(err, session.ErrInvalid) {
		return connect.NewError(connect.CodeUnauthenticated, err)
	}
	return err
}

func heartbeatEvent() *commonv1.StatusEvent {
	return &commonv1.StatusEvent{Event: &commonv1.StatusEvent_Heartbeat{
		Heartbeat: &commonv1.Heartbeat{At: timestamppb.Now()},
	}}
}

// window is one history range: buckets of stride, each summed from the
// rollup rows of resolution inside it. Strides are chosen so every range has
// roughly the same number of bars.
type window struct {
	resolution rollup.Resolution
	stride     time.Duration
	buckets    int
}

// historyRange maps a config range (one of config.Ranges) to the API enum.
func historyRange(r string) commonv1.HistoryRange {
	switch r {
	case "24h":
		return commonv1.HistoryRange_HISTORY_RANGE_24H
	case "7d":
		return commonv1.HistoryRange_HISTORY_RANGE_7D
	case "30d":
		return commonv1.HistoryRange_HISTORY_RANGE_30D
	case "1y":
		return commonv1.HistoryRange_HISTORY_RANGE_1Y
	default:
		return commonv1.HistoryRange_HISTORY_RANGE_90D
	}
}

func windowFor(r commonv1.HistoryRange) window {
	switch r {
	case commonv1.HistoryRange_HISTORY_RANGE_24H:
		return window{rollup.Resolution5m, 10 * time.Minute, 144}
	case commonv1.HistoryRange_HISTORY_RANGE_7D:
		return window{rollup.Resolution1h, time.Hour, 168}
	case commonv1.HistoryRange_HISTORY_RANGE_30D:
		return window{rollup.Resolution1h, 4 * time.Hour, 180}
	case commonv1.HistoryRange_HISTORY_RANGE_1Y:
		return window{rollup.Resolution1d, 48 * time.Hour, 183}
	default:
		return window{rollup.Resolution1h, 12 * time.Hour, 180}
	}
}

// historyQuery sums the rollup rows inside each bucket, so the API reads one
// row per bar however fine the source resolution is.
const historyQuery = `
SELECT endpoint_id, floor(extract(epoch FROM bucket - $1) / $2)::int AS i,
       sum(checks), sum(successes), sum(maintenance), sum(rt_sum_ms),
       coalesce(min(rt_min_ms) FILTER (WHERE successes > 0), 0), max(rt_max_ms)
FROM rollups
WHERE endpoint_id = ANY($3) AND resolution = $4 AND bucket >= $1 AND (checks > 0 OR maintenance > 0)
GROUP BY endpoint_id, i`

// history returns a fixed-length bucket series per endpoint ID, oldest first,
// with empty buckets where there was no data. It only reads rollups.
func (s *Service) history(ctx context.Context, eps []*ent.Endpoint, r commonv1.HistoryRange) (map[int][]*commonv1.HistoryBucket, error) {
	w := windowFor(r)
	// Truncate is relative to the zero time, which lines up with UTC
	// hours and days, so each bucket holds whole rollup rows.
	first := time.Now().UTC().Truncate(w.stride).Add(-time.Duration(w.buckets-1) * w.stride)

	ids := make([]int, len(eps))
	out := make(map[int][]*commonv1.HistoryBucket, len(eps))
	for i, e := range eps {
		ids[i] = e.ID
		series := make([]*commonv1.HistoryBucket, w.buckets)
		for j := range series {
			series[j] = &commonv1.HistoryBucket{Start: timestamppb.New(first.Add(time.Duration(j) * w.stride))}
		}
		out[e.ID] = series
	}

	rows, err := s.DB.SQL.QueryContext(ctx, historyQuery, first, w.stride.Seconds(), ids, string(w.resolution))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, i int
		var b commonv1.HistoryBucket
		var rtSum int64
		if err := rows.Scan(&id, &i, &b.Checks, &b.Successes, &b.Maintenance, &rtSum, &b.MinResponseTimeMs, &b.MaxResponseTimeMs); err != nil {
			return nil, err
		}
		if i < 0 || i >= w.buckets {
			continue
		}
		dst := out[id][i]
		dst.Checks, dst.Successes, dst.Maintenance = b.Checks, b.Successes, b.Maintenance
		// Response times cover successful checks only (see jobs.Rollup).
		if b.Successes > 0 {
			dst.AvgResponseTimeMs = float64(rtSum) / float64(b.Successes)
		}
		dst.MinResponseTimeMs, dst.MaxResponseTimeMs = b.MinResponseTimeMs, b.MaxResponseTimeMs
	}
	return out, rows.Err()
}

func (s *Service) toEndpoint(site *sites.Site, e *ent.Endpoint, hist []*commonv1.HistoryBucket, set *maintenance.Set, now time.Time) *commonv1.Endpoint {
	out := &commonv1.Endpoint{
		Key:     shown(site, endpointRef(e)),
		Name:    e.Name,
		Status:  commonv1.Status_STATUS_UNKNOWN,
		History: hist,
	}
	// Display-only fields live in the stored spec.
	var spec struct {
		Description string        `json:"description"`
		Links       []config.Link `json:"links"`
	}
	if err := json.Unmarshal(e.Spec, &spec); err == nil {
		out.Description = spec.Description
		out.Links = links(spec.Links)
	}
	if st := e.Edges.State; st != nil {
		out.Status = status(string(st.Status))
		out.LastResponseTimeMs = st.LastResponseTimeMs
		if st.LastCheckedAt != nil {
			out.LastCheckedAt = timestamppb.New(*st.LastCheckedAt)
		}
	}
	switch {
	case e.Paused:
		out.Status = commonv1.Status_STATUS_PAUSED
	case set.Active(endpointRef(e), now):
		out.Status = commonv1.Status_STATUS_MAINTENANCE
	}
	var checks, ok int64
	for _, b := range hist {
		checks += b.Checks
		ok += b.Successes
	}
	if checks > 0 {
		out.Uptime = float64(ok) / float64(checks)
	}
	return out
}

func links(ls []config.Link) []*commonv1.Link {
	out := make([]*commonv1.Link, len(ls))
	for i, l := range ls {
		out[i] = &commonv1.Link{Name: l.Name, Url: l.URL}
	}
	return out
}

func status(s string) commonv1.Status {
	switch s {
	case string(endpointstate.StatusUp):
		return commonv1.Status_STATUS_UP
	case string(endpointstate.StatusDown):
		return commonv1.Status_STATUS_DOWN
	case "maintenance":
		return commonv1.Status_STATUS_MAINTENANCE
	default:
		return commonv1.Status_STATUS_UNKNOWN
	}
}

func visibility(v dashboard.Visibility) commonv1.Visibility {
	if v == dashboard.VisibilityPrivate {
		return commonv1.Visibility_VISIBILITY_PRIVATE
	}
	return commonv1.Visibility_VISIBILITY_PUBLIC
}
