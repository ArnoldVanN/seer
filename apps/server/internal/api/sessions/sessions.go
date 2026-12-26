// Package sessions implements the session service the web app signs users in
// and out through.
package sessions

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"github.com/rs/zerolog/log"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/session"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/users"
	privatev1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/private/v1"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/private/v1/privatev1connect"
)

// Service serves the web app's session calls on the private port, behind
// auth.NewWebInterceptor.
type Service struct {
	Store *session.Store
	Users *users.Store
}

var _ privatev1connect.SessionServiceHandler = (*Service)(nil)

func (s *Service) CreateSession(ctx context.Context, req *connect.Request[privatev1.CreateSessionRequest]) (*connect.Response[privatev1.CreateSessionResponse], error) {
	m := req.Msg
	if m.Subject == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("subject is required"))
	}
	u := session.User{Subject: m.Subject, Name: m.Name, Email: m.Email, Username: m.Username, Groups: m.Groups}
	if err := s.Users.SignIn(ctx, u); errors.Is(err, users.ErrBlocked) {
		return nil, connect.NewError(connect.CodePermissionDenied, err)
	} else if err != nil {
		return nil, internal("recording the sign-in failed", err)
	}
	id, sess, err := s.Store.Create(ctx, u, m.UserAgent, m.Ip)
	if err != nil {
		return nil, internal("creating the session failed", err)
	}
	// A block saved after SignIn's check revokes the user's sessions, but
	// possibly before this one existed. The block is saved before that
	// revoke, so checking again here catches every order.
	blocked, checkErr := s.Users.Blocked(ctx, u.Subject)
	if checkErr != nil || blocked {
		if err := s.Store.Revoke(ctx, id); err != nil {
			log.Error().Err(err).Str("subject", u.Subject).Msg("revoking a blocked user's new session failed")
		}
		if checkErr != nil {
			return nil, internal("recording the sign-in failed", checkErr)
		}
		return nil, connect.NewError(connect.CodePermissionDenied, users.ErrBlocked)
	}
	return connect.NewResponse(&privatev1.CreateSessionResponse{Id: id, Session: toSession(sess)}), nil
}

func (s *Service) GetSession(ctx context.Context, req *connect.Request[privatev1.GetSessionRequest]) (*connect.Response[privatev1.GetSessionResponse], error) {
	sess, err := s.Store.Active(ctx, req.Msg.Id)
	if errors.Is(err, session.ErrInvalid) {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	if err != nil {
		return nil, internal("looking up the session failed", err)
	}
	role, err := s.Users.Role(ctx, sess.Subject)
	if err != nil {
		return nil, internal("looking up the user failed", err)
	}
	return connect.NewResponse(&privatev1.GetSessionResponse{Session: toSession(sess), Role: users.ToProto(role)}), nil
}

func (s *Service) RevokeSession(ctx context.Context, req *connect.Request[privatev1.RevokeSessionRequest]) (*connect.Response[privatev1.RevokeSessionResponse], error) {
	if err := s.Store.Revoke(ctx, req.Msg.Id); err != nil {
		return nil, err
	}
	return connect.NewResponse(&privatev1.RevokeSessionResponse{}), nil
}

func toSession(s *ent.Session) *privatev1.Session {
	return &privatev1.Session{
		Subject:   s.Subject,
		Name:      s.Name,
		Groups:    s.Groups,
		ExpiresAt: timestamppb.New(s.ExpiresAt),
	}
}

// internal logs err and returns msg as an Unavailable error, so database
// details don't reach the caller.
func internal(msg string, err error) error {
	log.Error().Err(err).Msg(msg)
	return connect.NewError(connect.CodeUnavailable, errors.New(msg))
}
