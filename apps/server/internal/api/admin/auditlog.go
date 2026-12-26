package admin

import (
	"context"
	"encoding/base64"
	"strconv"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/internal/audit"
	adminv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1/adminv1connect"
)

type AuditService struct {
	Ent *ent.Client
}

var _ adminv1connect.AuditServiceHandler = AuditService{}

var actorKinds = map[string]adminv1.ActorKind{
	string(audit.ActorUser):   adminv1.ActorKind_ACTOR_KIND_USER,
	string(audit.ActorAPIKey): adminv1.ActorKind_ACTOR_KIND_API_KEY,
	string(audit.ActorSystem): adminv1.ActorKind_ACTOR_KIND_SYSTEM,
}

func (s AuditService) ListAuditEntries(ctx context.Context, req *connect.Request[adminv1.ListAuditEntriesRequest]) (*connect.Response[adminv1.ListAuditEntriesResponse], error) {
	m := req.Msg
	f := audit.Filter{Site: m.Site, DeploymentOnly: m.DeploymentOnly && m.Site == "", Actor: m.Actor, Kind: m.Kind, Key: m.Key}
	if m.PageToken != "" {
		before, err := idCursor(m.PageToken)
		if err != nil {
			return nil, invalid([]error{err})
		}
		f.Before = before
	}
	size := int(m.PageSize)
	switch {
	case size <= 0:
		size = 50
	case size > 500:
		size = 500
	}
	f.Limit = size + 1
	entries, err := audit.List(ctx, s.Ent, f)
	if err != nil {
		return nil, err
	}
	resp := &adminv1.ListAuditEntriesResponse{}
	if len(entries) > size {
		entries = entries[:size]
		resp.NextPageToken = base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(entries[size-1].ID)))
	}
	for _, e := range entries {
		out := &adminv1.AuditEntry{
			Id:         int64(e.ID),
			At:         timestamppb.New(e.At),
			Actor:      &adminv1.Actor{Kind: actorKinds[string(e.Actor.Kind)], Id: e.Actor.ID, Name: e.Actor.Name},
			Action:     e.Action,
			Kind:       e.Kind,
			Key:        e.Key,
			Site:       e.Site,
			Name:       e.Name,
			ProposedIn: e.ProposedIn,
		}
		for _, c := range e.Changes {
			out.Changes = append(out.Changes, &adminv1.AuditChange{
				Field: c.Field, OldValue: string(c.Old), NewValue: string(c.New), Redacted: c.Redacted,
			})
		}
		resp.Entries = append(resp.Entries, out)
	}
	return connect.NewResponse(resp), nil
}
