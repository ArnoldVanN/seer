package admin

import (
	"context"
	"encoding/base64"
	"errors"
	"strconv"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ArnoldVanN/seer/apps/server/ent"
	"github.com/ArnoldVanN/seer/apps/server/ent/subscriber"
	adminv1 "github.com/ArnoldVanN/seer/packages/protos/gen/go/seer/admin/v1"
	"github.com/ArnoldVanN/seer/packages/protos/gen/go/seer/admin/v1/adminv1connect"
)

type SubscriberService struct{ *Service }

var _ adminv1connect.SubscriberServiceHandler = SubscriberService{}

func (s SubscriberService) ListSubscribers(ctx context.Context, req *connect.Request[adminv1.ListSubscribersRequest]) (*connect.Response[adminv1.ListSubscribersResponse], error) {
	m := req.Msg
	if m.Site == "" {
		return nil, invalid([]error{errors.New("site is required")})
	}
	q := s.DB.Ent.Subscriber.Query().Where(subscriber.Site(m.Site))
	confirmed, err := q.Clone().Where(subscriber.ConfirmedAtNotNil()).Count(ctx)
	if err != nil {
		return nil, err
	}
	if m.PageToken != "" {
		before, err := subscriberCursor(m.PageToken)
		if err != nil {
			return nil, invalid([]error{err})
		}
		q = q.Where(subscriber.IDLT(before))
	}
	size := int(m.PageSize)
	switch {
	case size <= 0:
		size = 50
	case size > 500:
		size = 500
	}
	rows, err := q.Order(ent.Desc(subscriber.FieldID)).Limit(size + 1).All(ctx)
	if err != nil {
		return nil, err
	}
	resp := &adminv1.ListSubscribersResponse{Confirmed: int64(confirmed)}
	if len(rows) > size {
		rows = rows[:size]
		resp.NextPageToken = base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(rows[size-1].ID)))
	}
	for _, r := range rows {
		out := &adminv1.Subscriber{Id: int64(r.ID), Site: r.Site, Email: r.Email, CreatedAt: timestamppb.New(r.CreatedAt)}
		if r.ConfirmedAt != nil {
			out.ConfirmedAt = timestamppb.New(*r.ConfirmedAt)
		}
		resp.Subscribers = append(resp.Subscribers, out)
	}
	return connect.NewResponse(resp), nil
}

func (s SubscriberService) DeleteSubscriber(ctx context.Context, req *connect.Request[adminv1.DeleteSubscriberRequest]) (*connect.Response[adminv1.DeleteSubscriberResponse], error) {
	if _, err := s.DB.Ent.Subscriber.Delete().Where(subscriber.ID(int(req.Msg.Id))).Exec(ctx); err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.DeleteSubscriberResponse{}), nil
}

// subscriberCursor reads a page token: the ID of the last subscriber of the
// page before.
func subscriberCursor(token string) (int, error) {
	bad := errors.New("invalid page_token")
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return 0, bad
	}
	id, err := strconv.Atoi(string(raw))
	if err != nil {
		return 0, bad
	}
	return id, nil
}
