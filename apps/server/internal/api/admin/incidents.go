package admin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/argus/apps/server/ent/incident"
	"github.com/ArnoldVanN/argus/apps/server/ent/site"
	"github.com/ArnoldVanN/argus/apps/server/ent/statusupdate"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/status"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/incidents"
	adminv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1/adminv1connect"
	commonv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/common/v1"
)

type IncidentService struct{ *Service }

var _ adminv1connect.IncidentServiceHandler = IncidentService{}

const (
	maxTitle   = 200
	maxMessage = 10000
	// How far ahead of this replica's clock a time counts as now, for
	// clients whose clocks run a little fast.
	clockSkew = time.Minute
)

func errNoIncident(id int64) error {
	return connect.NewError(connect.CodeNotFound, fmt.Errorf("no incident %d", id))
}

func (s IncidentService) ListIncidents(ctx context.Context, req *connect.Request[adminv1.ListIncidentsRequest]) (*connect.Response[adminv1.ListIncidentsResponse], error) {
	q := s.DB.Ent.Incident.Query()
	if req.Msg.Site != "" {
		q = q.Where(incident.Site(req.Msg.Site))
	}
	if req.Msg.OpenOnly {
		// Scheduled announcements are listed too, so editors see them
		// before they start.
		now := time.Now()
		q = q.Where(incident.ResolvedAtIsNil(), incident.Or(incident.EndsAtIsNil(), incident.EndsAtGT(now)))
	}
	if req.Msg.PageToken != "" {
		after, err := incidents.After(req.Msg.PageToken)
		if err != nil {
			return nil, invalid([]error{err})
		}
		q = q.Where(after)
	}
	size := incidents.PageSize(req.Msg.PageSize)
	rows, err := incidents.Newest(q).WithUpdates(incidents.WithUpdates).Limit(size + 1).All(ctx)
	if err != nil {
		return nil, err
	}
	resp := &adminv1.ListIncidentsResponse{}
	if len(rows) > size {
		rows = rows[:size]
		resp.NextPageToken = incidents.Token(rows[size-1])
	}
	for _, r := range rows {
		resp.Incidents = append(resp.Incidents, incidentToProto(r))
	}
	return connect.NewResponse(resp), nil
}

func (s IncidentService) GetIncident(ctx context.Context, req *connect.Request[adminv1.GetIncidentRequest]) (*connect.Response[adminv1.GetIncidentResponse], error) {
	in, err := s.load(ctx, s.DB.Ent, int(req.Msg.Id))
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.GetIncidentResponse{Incident: incidentToProto(in)}), nil
}

func (s IncidentService) CreateIncident(ctx context.Context, req *connect.Request[adminv1.CreateIncidentRequest]) (*connect.Response[adminv1.CreateIncidentResponse], error) {
	m := req.Msg
	now := time.Now()
	var errs []error
	var kind incident.Kind
	switch m.Kind {
	case commonv1.IncidentKind_INCIDENT_KIND_INCIDENT:
		kind = incident.KindIncident
	case commonv1.IncidentKind_INCIDENT_KIND_ANNOUNCEMENT:
		kind = incident.KindAnnouncement
	default:
		errs = append(errs, errors.New("kind: incident or announcement is required"))
	}
	status := incidents.StatusFromProto(m.Status)
	switch {
	case kind == incident.KindIncident && status == "":
		errs = append(errs, errors.New("status is required for an incident"))
	case kind == incident.KindAnnouncement && status != "":
		errs = append(errs, errors.New("status: an announcement starts without a status"))
	}
	title, message := strings.TrimSpace(m.Title), strings.TrimSpace(m.Message)
	errs = append(errs, checkTitle(title)...)
	errs = append(errs, checkMessage(message)...)
	started := now
	if m.StartedAt != nil {
		started = m.StartedAt.AsTime()
		if kind == incident.KindIncident && started.After(now.Add(clockSkew)) {
			errs = append(errs, errors.New("started_at: an incident can't start in the future. Only an announcement can be scheduled"))
		}
	}
	ends, err := endsAt(kind, started, m.EndsAt)
	if err != nil {
		errs = append(errs, err)
	}
	if m.Site == "" {
		errs = append(errs, errors.New("site is required"))
	} else if ok, err := s.DB.Ent.Site.Query().Where(site.Key(m.Site)).Exist(ctx); err != nil {
		return nil, err
	} else if !ok {
		errs = append(errs, fmt.Errorf("site: no site %q", m.Site))
	}
	if len(errs) > 0 {
		return nil, invalid(errs)
	}
	refs, err := s.affected(ctx, m.Site, m.EndpointKeys, nil)
	if err != nil {
		return nil, err
	}
	// A scheduled announcement's first update is posted now, so updates
	// posted before it starts, such as one that ends it, come after it.
	posted := started
	if posted.After(now) {
		posted = now
	}

	var id int
	queued := false
	err = s.tx(ctx, func(tx *ent.Tx) error {
		in, err := tx.Incident.Create().
			SetSite(m.Site).
			SetKind(kind).
			SetTitle(title).
			SetEndpoints(refs).
			SetStatus(status).
			SetStartedAt(started).
			SetNillableEndsAt(ends).
			Save(ctx)
		if err != nil {
			return err
		}
		id = in.ID
		u, err := tx.StatusUpdate.Create().SetIncidentID(in.ID).SetStatus(status).SetMessage(message).SetPostedAt(posted).Save(ctx)
		if err != nil {
			return err
		}
		if err := incidents.Sync(ctx, tx, in.ID); err != nil {
			return err
		}
		if m.Silent {
			return nil
		}
		// A scheduled announcement's email is sent when it starts, when its
		// page is shown.
		queued, err = s.queueUpdate(ctx, tx, in.ID, u.ID, later(started, now))
		return err
	})
	if err != nil {
		return nil, err
	}
	s.wake(queued)
	in, err := s.load(ctx, s.DB.Ent, id)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.CreateIncidentResponse{Incident: incidentToProto(in)}), nil
}

