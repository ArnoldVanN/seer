package admin_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/ArnoldVanN/argus/apps/server/internal/api/admin"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/auth"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/sessions"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/session"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/testdb"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/users"
	adminv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1/adminv1connect"
	commonv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/common/v1"
	privatev1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/private/v1"
)

func TestUsers(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()

	const secret = "fedcba9876543210fedcba9876543210"
	sessionStore, people := session.New(d), users.New(d)
	signed := &auth.Signed{Secret: secret, Sessions: sessionStore, Users: people}
	sessionRPC := &sessions.Service{Store: sessionStore, Users: people}
	mux := http.NewServeMux()
	mux.Handle(adminv1connect.NewUserServiceHandler(
		&admin.UserService{Users: people, Sessions: sessionStore},
		connect.WithInterceptors(auth.NewAdminInterceptor([]string{key}, signed, users.Admin)),
	))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	signIn := func(subject string) (string, error) {
		resp, err := sessionRPC.CreateSession(ctx, connect.NewRequest(&privatev1.CreateSessionRequest{Subject: subject, Name: subject}))
		if err != nil {
			return "", err
		}
		return resp.Msg.Id, nil
	}
	client := func(subject string) adminv1connect.UserServiceClient {
		id, err := signIn(subject)
		if err != nil {
			t.Fatal(err)
		}
		tok, err := auth.Mint(secret, id, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		return adminv1connect.NewUserServiceClient(http.DefaultClient, srv.URL, bearer(tok))
	}
	role := func(subject string) commonv1.Role {
		t.Helper()
		id, err := signIn(subject)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := sessionRPC.GetSession(ctx, connect.NewRequest(&privatev1.GetSessionRequest{Id: id}))
		if err != nil {
			t.Fatal(err)
		}
		return resp.Msg.Role
	}

	root := client("admin:admin")
	alice := client("oidc:alice")
	client("oidc:bob")

	if r := role("admin:admin"); r != commonv1.Role_ROLE_ADMIN {
		t.Errorf("admin login role = %v, want admin", r)
	}
	if r := role("oidc:alice"); r != commonv1.Role_ROLE_NONE {
		t.Errorf("new user role = %v, want none", r)
	}

	list, err := root.ListUsers(ctx, connect.NewRequest(&adminv1.ListUsersRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Msg.Users) != 3 {
		t.Fatalf("users = %d, want 3", len(list.Msg.Users))
	}

	// An editor can't manage users.
	if _, err := root.SetUserRole(ctx, connect.NewRequest(&adminv1.SetUserRoleRequest{Subject: "oidc:alice", Role: commonv1.Role_ROLE_EDITOR})); err != nil {
		t.Fatal(err)
	}
	if _, err := alice.ListUsers(ctx, connect.NewRequest(&adminv1.ListUsersRequest{})); code(err) != connect.CodePermissionDenied {
		t.Errorf("editor ListUsers: %v, want permission denied", err)
	}
	if _, err := root.SetUserRole(ctx, connect.NewRequest(&adminv1.SetUserRoleRequest{Subject: "oidc:alice", Role: commonv1.Role_ROLE_ADMIN})); err != nil {
		t.Fatal(err)
	}
	if _, err := alice.ListUsers(ctx, connect.NewRequest(&adminv1.ListUsersRequest{})); err != nil {
		t.Errorf("admin ListUsers: %v", err)
	}

	if _, err := alice.SetUserRole(ctx, connect.NewRequest(&adminv1.SetUserRoleRequest{Subject: "oidc:alice", Role: commonv1.Role_ROLE_NONE})); code(err) != connect.CodeFailedPrecondition {
		t.Errorf("own role change: %v, want failed precondition", err)
	}
	if _, err := alice.SetUserBlocked(ctx, connect.NewRequest(&adminv1.SetUserBlockedRequest{Subject: "admin:admin", Blocked: true})); code(err) != connect.CodeFailedPrecondition {
		t.Errorf("block admin login: %v, want failed precondition", err)
	}
	if _, err := root.SetUserRole(ctx, connect.NewRequest(&adminv1.SetUserRoleRequest{Subject: "oidc:bob"})); code(err) != connect.CodeInvalidArgument {
		t.Errorf("unspecified role: %v, want invalid argument", err)
	}
	if _, err := root.GetUser(ctx, connect.NewRequest(&adminv1.GetUserRequest{Subject: "oidc:nobody"})); code(err) != connect.CodeNotFound {
		t.Errorf("unknown user: %v, want not found", err)
	}

	got, err := root.GetUser(ctx, connect.NewRequest(&adminv1.GetUserRequest{Subject: "oidc:bob"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Msg.Sessions) != 1 {
		t.Errorf("bob's sessions = %d, want 1", len(got.Msg.Sessions))
	}

	// Blocking revokes sessions and refuses sign-in until unblocked.
	if _, err := root.SetUserBlocked(ctx, connect.NewRequest(&adminv1.SetUserBlockedRequest{Subject: "oidc:alice", Blocked: true})); err != nil {
		t.Fatal(err)
	}
	if _, err := alice.ListUsers(ctx, connect.NewRequest(&adminv1.ListUsersRequest{})); code(err) != connect.CodeUnauthenticated {
		t.Errorf("blocked user's session: %v, want unauthenticated", err)
	}
	if _, err := signIn("oidc:alice"); code(err) != connect.CodePermissionDenied {
		t.Errorf("blocked sign-in: %v, want permission denied", err)
	}
	if _, err := root.SetUserBlocked(ctx, connect.NewRequest(&adminv1.SetUserBlockedRequest{Subject: "oidc:alice"})); err != nil {
		t.Fatal(err)
	}
	if r := role("oidc:alice"); r != commonv1.Role_ROLE_ADMIN {
		t.Errorf("unblocked role = %v, want admin", r)
	}

	revoked, err := root.RevokeUserSessions(ctx, connect.NewRequest(&adminv1.RevokeUserSessionsRequest{Subject: "oidc:bob"}))
	if err != nil {
		t.Fatal(err)
	}
	if revoked.Msg.Revoked != 1 {
		t.Errorf("revoked = %d, want 1", revoked.Msg.Revoked)
	}
}
