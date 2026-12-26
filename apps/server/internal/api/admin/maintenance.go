package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	"entgo.io/ent/dialect/sql"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/maintenancewindow"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/gitops"
	adminv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1"
)

func (s *Service) PutMaintenanceWindow(ctx context.Context, req *connect.Request[adminv1.PutMaintenanceWindowRequest]) (*connect.Response[adminv1.PutMaintenanceWindowResponse], error) {
	in := req.Msg.GetWindow()
	if in == nil {
		return nil, invalid([]error{errors.New("window is required")})
	}
	m, errs := maintenanceFromProto(in)
	if len(errs) == 0 {
		errs = m.Validate("window")
	}
	if m.Site != "" && !config.ValidKey(m.Site) {
		errs = append(errs, fmt.Errorf("site: invalid key %q", m.Site))
	}
	for _, k := range m.Endpoints {
		if !config.ValidRef(k) {
			errs = append(errs, fmt.Errorf("endpoint_keys: invalid endpoint %q: use a key, or site/key for another site's", k))
		}
	}
	if len(errs) > 0 {
		return nil, invalid(errs)
	}
	ref := config.Ref(m.Site, m.Key)
	if req.Msg.Propose {
		repo, err := s.repoFor(ctx, config.KindMaintenance, ref, m.Site)
		if err != nil {
			return nil, err
		}
		pr, err := s.propose(ctx, repo, config.KindMaintenance, ref, req.Msg.CreateOnly, gitops.PutMaintenance(m))
		if err != nil {
			return nil, err
		}
		return connect.NewResponse(&adminv1.PutMaintenanceWindowResponse{Window: maintenanceToProto(m), ProposedIn: pr}), nil
	}
	if err := s.checkReserved(ctx, config.KindMaintenance, m.Site, m.Key); err != nil {
		return nil, err
	}
	if m.Endpoints, errs = s.resolveRefs(ctx, config.KindEndpoint, m.Site, "endpoint_keys", m.Endpoints); len(errs) > 0 {
		return nil, invalid(errs)
	}
	spec, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	create := s.DB.Ent.MaintenanceWindow.Create().
		SetKey(m.Key).
		SetSpec(spec).
		SetSite(m.Site).
		SetSource(maintenancewindow.SourceAPI)
	if req.Msg.CreateOnly {
		err = created(create.Exec(ctx), "a maintenance window", ref)
	} else {
		err = guarded(create.OnConflict(sql.ConflictColumns(maintenancewindow.FieldSite, maintenancewindow.FieldKey), sql.ResolveWithNewValues(), onlyAPI(maintenancewindow.FieldSource)).Exec(ctx), "maintenance window", ref)
	}
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.PutMaintenanceWindowResponse{Window: maintenanceToProto(m)}), nil
}

func (s *Service) DeleteMaintenanceWindow(ctx context.Context, req *connect.Request[adminv1.DeleteMaintenanceWindowRequest]) (*connect.Response[adminv1.DeleteMaintenanceWindowResponse], error) {
	on, key := req.Msg.Site, req.Msg.Key
	ref := config.Ref(on, key)
	if req.Msg.Propose {
		if pr, ok, err := s.proposeDelete(ctx, config.KindMaintenance, ref); err != nil || ok {
			return connect.NewResponse(&adminv1.DeleteMaintenanceWindowResponse{ProposedIn: pr}), err
		}
	}
	n, err := s.DB.Ent.MaintenanceWindow.Delete().
		Where(maintenancewindow.Site(on), maintenancewindow.Key(key), maintenancewindow.SourceEQ(maintenancewindow.SourceAPI)).
		Exec(ctx)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		if err := s.checkNotConfig(ctx, s.DB.Ent.MaintenanceWindow.Query().Where(maintenancewindow.Site(on), maintenancewindow.Key(key)).Exist, "maintenance window", ref); err != nil {
			return nil, err
		}
	}
	return connect.NewResponse(&adminv1.DeleteMaintenanceWindowResponse{}), nil
}

func (s *Service) ListMaintenanceWindows(ctx context.Context, _ *connect.Request[adminv1.ListMaintenanceWindowsRequest]) (*connect.Response[adminv1.ListMaintenanceWindowsResponse], error) {
	rows, err := s.DB.Ent.MaintenanceWindow.Query().Order(ent.Asc(maintenancewindow.FieldKey)).All(ctx)
	if err != nil {
		return nil, err
	}
	repoOf, err := s.repoNames(ctx)
	if err != nil {
		return nil, err
	}
	resp := &adminv1.ListMaintenanceWindowsResponse{}
	for _, r := range rows {
		var m config.Maintenance
		if err := json.Unmarshal(r.Spec, &m); err != nil {
			return nil, fmt.Errorf("maintenance window %s: decode spec: %w", r.Key, err)
		}
		resp.Windows = append(resp.Windows, &adminv1.Item{Key: r.Key, Source: source(string(r.Source)),
			Repo: repoOf(r.Origin), Site: r.Site, Name: m.Title})
	}
	return connect.NewResponse(resp), nil
}

