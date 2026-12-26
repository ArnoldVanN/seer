package status

import (
	"context"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/argus/apps/server/ent/incident"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/db"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/incidents"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/sites"
	commonv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/common/v1"
)

// audience is what decides which incidents the caller sees: the endpoints
// on the dashboards they can view, by canonical ref, with their names.
type audience struct {
	site *sites.Site
	// False when the caller can't see the site at all.
	allowed bool
	// Whether the caller can view any of the site's dashboards, and all of
	// them.
	any, all bool
	names    map[string]string
	enabled  map[string]bool
	// Whether the endpoints of the incidents to view still exist, filled by
	// load for those the caller can't see.
	exists map[string]bool
}

func (s *Service) audience(ctx context.Context, site *sites.Site) (*audience, error) {
	a := &audience{site: site, names: map[string]string{}, enabled: map[string]bool{}, exists: map[string]bool{}}
	if site.Private && !s.allowed(ctx, site.AllowedGroups) {
		return a, nil
	}
	a.allowed = true
	all, err := s.DB.Ent.Dashboard.Query().Where(dashboardsIn(site.Dashboards)).All(ctx)
	if err != nil {
		return nil, err
	}
	var ds []*ent.Dashboard
	for _, d := range all {
		if s.canView(ctx, site, d) {
			ds = append(ds, d)
		}
	}
	a.any, a.all = len(ds) > 0, len(ds) == len(all)
	var refs []string
	topLevel := false
	for _, d := range ds {
		topLevel = topLevel || d.TopLevelEndpoints
		for _, sec := range d.Sections {
			refs = append(refs, sec.Endpoints...)
		}
	}
	match := endpointsIn(refs)
	if topLevel {
		match = endpoint.Or(match, endpoint.Site(""))
	}
	// Disabled endpoints count too, so pausing one for a while doesn't hide
	// its incidents.
	eps, err := s.DB.Ent.Endpoint.Query().Where(match).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, e := range eps {
		a.names[endpointRef(e)] = e.Name
		a.enabled[endpointRef(e)] = e.Enabled
	}
	return a, nil
}

// load looks up which endpoints of the incidents that the caller can't see
// still exist, for view.
func (s *Service) load(ctx context.Context, a *audience, rows []*ent.Incident) error {
	var refs []string
	for _, r := range rows {
		for _, ref := range r.Endpoints {
			if _, ok := a.names[ref]; !ok {
				refs = append(refs, ref)
			}
		}
	}
	if len(refs) == 0 {
		return nil
	}
	eps, err := s.DB.Ent.Endpoint.Query().Where(endpointsIn(refs)).All(ctx)
	if err != nil {
		return err
	}
	for _, e := range eps {
		a.exists[endpointRef(e)] = true
	}
	return nil
}

// view returns the incident as the caller may see it, or nil when they
// can't: the site is hidden from them, or every endpoint it affects that
// still exists is. An incident that names no endpoints is for the whole site,
// so it takes a dashboard of the site the caller can view. When none of its
// endpoints exist anymore, it can't tell which dashboards they were on, so
// only callers who can view every dashboard of the site see it.
func (a *audience) view(in *ent.Incident) *commonv1.Incident {
	if !a.allowed || in.Site != a.site.Key {
		return nil
	}
	out := &commonv1.Incident{
		Id:        int64(in.ID),
		Kind:      incidents.KindToProto(in.Kind),
		Title:     in.Title,
		Status:    incidents.StatusToProto(in.Status),
		StartedAt: timestamppb.New(in.StartedAt),
		Updates:   incidents.Updates(in),
	}
	hidden := false
	for _, r := range in.Endpoints {
		if name, ok := a.names[r]; ok {
			out.Endpoints = append(out.Endpoints, &commonv1.AffectedEndpoint{Key: shown(a.site, r), Name: name, Enabled: a.enabled[r]})
		} else if a.exists[r] {
			hidden = true
		}
	}
	switch {
	case len(in.Endpoints) == 0 && !a.any:
		return nil
	case len(in.Endpoints) > 0 && len(out.Endpoints) == 0 && (hidden || !a.all):
		return nil
	}
	if in.ResolvedAt != nil {
		out.ResolvedAt = timestamppb.New(*in.ResolvedAt)
	}
	if in.EndsAt != nil {
		out.EndsAt = timestamppb.New(*in.EndsAt)
	}
	return out
}

