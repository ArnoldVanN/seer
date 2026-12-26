package admin

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"github.com/rs/zerolog/log"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/auth"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/session"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/users"
	adminv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1/adminv1connect"
)

type UserService struct {
	Users    *users.Store
	Sessions *session.Store
}

var _ adminv1connect.UserServiceHandler = (*UserService)(nil)

func (s *UserService) ListUsers(ctx context.Context, _ *connect.Request[adminv1.ListUsersRequest]) (*connect.Response[adminv1.ListUsersResponse], error) {
	all, err := s.Users.List(ctx)
	if err != nil {
		return nil, err
	}
	counts, err := s.Sessions.ActiveCounts(ctx)
	if err != nil {
		return nil, err
	}
	resp := &adminv1.ListUsersResponse{}
	for _, u := range all {
		resp.Users = append(resp.Users, userToProto(u, counts[u.ID]))
	}
	return connect.NewResponse(resp), nil
}

func (s *UserService) GetUser(ctx context.Context, req *connect.Request[adminv1.GetUserRequest]) (*connect.Response[adminv1.GetUserResponse], error) {
	u, err := s.Users.Get(ctx, req.Msg.Subject)
	if err != nil {
		return nil, userError(err)
	}
	active, err := s.Sessions.ActiveFor(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	resp := &adminv1.GetUserResponse{User: userToProto(u, len(active))}
	for _, sess := range active {
		resp.Sessions = append(resp.Sessions, &adminv1.Session{
			CreatedAt:  timestamppb.New(sess.CreatedAt),
			LastSeenAt: timestamppb.New(sess.LastSeenAt),
			ExpiresAt:  timestamppb.New(sess.ExpiresAt),
			UserAgent:  sess.UserAgent,
			Ip:         sess.IP,
		})
	}
	return connect.NewResponse(resp), nil
}

func (s *UserService) SetUserRole(ctx context.Context, req *connect.Request[adminv1.SetUserRoleRequest]) (*connect.Response[adminv1.SetUserRoleResponse], error) {
	role, ok := users.FromProto(req.Msg.Role)
	if !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("role is required"))
	}
	if err := notSelf(ctx, req.Msg.Subject, "change your own role"); err != nil {
		return nil, err
	}
	u, err := s.Users.SetRole(ctx, req.Msg.Subject, role)
	if err != nil {
		return nil, userError(err)
	}
	return connect.NewResponse(&adminv1.SetUserRoleResponse{User: s.withCount(ctx, u)}), nil
}

func (s *UserService) SetUserBlocked(ctx context.Context, req *connect.Request[adminv1.SetUserBlockedRequest]) (*connect.Response[adminv1.SetUserBlockedResponse], error) {
	if err := notSelf(ctx, req.Msg.Subject, "block yourself"); err != nil {
		return nil, err
	}
	u, err := s.Users.SetBlocked(ctx, req.Msg.Subject, req.Msg.Blocked)
	if err != nil {
		return nil, userError(err)
	}
	if req.Msg.Blocked {
		if _, err := s.Sessions.RevokeSubject(ctx, u.ID); err != nil {
			log.Error().Err(err).Str("subject", u.ID).Msg("revoking a blocked user's sessions failed")
			return nil, connect.NewError(connect.CodeUnavailable, errBlockedNotSignedOut)
		}
	}
	return connect.NewResponse(&adminv1.SetUserBlockedResponse{User: s.withCount(ctx, u)}), nil
}

func (s *UserService) RevokeUserSessions(ctx context.Context, req *connect.Request[adminv1.RevokeUserSessionsRequest]) (*connect.Response[adminv1.RevokeUserSessionsResponse], error) {
	if _, err := s.Users.Get(ctx, req.Msg.Subject); err != nil {
		return nil, userError(err)
	}
	n, err := s.Sessions.RevokeSubject(ctx, req.Msg.Subject)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.RevokeUserSessionsResponse{Revoked: int32(n)}), nil
}

// The block is saved, so the user can't sign in again, but their sessions
// still work until they're revoked.
var errBlockedNotSignedOut = errors.New("the user is blocked, but signing out their sessions failed. Use Sign out everywhere to retry")

// notSelf refuses a signed-in admin's change to their own account, so they
// can't lock themselves out. API key calls have no viewer.
func notSelf(ctx context.Context, subject, action string) error {
	if v, ok := auth.FromContext(ctx); ok && v.Subject == subject {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("you can't "+action))
	}
	return nil
}

func userError(err error) error {
	switch {
	case errors.Is(err, users.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, users.ErrAdminLogin):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return err
}

// withCount converts u with its active session count. The count is only
// informational, so a failed count reports 0 instead of failing the change.
func (s *UserService) withCount(ctx context.Context, u *ent.User) *adminv1.User {
	active, _ := s.Sessions.ActiveFor(ctx, u.ID)
	return userToProto(u, len(active))
}

func userToProto(u *ent.User, activeSessions int) *adminv1.User {
	return &adminv1.User{
		Subject:        u.ID,
		Name:           u.Name,
		Email:          u.Email,
		Username:       u.Username,
		Role:           users.ToProto(users.RoleOf(u)),
		Blocked:        u.Blocked,
		FirstSignInAt:  timestamppb.New(u.CreatedAt),
		LastSignInAt:   timestamppb.New(u.LastSignInAt),
		ActiveSessions: int32(activeSessions),
	}
}
