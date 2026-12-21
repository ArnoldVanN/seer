package status

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/mail"
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/ArnoldVanN/seer/apps/server/ent"
	"github.com/ArnoldVanN/seer/apps/server/ent/subscriber"
	"github.com/ArnoldVanN/seer/apps/server/ent/subscribermessage"
	publicv1 "github.com/ArnoldVanN/seer/packages/protos/gen/go/seer/public/v1"
)

const (
	// Subscribing again within this time queues no second confirmation
	// email. It equals the window of maxConfirmationsPerHour, so that cap
	// counts each confirmation email sent.
	resendConfirmAfter = time.Hour
	// At most this many confirmation emails per site and hour, so the
	// site's form can't be used to send email to many addresses.
	maxConfirmationsPerHour = 100
	maxEmail                = 254
)

// Subscribe requests per client address, so one client can't use up a
// site's confirmation emails.
func newSubscribeLimit() *clientLimit {
	return &clientLimit{window: 15 * time.Minute, max: 5, maxEntries: 10_000}
}

var errTooManySubscriptions = connect.NewError(connect.CodeResourceExhausted, errors.New("too many subscription requests. Try again later"))

var errNoEmailSubscribers = connect.NewError(connect.CodeFailedPrecondition, errors.New("this site doesn't take email subscribers"))

func (s *Service) Subscribe(ctx context.Context, req *connect.Request[publicv1.SubscribeRequest]) (*connect.Response[publicv1.SubscribeResponse], error) {
	site, err := s.siteFrom(ctx)
	if err != nil {
		return nil, err
	}
	if s.access != publicAccess || site.Private || !site.Subscribers.Email {
		return nil, errNoEmailSubscribers
	}
	email, err := normalizeEmail(req.Msg.Email)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	now := time.Now()
	if s.subscribeLimit.limited(clientAddress(req.Header(), req.Peer().Addr), now) {
		return nil, errTooManySubscriptions
	}
	sent, err := s.DB.Ent.Subscriber.Query().
		Where(subscriber.Site(site.Key), subscriber.ConfirmedAtIsNil(), subscriber.ConfirmSentAtGT(now.Add(-time.Hour))).
		Count(ctx)
	if err != nil {
		return nil, err
	}
	if sent >= maxConfirmationsPerHour {
		return nil, errTooManySubscriptions
	}
	token, err := newToken()
	if err != nil {
		return nil, err
	}
	queued := false
	err = s.tx(ctx, func(tx *ent.Tx) error {
		err := tx.Subscriber.Create().
			SetSite(site.Key).
			SetEmail(email).
			SetToken(token).
			OnConflictColumns(subscriber.FieldSite, subscriber.FieldEmail).
			Ignore().
			Exec(ctx)
		if err != nil {
			return err
		}
		// One statement, so two requests at once queue one email.
		n, err := tx.Subscriber.Update().
			Where(
				subscriber.Site(site.Key),
				subscriber.Email(email),
				subscriber.ConfirmedAtIsNil(),
				subscriber.Or(subscriber.ConfirmSentAtIsNil(), subscriber.ConfirmSentAtLT(now.Add(-resendConfirmAfter))),
			).
			SetConfirmSentAt(now).
			Save(ctx)
		if err != nil || n == 0 {
			return err
		}
		row, err := tx.Subscriber.Query().Where(subscriber.Site(site.Key), subscriber.Email(email)).Only(ctx)
		if err != nil {
			return err
		}
		queued = true
		return tx.SubscriberMessage.Create().SetSubscriberID(row.ID).SetKind(subscribermessage.KindConfirm).Exec(ctx)
	})
	if err != nil {
		return nil, err
	}
	if queued && s.Wake != nil {
		s.Wake()
	}
	return connect.NewResponse(&publicv1.SubscribeResponse{}), nil
}

// ConfirmSubscription finds the subscriber by token alone, not by the
// request's site, so links in emails keep working after the site's hosts
// change. Unsubscribe does too.
func (s *Service) ConfirmSubscription(ctx context.Context, req *connect.Request[publicv1.ConfirmSubscriptionRequest]) (*connect.Response[publicv1.ConfirmSubscriptionResponse], error) {
	if s.access != publicAccess || req.Msg.Token == "" {
		return nil, errNotFound
	}
	row, err := s.DB.Ent.Subscriber.Query().Where(subscriber.Token(req.Msg.Token)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	if row.ConfirmedAt == nil {
		if err := s.DB.Ent.Subscriber.UpdateOne(row).SetConfirmedAt(time.Now()).Exec(ctx); err != nil {
			return nil, err
		}
	}
	return connect.NewResponse(&publicv1.ConfirmSubscriptionResponse{Email: row.Email}), nil
}

func (s *Service) Unsubscribe(ctx context.Context, req *connect.Request[publicv1.UnsubscribeRequest]) (*connect.Response[publicv1.UnsubscribeResponse], error) {
	if s.access != publicAccess {
		return nil, errNotFound
	}
	if req.Msg.Token != "" {
		if _, err := s.DB.Ent.Subscriber.Delete().Where(subscriber.Token(req.Msg.Token)).Exec(ctx); err != nil {
			return nil, err
		}
	}
	return connect.NewResponse(&publicv1.UnsubscribeResponse{}), nil
}

// normalizeEmail accepts a bare address, and lowercases it so the same
// address subscribes once.
func normalizeEmail(in string) (string, error) {
	in = strings.TrimSpace(in)
	bad := errors.New("email: enter an address like name@example.com")
	if in == "" || len(in) > maxEmail {
		return "", bad
	}
	a, err := mail.ParseAddress(in)
	if err != nil || a.Name != "" || a.Address != in {
		return "", bad
	}
	local, domain, ok := strings.Cut(a.Address, "@")
	if !ok || local == "" || !strings.Contains(domain, ".") {
		return "", bad
	}
	return strings.ToLower(a.Address), nil
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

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
