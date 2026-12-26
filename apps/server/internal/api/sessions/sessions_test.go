package sessions_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/ArnoldVanN/argus/apps/server/internal/api/auth"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/sessions"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/status"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/jobs"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/events"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/session"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/sites"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/testdb"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/users"
	commonv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/common/v1"
	privatev1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/private/v1"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/private/v1/privatev1connect"
)

const secret = "test-secret"

func bearer(tok string) connect.ClientOption {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(
		func(next connect.UnaryFunc) connect.UnaryFunc {
			return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
				req.Header().Set("Authorization", "Bearer "+tok)
				return next(ctx, req)
			}
		}))
}

func TestSessions(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	cfg, err := config.Parse([]byte(`
endpoints:
  - { key: db, url: "tcp://x:5432", conditions: ["[CONNECTED] == true"] }
dashboards:
  - { key: ops, visibility: private, sections: [{ endpoints: [db] }], allowedGroups: [sre] }
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	sessionStore := session.New(d)
	mux := http.NewServeMux()
	mux.Handle(privatev1connect.NewPrivateStatusServiceHandler(status.NewPrivate(d, events.NewBus(d.DSN), sites.New(d, cfg.UI), sessionStore),
		connect.WithInterceptors(auth.NewInterceptor(secret, sessionStore))))
	mux.Handle(privatev1connect.NewSessionServiceHandler(&sessions.Service{Store: sessionStore, Users: users.New(d)},
		connect.WithInterceptors(auth.NewWebInterceptor(secret))))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	webTok, err := auth.MintWeb(secret, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	web := privatev1connect.NewSessionServiceClient(http.DefaultClient, srv.URL, bearer(webTok))

	created, err := web.CreateSession(ctx, connect.NewRequest(&privatev1.CreateSessionRequest{
		Subject: "oidc:alice", Name: "Alice", Groups: []string{"sre"}, UserAgent: "test", Ip: "10.0.0.1",
		Email: "alice@acme.test", Username: "alice",
	}))
	if err != nil {
		t.Fatal(err)
	}
	id := created.Msg.Id
	row := d.Ent.Session.GetX(ctx, session.Hash(id))
	if row.Email != "alice@acme.test" || row.Username != "alice" || row.IP != "10.0.0.1" {
		t.Errorf("stored session = %+v, want its email, username and IP", row)
	}
	got, err := web.GetSession(ctx, connect.NewRequest(&privatev1.GetSessionRequest{Id: id}))
	if err != nil || got.Msg.Session.Name != "Alice" {
		t.Fatalf("GetSession = %v, %v, want Alice's session", got, err)
	}
	if _, err := web.GetSession(ctx, connect.NewRequest(&privatev1.GetSessionRequest{Id: "nope"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("GetSession(unknown) err = %v, want not found", err)
	}

	// Groups come from the session, not the token.
	viewerTok, err := auth.Mint(secret, id, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	priv := privatev1connect.NewPrivateStatusServiceClient(http.DefaultClient, srv.URL, bearer(viewerTok))
	list, err := priv.ListDashboards(ctx, connect.NewRequest(&commonv1.ListDashboardsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if got := list.Msg.Dashboards; len(got) != 1 || got[0].Key != "ops" {
		t.Errorf("dashboards = %v, want only ops", got)
	}

	// Each audience only opens its own service.
	asViewer := privatev1connect.NewSessionServiceClient(http.DefaultClient, srv.URL, bearer(viewerTok))
	if _, err := asViewer.GetSession(ctx, connect.NewRequest(&privatev1.GetSessionRequest{Id: id})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("session service with a viewer token err = %v, want unauthenticated", err)
	}
	asWeb := privatev1connect.NewPrivateStatusServiceClient(http.DefaultClient, srv.URL, bearer(webTok))
	if _, err := asWeb.ListDashboards(ctx, connect.NewRequest(&commonv1.ListDashboardsRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("status service with a web token err = %v, want unauthenticated", err)
	}

	if _, err := web.RevokeSession(ctx, connect.NewRequest(&privatev1.RevokeSessionRequest{Id: id})); err != nil {
		t.Fatal(err)
	}
	if _, err := priv.ListDashboards(ctx, connect.NewRequest(&commonv1.ListDashboardsRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("after revoke err = %v, want unauthenticated", err)
	}
	if _, err := web.GetSession(ctx, connect.NewRequest(&privatev1.GetSessionRequest{Id: id})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("GetSession after revoke err = %v, want not found", err)
	}

}
