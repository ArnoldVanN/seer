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

	"github.com/ArnoldVanN/seer/apps/server/internal/admin"
	"github.com/ArnoldVanN/seer/apps/server/internal/auth"
	"github.com/ArnoldVanN/seer/apps/server/internal/config"
	"github.com/ArnoldVanN/seer/apps/server/internal/db"
	"github.com/ArnoldVanN/seer/apps/server/internal/events"
	"github.com/ArnoldVanN/seer/apps/server/internal/notify"
	"github.com/ArnoldVanN/seer/apps/server/internal/push"
	"github.com/ArnoldVanN/seer/apps/server/internal/rpc"
	"github.com/ArnoldVanN/seer/apps/server/internal/scheduler"
	"github.com/ArnoldVanN/seer/apps/server/internal/session"
	"github.com/ArnoldVanN/seer/apps/server/internal/sites"
	"github.com/ArnoldVanN/seer/packages/protos/gen/go/seer/admin/v1/adminv1connect"
	"github.com/ArnoldVanN/seer/packages/protos/gen/go/seer/private/v1/privatev1connect"
	"github.com/ArnoldVanN/seer/packages/protos/gen/go/seer/public/v1/publicv1connect"
)

// startAPI serves the public port, and the private port when anything is
// enabled on it. disp is nil on an API-only replica.
func startAPI(ctx context.Context, g *errgroup.Group, d *db.DB, cfg *config.Config, siteStore *sites.Store, disp *notify.Dispatcher) error {
	bus := events.NewBus(d.DSN)
	g.Go(func() error { bus.Run(ctx); return nil })

	public := http.NewServeMux()
	public.Handle(publicv1connect.NewStatusServiceHandler(rpc.NewPublic(d, bus, siteStore)))
	public.Handle(push.Path, push.New(d, &scheduler.Recorder{DB: d, Notify: disp}))
	serve(ctx, g, "public", cfg.Server.PublicPort, withCORS(rpc.WithSite(siteStore, public), cfg.Server.CORSOrigins))

	private, err := privateHandler(d, cfg, bus, siteStore)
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
func privateHandler(d *db.DB, cfg *config.Config, bus *events.Bus, siteStore *sites.Store) (http.Handler, error) {
	secret, keys := cfg.Server.InternalJWTSecret, cfg.Server.AdminAPIKeys
	private := http.NewServeMux()
	var editors *auth.Editors
	if secret == "" {
		log.Warn().Msg("server.internalJwtSecret is not set, so private dashboards and the config editor are disabled")
	} else {
		if err := checkSecret(secret); err != nil {
			return nil, err
		}
		sessions := session.New(d)
		editors = &auth.Editors{Secret: secret, Sessions: sessions}
		private.Handle(privatev1connect.NewPrivateStatusServiceHandler(
			rpc.NewPrivate(d, bus, siteStore, sessions),
			connect.WithInterceptors(auth.NewInterceptor(secret, sessions)),
		))
		private.Handle(privatev1connect.NewSessionServiceHandler(
			&rpc.Sessions{Store: sessions, Editors: editors},
			connect.WithInterceptors(auth.NewWebInterceptor(secret)),
		))
	}
	if secret == "" && len(keys) == 0 {
		return nil, nil
	}

	// The admin API isn't scoped to a site, so it skips WithSite.
	root := http.NewServeMux()
	root.Handle("/", rpc.WithSite(siteStore, private))
	root.Handle(adminv1connect.NewAdminServiceHandler(
		&admin.Service{DB: d, Alerting: cfg.Alerting, Sites: siteStore},
		connect.WithInterceptors(auth.NewAdminInterceptor(keys, editors)),
	))
	return root, nil
}

// minSecret matches the web app's check. Anyone with the secret can mint
// tokens for any session, so a short one is refused unless
// SEER_ALLOW_WEAK_SECRETS is set (development and demos).
const minSecret = 32

func checkSecret(secret string) error {
	if len(secret) >= minSecret {
		return nil
	}
	msg := fmt.Sprintf("server.internalJwtSecret is shorter than %d characters. Generate one with `openssl rand -base64 32`", minSecret)
	if envBool("SEER_ALLOW_WEAK_SECRETS", false) {
		log.Warn().Msg(msg + " (allowed by SEER_ALLOW_WEAK_SECRETS)")
		return nil
	}
	return errors.New(msg + ", or set SEER_ALLOW_WEAK_SECRETS=true (development only)")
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