// openIncidents returns the site's open incidents the caller can see that
// affect an endpoint on the page, or no endpoints at all, newest first.
// Disabled endpoints count as on the page, so disabling one while it's being
// fixed doesn't hide its incidents.
func (s *Service) openIncidents(ctx context.Context, site *sites.Site, on func(ref string) bool, now time.Time) ([]*commonv1.Incident, error) {
	rows, err := incidents.Newest(s.DB.Ent.Incident.Query().Where(incident.Site(site.Key), incidents.Open(now))).
		WithUpdates(incidents.WithUpdates).All(ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	a, err := s.audience(ctx, site)
	if err != nil {
		return nil, err
	}
	if err := s.load(ctx, a, rows); err != nil {
		return nil, err
	}
	var out []*commonv1.Incident
	for _, r := range rows {
		affects := len(r.Endpoints) == 0
		for _, ref := range r.Endpoints {
			affects = affects || on(ref)
		}
		if v := a.view(r); v != nil && affects {
			out = append(out, v)
		}
	}
	return out, nil
}

// maxReads bounds the reads of one ListIncidents call, however many
// incidents the caller can't see.
const maxReads = 5

func (s *Service) ListIncidents(ctx context.Context, req *connect.Request[commonv1.ListIncidentsRequest]) (*connect.Response[commonv1.ListIncidentsResponse], error) {
	site, err := s.siteFrom(ctx)
	if err != nil {
		return nil, err
	}
	a, err := s.audience(ctx, site)
	if err != nil {
		return nil, err
	}
	resp := &commonv1.ListIncidentsResponse{}
	if !a.allowed {
		return connect.NewResponse(resp), nil
	}
	q := s.DB.Ent.Incident.Query().Where(incident.Site(site.Key), incident.StartedAtLTE(time.Now()))
	if req.Msg.PageToken != "" {
		after, err := incidents.After(req.Msg.PageToken)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		q = q.Where(after)
	}
	size := incidents.PageSize(req.Msg.PageSize)
	// Incidents the caller can't see are skipped, so a page may take more
	// than one read to fill. After maxReads the page ends early, with a
	// token that continues after the last incident read.
	var last *ent.Incident
	batch := size + 1
	for reads := 1; ; reads++ {
		rows, err := incidents.Newest(q.Clone()).WithUpdates(incidents.WithUpdates).Limit(batch).All(ctx)
		if err != nil {
			return nil, err
		}
		if err := s.load(ctx, a, rows); err != nil {
			return nil, err
		}
		for _, r := range rows {
			v := a.view(r)
			if v == nil {
				continue
			}
			if len(resp.Incidents) == size {
				resp.NextPageToken = incidents.Token(last)
				return connect.NewResponse(resp), nil
			}
			resp.Incidents = append(resp.Incidents, v)
			last = r
		}
		if len(rows) < batch {
			return connect.NewResponse(resp), nil
		}
		end := rows[len(rows)-1]
		if reads == maxReads {
			resp.NextPageToken = incidents.Token(end)
			return connect.NewResponse(resp), nil
		}
		after, _ := incidents.After(incidents.Token(end))
		q = q.Where(after)
	}
}

func (s *Service) GetIncident(ctx context.Context, req *connect.Request[commonv1.GetIncidentRequest]) (*connect.Response[commonv1.GetIncidentResponse], error) {
	site, err := s.siteFrom(ctx)
	if err != nil {
		return nil, err
	}
	in, err := s.DB.Ent.Incident.Query().
		Where(incident.ID(int(req.Msg.Id)), incident.Site(site.Key), incident.StartedAtLTE(time.Now())).
		WithUpdates(incidents.WithUpdates).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	a, err := s.audience(ctx, site)
	if err != nil {
		return nil, err
	}
	if err := s.load(ctx, a, []*ent.Incident{in}); err != nil {
		return nil, err
	}
	v := a.view(in)
	if v == nil {
		return nil, errNotFound
	}
	return connect.NewResponse(&commonv1.GetIncidentResponse{Incident: v}), nil
}

// onDashboard reports whether a canonical endpoint ref is on the dashboard,
// enabled or not.
func onDashboard(d *ent.Dashboard) func(ref string) bool {
	if d.TopLevelEndpoints {
		return func(ref string) bool {
			site, _ := config.ParseRef(ref)
			return site == ""
		}
	}
	refs := map[string]bool{}
	for _, sec := range d.Sections {
		for _, r := range sec.Endpoints {
			refs[r] = true
		}
	}
	return func(ref string) bool { return refs[ref] }
}

// PublicShows reports whether the public status page of site shows inc to
// visitors who aren't signed in, the audience of the site's subscribers.
func PublicShows(ctx context.Context, d *db.DB, site *sites.Site, inc *ent.Incident) (bool, error) {
	pub := &Service{DB: d}
	a, err := pub.audience(ctx, site)
	if err != nil {
		return false, err
	}
	if err := pub.load(ctx, a, []*ent.Incident{inc}); err != nil {
		return false, err
	}
	return a.view(inc) != nil, nil
}