func (s IncidentService) EditIncident(ctx context.Context, req *connect.Request[adminv1.EditIncidentRequest]) (*connect.Response[adminv1.EditIncidentResponse], error) {
	m := req.Msg
	var out *ent.Incident
	err := s.tx(ctx, func(tx *ent.Tx) error {
		cur, err := s.lockAndLoad(ctx, tx, int(m.Id))
		if err != nil {
			return err
		}
		title := strings.TrimSpace(m.Title)
		errs := checkTitle(title)
		started := cur.StartedAt
		if m.StartedAt != nil {
			started = m.StartedAt.AsTime()
			errs = append(errs, checkStart(cur, started, time.Now())...)
		}
		ends, err := endsAt(cur.Kind, started, m.EndsAt)
		if err != nil {
			errs = append(errs, err)
		}
		if len(errs) > 0 {
			return invalid(errs)
		}
		refs, err := s.affected(ctx, cur.Site, m.EndpointKeys, cur.Endpoints)
		if err != nil {
			return err
		}
		up := tx.Incident.UpdateOneID(cur.ID).SetTitle(title).SetEndpoints(refs).SetStartedAt(started)
		if ends == nil {
			up.ClearEndsAt()
		} else {
			up.SetEndsAt(*ends)
		}
		if err := up.Exec(ctx); err != nil {
			return err
		}
		if !started.Equal(cur.StartedAt) {
			// Emails wait for a scheduled announcement to start.
			if _, err := tx.ExecContext(ctx, `
UPDATE subscriber_messages SET next_attempt_at = $2
WHERE attempts = 0
  AND status_update_id IN (SELECT id FROM status_updates WHERE incident_id = $1)`,
				cur.ID, later(started, time.Now())); err != nil {
				return fmt.Errorf("reschedule subscriber emails: %w", err)
			}
		}
		out, err = s.load(ctx, tx.Client(), cur.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.EditIncidentResponse{Incident: incidentToProto(out)}), nil
}

func (s IncidentService) DeleteIncident(ctx context.Context, req *connect.Request[adminv1.DeleteIncidentRequest]) (*connect.Response[adminv1.DeleteIncidentResponse], error) {
	if _, err := s.DB.Ent.Incident.Delete().Where(incident.ID(int(req.Msg.Id))).Exec(ctx); err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.DeleteIncidentResponse{}), nil
}

func (s IncidentService) PostStatusUpdate(ctx context.Context, req *connect.Request[adminv1.PostStatusUpdateRequest]) (*connect.Response[adminv1.PostStatusUpdateResponse], error) {
	m := req.Msg
	var out *ent.Incident
	var updateID int
	queued := false
	err := s.tx(ctx, func(tx *ent.Tx) error {
		cur, err := s.lockAndLoad(ctx, tx, int(m.IncidentId))
		if err != nil {
			return err
		}
		status, message := incidents.StatusFromProto(m.Status), strings.TrimSpace(m.Message)
		errs := checkUpdate(cur.Kind, status, message)
		posted, err := postedAt(m.PostedAt, time.Now())
		if err != nil {
			errs = append(errs, err)
		}
		// The incident takes the status of its latest update, so a new update
		// posted before that one would leave its status unchanged.
		if latest := cur.Edges.Updates; len(latest) > 0 && posted.Before(latest[0].PostedAt) {
			if m.PostedAt == nil {
				// The latest update's replica clock runs ahead of this one's.
				posted = latest[0].PostedAt
			} else {
				errs = append(errs, fmt.Errorf("posted_at can't be before the latest update, posted at %s. Edit the earlier updates to change the timeline",
					latest[0].PostedAt.UTC().Format(time.RFC3339)))
			}
		}
		if len(errs) > 0 {
			return invalid(errs)
		}
		u, err := tx.StatusUpdate.Create().SetIncidentID(cur.ID).SetStatus(status).SetMessage(message).SetPostedAt(posted).Save(ctx)
		if err != nil {
			return err
		}
		updateID = u.ID
		if err := incidents.Sync(ctx, tx, cur.ID); err != nil {
			return err
		}
		if !m.Silent {
			// An update to a scheduled announcement is sent when it starts,
			// after the first update.
			if queued, err = s.queueUpdate(ctx, tx, cur.ID, u.ID, later(cur.StartedAt, time.Now())); err != nil {
				return err
			}
		}
		out, err = s.load(ctx, tx.Client(), cur.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.wake(queued)
	resp := &adminv1.PostStatusUpdateResponse{Incident: incidentToProto(out)}
	for _, u := range resp.Incident.Updates {
		if u.Id == int64(updateID) {
			resp.Update = u
		}
	}
	return connect.NewResponse(resp), nil
}

func (s IncidentService) EditStatusUpdate(ctx context.Context, req *connect.Request[adminv1.EditStatusUpdateRequest]) (*connect.Response[adminv1.EditStatusUpdateResponse], error) {
	m := req.Msg
	var out *ent.Incident
	err := s.tx(ctx, func(tx *ent.Tx) error {
		u, cur, err := s.lockUpdate(ctx, tx, int(m.Id))
		if err != nil {
			return err
		}
		if u == nil {
			return connect.NewError(connect.CodeNotFound, fmt.Errorf("no status update %d", m.Id))
		}
		status, message := incidents.StatusFromProto(m.Status), strings.TrimSpace(m.Message)
		errs := checkUpdate(cur.Kind, status, message)
		posted := u.PostedAt
		if m.PostedAt != nil {
			if posted, err = postedAt(m.PostedAt, time.Now()); err != nil {
				errs = append(errs, err)
			} else if cur.Kind == incident.KindIncident && posted.Before(cur.StartedAt) {
				errs = append(errs, fmt.Errorf("posted_at can't be before the incident started, at %s", cur.StartedAt.UTC().Format(time.RFC3339)))
			}
		}
		if len(errs) > 0 {
			return invalid(errs)
		}
		if err := tx.StatusUpdate.UpdateOne(u).SetStatus(status).SetMessage(message).SetPostedAt(posted).Exec(ctx); err != nil {
			return err
		}
		if err := incidents.Sync(ctx, tx, cur.ID); err != nil {
			return err
		}
		out, err = s.load(ctx, tx.Client(), cur.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.EditStatusUpdateResponse{Incident: incidentToProto(out)}), nil
}

func (s IncidentService) DeleteStatusUpdate(ctx context.Context, req *connect.Request[adminv1.DeleteStatusUpdateRequest]) (*connect.Response[adminv1.DeleteStatusUpdateResponse], error) {
	var out *ent.Incident
	err := s.tx(ctx, func(tx *ent.Tx) error {
		u, _, err := s.lockUpdate(ctx, tx, int(req.Msg.Id))
		if err != nil || u == nil {
			return err
		}
		n, err := tx.StatusUpdate.Query().Where(statusupdate.IncidentID(u.IncidentID)).Count(ctx)
		if err != nil {
			return err
		}
		if n == 1 {
			return connect.NewError(connect.CodeFailedPrecondition, errors.New("this is the incident's only update. Delete the incident instead"))
		}
		if err := tx.StatusUpdate.DeleteOne(u).Exec(ctx); err != nil {
			return err
		}
		if err := incidents.Sync(ctx, tx, u.IncidentID); err != nil {
			return err
		}
		out, err = s.load(ctx, tx.Client(), u.IncidentID)
		return err
	})
	if err != nil {
		return nil, err
	}
	resp := &adminv1.DeleteStatusUpdateResponse{}
	if out != nil {
		resp.Incident = incidentToProto(out)
	}
	return connect.NewResponse(resp), nil
}

// queueUpdate queues an email of status update updateID to every confirmed
// subscriber of the incident's site, sent from at on. It queues none when
// the site takes no email subscribers, or its public page doesn't show the
// incident. It reports whether it queued any.
func (s IncidentService) queueUpdate(ctx context.Context, tx *ent.Tx, id, updateID int, at time.Time) (bool, error) {
	if s.Sites == nil {
		return false, nil
	}
	in, err := s.load(ctx, tx.Client(), id)
	if err != nil {
		return false, err
	}
	st, err := s.Sites.ByKey(ctx, in.Site)
	if err != nil || st == nil || !st.Subscribers.Email || st.Private {
		return false, err
	}
	if ok, err := status.PublicShows(ctx, s.DB, st, in); err != nil || !ok {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `
INSERT INTO subscriber_messages (subscriber_id, kind, status_update_id, attempts, next_attempt_at, last_error, created_at)
SELECT id, 'update', $1, 0, $2, '', now() FROM subscribers
WHERE site = $3 AND confirmed_at IS NOT NULL
ORDER BY confirmed_at, id
LIMIT NULLIF($4, 0)`, updateID, at, in.Site, st.Subscribers.Max)
	if err != nil {
		return false, fmt.Errorf("queue subscriber emails: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func (s *Service) wake(queued bool) {
	if queued && s.Wake != nil {
		s.Wake()
	}
}

// tx runs fn in a transaction, and rolls it back when fn fails.
func (s *Service) tx(ctx context.Context, fn func(*ent.Tx) error) error {
	tx, err := s.DB.Ent.Tx(ctx)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback() //nolint:errcheck
		return err
	}
	return tx.Commit()
}

// lockAndLoad takes the incident's row lock until tx ends, so changes to an
// incident and its updates apply one after another, and then loads it.
func (s IncidentService) lockAndLoad(ctx context.Context, tx *ent.Tx, id int) (*ent.Incident, error) {
	if _, err := tx.ExecContext(ctx, "SELECT 1 FROM incidents WHERE id = $1 FOR UPDATE", id); err != nil {
		return nil, err
	}
	return s.load(ctx, tx.Client(), id)
}

// lockUpdate locks the incident of status update id and loads both. The
// update is nil when it doesn't exist, or was deleted while waiting for the
// lock.
func (s IncidentService) lockUpdate(ctx context.Context, tx *ent.Tx, id int) (*ent.StatusUpdate, *ent.Incident, error) {
	u, err := tx.StatusUpdate.Get(ctx, id)
	if ent.IsNotFound(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	cur, err := s.lockAndLoad(ctx, tx, u.IncidentID)
	if err != nil {
		return nil, nil, err
	}
	u, err = tx.StatusUpdate.Get(ctx, id)
	if ent.IsNotFound(err) {
		return nil, nil, nil
	}
	return u, cur, err
}

func (s IncidentService) load(ctx context.Context, c *ent.Client, id int) (*ent.Incident, error) {
	in, err := c.Incident.Query().Where(incident.ID(id)).WithUpdates(incidents.WithUpdates).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, errNoIncident(int64(id))
	}
	return in, err
}

// affected returns the canonical refs of the endpoints an incident on site
// on names. They must exist, except those in stored, which the incident
// already names and may outlive. A bare key of a stored own ref names that
// ref, as GetIncident returns it, even once the endpoint is deleted.
func (s IncidentService) affected(ctx context.Context, on string, keys, stored []string) ([]string, error) {
	keys = slices.Clone(keys)
	for i, k := range keys {
		if own := config.Ref(on, k); on != "" && !strings.Contains(k, "/") && slices.Contains(stored, own) {
			keys[i] = own
		}
	}
	refs, errs := s.resolveRefs(ctx, config.KindEndpoint, on, "endpoint_keys", keys)
	if len(errs) > 0 {
		return nil, invalid(errs)
	}
	seen := make(map[string]bool, len(refs))
	out := refs[:0]
	for _, r := range refs {
		if seen[r] {
			continue
		}
		seen[r] = true
		if slices.Contains(stored, r) {
			out = append(out, r)
			continue
		}
		other, key := config.ParseRef(r)
		ok, err := s.DB.Ent.Endpoint.Query().Where(endpoint.Site(other), endpoint.Key(key)).Exist(ctx)
		if err != nil {
			return nil, err
		}
		if !ok {
			errs = append(errs, fmt.Errorf("endpoint_keys: no endpoint %q", config.Relative(on, r)))
		}
		out = append(out, r)
	}
	if len(errs) > 0 {
		return nil, invalid(errs)
	}
	return out, nil
}

func checkTitle(title string) []error {
	switch n := utf8.RuneCountInString(title); {
	case n == 0:
		return []error{errors.New("title is required")}
	case n > maxTitle:
		return []error{fmt.Errorf("title: at most %d characters", maxTitle)}
	}
	return nil
}

func checkMessage(message string) []error {
	switch n := utf8.RuneCountInString(message); {
	case n == 0:
		return []error{errors.New("message is required")}
	case n > maxMessage:
		return []error{fmt.Errorf("message: at most %d characters", maxMessage)}
	}
	return nil
}

// checkUpdate checks an update to an incident of kind.
func checkUpdate(kind incident.Kind, status, message string) []error {
	errs := checkMessage(message)
	switch {
	case kind == incident.KindIncident && status == "":
		errs = append(errs, errors.New("status is required for an incident's update"))
	case kind == incident.KindAnnouncement && status != "" && status != incidents.Resolved:
		errs = append(errs, errors.New("status: an announcement's update has no status, or resolved to end it"))
	}
	return errs
}

// checkStart checks a new start for the incident cur. It can't come after
// the incident was resolved or ended, and an incident's can't come after its
// first update. A scheduled announcement's first update is posted before it
// starts.
func checkStart(cur *ent.Incident, started, now time.Time) []error {
	var errs []error
	if cur.Kind == incident.KindIncident && started.After(now.Add(clockSkew)) {
		errs = append(errs, errors.New("started_at: an incident can't start in the future. Only an announcement can be scheduled"))
	}
	if cur.ResolvedAt != nil && started.After(*cur.ResolvedAt) {
		errs = append(errs, fmt.Errorf("started_at can't be after it was resolved, at %s", cur.ResolvedAt.UTC().Format(time.RFC3339)))
	}
	if ups := cur.Edges.Updates; cur.Kind == incident.KindIncident && len(ups) > 0 && started.After(ups[len(ups)-1].PostedAt) {
		errs = append(errs, fmt.Errorf("started_at can't be after its first update, posted at %s", ups[len(ups)-1].PostedAt.UTC().Format(time.RFC3339)))
	}
	return errs
}

// postedAt returns when an update is posted: at, or now when at is unset.
func postedAt(at *timestamppb.Timestamp, now time.Time) (time.Time, error) {
	if at == nil {
		return now, nil
	}
	t := at.AsTime()
	if t.After(now.Add(clockSkew)) {
		return t, errors.New("posted_at can't be in the future")
	}
	return t, nil
}

// endsAt checks an announcement's end. Incidents have none.
func endsAt(kind incident.Kind, started time.Time, ts *timestamppb.Timestamp) (*time.Time, error) {
	if ts == nil {
		return nil, nil
	}
	if kind != incident.KindAnnouncement {
		return nil, errors.New("ends_at: only an announcement has an end. Resolve an incident with a status update")
	}
	t := ts.AsTime()
	if !t.After(started) {
		return nil, errors.New("ends_at must be after started_at")
	}
	return &t, nil
}

func incidentToProto(in *ent.Incident) *adminv1.Incident {
	out := &adminv1.Incident{
		Id:           int64(in.ID),
		Site:         in.Site,
		Kind:         incidents.KindToProto(in.Kind),
		Title:        in.Title,
		Status:       incidents.StatusToProto(in.Status),
		StartedAt:    timestamppb.New(in.StartedAt),
		EndpointKeys: relative(in.Site, in.Endpoints),
		Updates:      incidents.Updates(in),
	}
	if in.ResolvedAt != nil {
		out.ResolvedAt = timestamppb.New(*in.ResolvedAt)
	}
	if in.EndsAt != nil {
		out.EndsAt = timestamppb.New(*in.EndsAt)
	}
	return out
}