func (s *Service) GetMaintenanceWindow(ctx context.Context, req *connect.Request[adminv1.GetMaintenanceWindowRequest]) (*connect.Response[adminv1.GetMaintenanceWindowResponse], error) {
	ref := config.Ref(req.Msg.Site, req.Msg.Key)
	r, err := s.DB.Ent.MaintenanceWindow.Query().Where(maintenancewindow.Site(req.Msg.Site), maintenancewindow.Key(req.Msg.Key)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	}
	var origin string
	if r != nil {
		origin = r.Origin
	}
	has := func(d *gitops.Doc) bool { return d.MaintenanceWindow(ref) != nil }
	if repo, pr, doc := s.pending(ctx, r != nil, origin, has); doc != nil {
		if def := doc.MaintenanceWindow(ref); def != nil {
			return connect.NewResponse(&adminv1.GetMaintenanceWindowResponse{
				Window: maintenanceToProto(*def), Source: source("config"), Repo: repo.Config().Repo, ProposedIn: pr,
			}), nil
		}
	}
	if r == nil {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no maintenance window %q", ref))
	}
	var m config.Maintenance
	if err := json.Unmarshal(r.Spec, &m); err != nil {
		return nil, fmt.Errorf("maintenance window %s: decode spec: %w", r.Key, err)
	}
	m.Key, m.Site = r.Key, r.Site
	return connect.NewResponse(&adminv1.GetMaintenanceWindowResponse{
		Window: maintenanceToProto(m),
		Source: source(string(r.Source)),
		Repo:   s.repoOf(ctx, r.Origin),
	}), nil
}

func maintenanceFromProto(in *adminv1.MaintenanceWindow) (config.Maintenance, []error) {
	m := config.Maintenance{
		Key:         in.Key,
		Title:       strings.TrimSpace(in.Title),
		Description: strings.TrimSpace(in.Description),
		Endpoints:   in.EndpointKeys,
		Site:        in.Site,
	}
	switch sc := in.Schedule.(type) {
	case *adminv1.MaintenanceWindow_Once:
		if sc.Once.GetStart() == nil {
			return m, []error{errors.New("once.start is required")}
		}
		m.Start = sc.Once.Start.AsTime().UTC().Format(time.RFC3339)
		if sc.Once.End != nil {
			m.End = sc.Once.End.AsTime().UTC().Format(time.RFC3339)
		}
	case *adminv1.MaintenanceWindow_Weekly:
		m.Start = sc.Weekly.GetStart()
		m.Every = sc.Weekly.GetDays()
		if len(m.Every) == 0 {
			m.Every = []string{"daily"}
		}
		m.Duration = duration(sc.Weekly.GetDuration())
		m.Timezone = sc.Weekly.GetTimezone()
	default:
		return m, []error{errors.New("a schedule, once or weekly, is required")}
	}
	return m, nil
}

func maintenanceToProto(m config.Maintenance) *adminv1.MaintenanceWindow {
	out := &adminv1.MaintenanceWindow{
		Key:          m.Key,
		Title:        m.Title,
		Description:  m.Description,
		Site:         m.Site,
		EndpointKeys: relative(m.Site, m.Endpoints),
	}
	if len(m.Every) > 0 {
		days := m.Every
		if len(days) == 1 && strings.EqualFold(days[0], "daily") {
			days = nil
		}
		out.Schedule = &adminv1.MaintenanceWindow_Weekly{Weekly: &adminv1.WeeklySchedule{
			Days: days, Start: m.Start, Duration: durationpb.New(m.Duration.D()), Timezone: m.Timezone,
		}}
		return out
	}
	once := &adminv1.OnceSchedule{}
	if t, err := time.Parse(time.RFC3339, m.Start); err == nil {
		once.Start = timestamppb.New(t)
		// The config file may give a one-off window a duration instead of an end.
		if m.End == "" && m.Duration > 0 {
			once.End = timestamppb.New(t.Add(m.Duration.D()))
		}
	}
	if t, err := time.Parse(time.RFC3339, m.End); err == nil {
		once.End = timestamppb.New(t)
	}
	out.Schedule = &adminv1.MaintenanceWindow_Once{Once: once}
	return out
}
