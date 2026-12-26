package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"connectrpc.com/connect"
	connectcors "connectrpc.com/cors"
	"github.com/rs/cors"
	"github.com/rs/zerolog/log"
	"golang.org/x/sync/errgroup"

	"github.com/ArnoldVanN/argus/apps/server/internal/api/admin"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/auth"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/push"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/sessions"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/status"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/gitops"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/notify"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/scheduler"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/subscribers"
	"github.com/ArnoldVanN/argus/apps/server/internal/secrets"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/db"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/events"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/session"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/sites"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/users"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1/adminv1connect"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/private/v1/privatev1connect"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/public/v1/publicv1connect"
)

// startAPI serves the public port, and the private port when anything is
// enabled on it. disp and mail are nil on an API-only replica.
func startAPI(ctx context.Context, g *errgroup.Group, d *db.DB, cfg *config.Config, siteStore *sites.Store, disp *notify.Dispatcher, mail *subscribers.Sender, sec *secrets.Store) error {
	bus := events.NewBus(d.DSN)
	g.Go(func() error { bus.Run(ctx); return nil })

	public := http.NewServeMux()
	pub := status.NewPublic(d, bus, siteStore)
	pub.Wake = mail.Wake
	public.Handle(publicv1connect.NewStatusServiceHandler(pub))
	ping := push.New(d, &scheduler.Recorder{DB: d, Notify: disp})
	ping.Secrets = sec
	public.Handle(push.Path, ping)
	serve(ctx, g, "public", cfg.Server.PublicPort, withCORS(status.WithSite(siteStore, public), cfg.Server.CORSOrigins))

	private, err := privateHandler(d, cfg, bus, siteStore, sec, mail)
	if err != nil {
		return err
	}
	if private != nil {
		serve(ctx, g, "private", cfg.Server.PrivatePort, private)
	}
	return nil
}

// privateHandler returns nil when neither server.internalJwtSecret nor
// server.adminApiKeys is set.
func privateHandler(d *db.DB, cfg *config.Config, bus *events.Bus, siteStore *sites.Store, sec *secrets.Store, mail *subscribers.Sender) (http.Handler, error) {
	secret, keys := cfg.Server.InternalJWTSecret, cfg.Server.AdminAPIKeys
	sessionStore, people := session.New(d), users.New(d)
	sessionStore.TTL = cfg.Server.SessionTTL.D()
	private := http.NewServeMux()
	var signed *auth.Signed
	if secret == "" {
		log.Warn().Msg("server.internalJwtSecret is not set, so private dashboards and the web app's config editor and user management are disabled")
	} else {
		if err := checkSecret("server.internalJwtSecret", secret); err != nil {
			return nil, err
		}
		signed = &auth.Signed{Secret: secret, Sessions: sessionStore, Users: people}
		private.Handle(privatev1connect.NewPrivateStatusServiceHandler(
			status.NewPrivate(d, bus, siteStore, sessionStore),
			connect.WithInterceptors(auth.NewInterceptor(secret, sessionStore)),
		))
		private.Handle(privatev1connect.NewSessionServiceHandler(
			&sessions.Service{Store: sessionStore, Users: people},
			connect.WithInterceptors(auth.NewWebInterceptor(secret)),
		))
	}
	if secret == "" && len(keys) == 0 {
		return nil, nil
	}

	// The admin API isn't scoped to a site, so it skips WithSite.
	root := http.NewServeMux()
	root.Handle("/", status.WithSite(siteStore, private))
	svc := &admin.Service{DB: d, SMTP: cfg.SMTP, GitOps: gitops.New(d, cfg, sec), Secrets: sec, Sites: siteStore, Restricted: cfg.Server.Network.Restricted, Wake: mail.Wake}
	audited := admin.AuditInterceptor(d.Ent)
	editors := connect.WithInterceptors(auth.NewAdminInterceptor(keys, signed, users.Editor), audited)
	root.Handle(adminv1connect.NewAdminServiceHandler(svc, editors))
	root.Handle(adminv1connect.NewSecretServiceHandler(admin.SecretService{Service: svc}, editors))
	root.Handle(adminv1connect.NewIncidentServiceHandler(admin.IncidentService{Service: svc}, editors))
	root.Handle(adminv1connect.NewSubscriberServiceHandler(admin.SubscriberService{Service: svc}, editors))
	// RequireSite runs after the admin check, so unauthenticated callers
	// can't probe which sites exist.
	root.Handle(adminv1connect.NewAdminStatusServiceHandler(
		status.NewAdmin(d, bus, siteStore, sessionStore),
		connect.WithInterceptors(auth.NewAdminInterceptor(keys, signed, users.Editor), status.RequireSite(siteStore)),
	))
	root.Handle(adminv1connect.NewGitOpsServiceHandler(admin.GitOpsService{Service: svc}, editors))
	root.Handle(adminv1connect.NewUserServiceHandler(
		&admin.UserService{Users: people, Sessions: sessionStore},
		connect.WithInterceptors(auth.NewAdminInterceptor(keys, signed, users.Admin), audited),
	))
	root.Handle(adminv1connect.NewAuditServiceHandler(
		admin.AuditService{Ent: d.Ent},
		connect.WithInterceptors(auth.NewAdminInterceptor(keys, signed, users.Admin)),
	))
	return root, nil
}

// minSecret matches the web app's check. Anyone with the internal JWT
// secret can mint tokens for any session, and anyone with the secrets key
// can decrypt the stored secrets, so a short one is refused unless
// ARGUS_ALLOW_WEAK_SECRETS is set (development and demos).
const minSecret = 32

func checkSecret(setting, secret string) error {
	if len(secret) >= minSecret {
		return nil
	}
	msg := fmt.Sprintf("%s is shorter than %d characters. Generate one with `openssl rand -base64 32`", setting, minSecret)
	if envBool("ARGUS_ALLOW_WEAK_SECRETS", false) {
		log.Warn().Msg(msg + " (allowed by ARGUS_ALLOW_WEAK_SECRETS)")
		return nil
	}
	return errors.New(msg + ", or set ARGUS_ALLOW_WEAK_SECRETS=true (development only)")
}

func withCORS(h http.Handler, origins []string) http.Handler {
	if len(origins) == 0 {
		origins = []string{"*"}
	}
	return cors.New(cors.Options{
		AllowedOrigins: origins,
		AllowedMethods: connectcors.AllowedMethods(),
		AllowedHeaders: connectcors.AllowedHeaders(),
		ExposedHeaders: connectcors.ExposedHeaders(),
		MaxAge:         7200,
	}).Handler(h)
}
