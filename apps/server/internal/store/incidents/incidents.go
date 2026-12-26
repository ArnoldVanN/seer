// Package incidents holds what the admin and status APIs share about
// incidents: their statuses, which are open, paging and the status an
// incident takes from its updates.
package incidents

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/incident"
	"github.com/ArnoldVanN/argus/apps/server/ent/predicate"
	"github.com/ArnoldVanN/argus/apps/server/ent/statusupdate"
	commonv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/common/v1"
)

const (
	Investigating = "investigating"
	Identified    = "identified"
	Monitoring    = "monitoring"
	Resolved      = "resolved"
)

var statuses = map[string]commonv1.IncidentStatus{
	Investigating: commonv1.IncidentStatus_INCIDENT_STATUS_INVESTIGATING,
	Identified:    commonv1.IncidentStatus_INCIDENT_STATUS_IDENTIFIED,
	Monitoring:    commonv1.IncidentStatus_INCIDENT_STATUS_MONITORING,
	Resolved:      commonv1.IncidentStatus_INCIDENT_STATUS_RESOLVED,
}

func StatusToProto(s string) commonv1.IncidentStatus { return statuses[s] }

// StatusFromProto returns "" for the unspecified status.
func StatusFromProto(s commonv1.IncidentStatus) string {
	for k, v := range statuses {
		if v == s {
			return k
		}
	}
	return ""
}

func KindToProto(k incident.Kind) commonv1.IncidentKind {
	if k == incident.KindAnnouncement {
		return commonv1.IncidentKind_INCIDENT_KIND_ANNOUNCEMENT
	}
	return commonv1.IncidentKind_INCIDENT_KIND_INCIDENT
}

// Open matches incidents status pages show at now: started, not resolved,
// and for announcements, not past their end.
func Open(now time.Time) predicate.Incident {
	return incident.And(
		incident.StartedAtLTE(now),
		incident.ResolvedAtIsNil(),
		incident.Or(incident.EndsAtIsNil(), incident.EndsAtGT(now)),
	)
}

// Updates returns an incident's updates, newest first.
func Updates(in *ent.Incident) []*commonv1.StatusUpdate {
	out := make([]*commonv1.StatusUpdate, 0, len(in.Edges.Updates))
	for _, u := range in.Edges.Updates {
		out = append(out, &commonv1.StatusUpdate{
			Id:       int64(u.ID),
			Status:   StatusToProto(u.Status),
			Message:  u.Message,
			PostedAt: timestamppb.New(u.PostedAt),
		})
	}
	return out
}

// WithUpdates loads the updates in timeline order, newest first.
func WithUpdates(q *ent.StatusUpdateQuery) {
	q.Order(ent.Desc(statusupdate.FieldPostedAt), ent.Desc(statusupdate.FieldID))
}

// Newest orders a list of incidents for paging, newest first.
func Newest(q *ent.IncidentQuery) *ent.IncidentQuery {
	return q.Order(ent.Desc(incident.FieldStartedAt), ent.Desc(incident.FieldID))
}

// PageSize clamps a request's page size.
func PageSize(n int32) int {
	switch {
	case n <= 0:
		return 20
	case n > 100:
		return 100
	}
	return int(n)
}

// Token is where the next page starts, after the last incident of this one.
// It holds seconds and nanoseconds, since UnixNano overflows outside the
// years 1678 to 2262.
func Token(last *ent.Incident) string {
	t := last.StartedAt
	raw := fmt.Sprintf("%d.%d:%d", t.Unix(), t.Nanosecond(), last.ID)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

var ErrBadToken = errors.New("invalid page_token")

// After matches the incidents after the one a token names, in Newest order.
func After(token string) (predicate.Incident, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return nil, ErrBadToken
	}
	at, id, ok := strings.Cut(string(raw), ":")
	if !ok {
		return nil, ErrBadToken
	}
	secs, nanos, ok := strings.Cut(at, ".")
	if !ok {
		return nil, ErrBadToken
	}
	sec, err1 := strconv.ParseInt(secs, 10, 64)
	nsec, err2 := strconv.ParseInt(nanos, 10, 64)
	n, err3 := strconv.Atoi(id)
	if err1 != nil || err2 != nil || err3 != nil || nsec < 0 || nsec >= 1e9 {
		return nil, ErrBadToken
	}
	t := time.Unix(sec, nsec)
	return incident.Or(incident.StartedAtLT(t), incident.And(incident.StartedAt(t), incident.IDLT(n))), nil
}

// Sync gives the incident the status of its latest update, and resolves it
// when that status is resolved.
func Sync(ctx context.Context, tx *ent.Tx, id int) error {
	latest, err := tx.StatusUpdate.Query().
		Where(statusupdate.IncidentID(id)).
		Order(ent.Desc(statusupdate.FieldPostedAt), ent.Desc(statusupdate.FieldID)).
		First(ctx)
	if err != nil {
		return fmt.Errorf("latest update of incident %d: %w", id, err)
	}
	up := tx.Incident.UpdateOneID(id).SetStatus(latest.Status)
	if latest.Status == Resolved {
		up.SetResolvedAt(latest.PostedAt)
	} else {
		up.ClearResolvedAt()
	}
	return up.Exec(ctx)
}
