// Command argus runs the status checker and API.
//
//	argus all       API + worker in one process (homelab, compose)
//	argus api       public + private Connect APIs
//	argus worker    runs checks for the endpoints it owns
//	argus migrate   applies database migrations and exits
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"golang.org/x/sync/errgroup"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/gitops"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/jobs"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/notify"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/scheduler"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/subscribers"
	"github.com/ArnoldVanN/argus/apps/server/internal/secrets"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/db"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/sites"
)

var version = "dev"

func main() {
	setupLogging()

	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd := os.Args[1]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	configPath := fs.String("config", envOr("ARGUS_CONFIG", "argus.yaml"), "path to the config file")
	migrate := fs.Bool("migrate", envBool("ARGUS_MIGRATE_ON_START", true), "apply migrations on startup")
	fs.Parse(os.Args[2:]) //nolint:errcheck // ExitOnError

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var err error
	switch cmd {
	case "all":
		err = run(ctx, *configPath, *migrate, true, true)
	case "api":
		err = run(ctx, *configPath, *migrate, true, false)
	case "worker":
		err = run(ctx, *configPath, *migrate, false, true)
	case "migrate":
		err = runMigrate(ctx, *configPath)
	case "version":
		fmt.Println(version)
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		log.Fatal().Err(err).Msg(cmd + " failed")
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: argus <all|api|worker|migrate|version> [-config argus.yaml] [-migrate=false]")
}

func setupLogging() {
	zerolog.TimeFieldFormat = time.RFC3339
	if lvl, err := zerolog.ParseLevel(envOr("ARGUS_LOG_LEVEL", "info")); err == nil {
		zerolog.SetGlobalLevel(lvl)
	}
	if os.Getenv("ARGUS_LOG_FORMAT") == "console" {
		log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stderr})
	}
}

// runMigrate only needs a DSN, so the config file is optional: the Helm
// pre-upgrade Job runs before the new ConfigMap exists.
func runMigrate(ctx context.Context, configPath string) error {
	dsn := os.Getenv("ARGUS_DB_DSN")
	if cfg, err := config.Load(configPath); err == nil {
		dsn = cfg.Storage.DSN
	} else if !errors.Is(err, os.ErrNotExist) || dsn == "" {
		return err
	}
	d, err := db.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Migrate(ctx)
}

// openSecrets doesn't check ARGUS_SECRETS_KEY_PREVIOUS's length, so a weak
// key can be rotated away from.
func openSecrets(d *db.DB) (*secrets.Store, error) {
	key, previous := os.Getenv("ARGUS_SECRETS_KEY"), os.Getenv("ARGUS_SECRETS_KEY_PREVIOUS")
	if key == "" && previous != "" {
		return nil, errors.New("ARGUS_SECRETS_KEY_PREVIOUS is set without ARGUS_SECRETS_KEY. Set ARGUS_SECRETS_KEY to the new key")
	}
	if key != "" {
		if err := checkSecret("ARGUS_SECRETS_KEY", key); err != nil {
			return nil, err
		}
	}
	return secrets.New(d, key, previous)
}

func run(ctx context.Context, configPath string, migrate, api, worker bool) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}
	d, err := db.Open(ctx, cfg.Storage.DSN)
	if err != nil {
		return err
	}
	defer d.Close()

	if migrate {
		if err := d.Migrate(ctx); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}

	sec, err := openSecrets(d)
	if err != nil {
		return err
	}
	if !sec.Enabled() {
		log.Info().Msg("ARGUS_SECRETS_KEY is not set, so ${secret:NAME} references can't be resolved and the editor stores credentials unencrypted")
	} else if os.Getenv("ARGUS_SECRETS_KEY_PREVIOUS") != "" {
		log.Info().Msg("ARGUS_SECRETS_KEY_PREVIOUS is set, so secrets encrypted with it stay readable. Argus re-encrypts them once every replica has the new ARGUS_SECRETS_KEY")
	}

	host, _ := os.Hostname()
	generation, _ := strconv.ParseInt(os.Getenv("ARGUS_CONFIG_GENERATION"), 10, 64)
	if err := jobs.SyncConfig(ctx, d, cfg, generation, host); err != nil {
		return fmt.Errorf("config sync: %w", err)
	}

	g, ctx := errgroup.WithContext(ctx)
	rep := &secrets.Replica{DB: d, Secrets: sec, Reencrypt: worker}
	g.Go(func() error { rep.Run(ctx); return nil })
	siteStore := sites.New(d, cfg.UI)
	serve(ctx, g, "ops", cfg.Server.OpsPort, opsHandler(d, siteStore))

	// Nil on an API-only replica: pings recorded there and subscriber
	// emails are queued for the workers to send.
	var (
		disp *notify.Dispatcher
		mail *subscribers.Sender
	)
	if worker {
		disp, mail = startWorker(ctx, g, d, cfg, sec, siteStore)
		// Always, since the admin API can add a site with a repository.
		repos := gitops.New(d, cfg, sec)
		g.Go(func() error { jobs.RunGitPull(ctx, d, cfg, repos, generation, host); return nil })
	}
	if api {
		if err := startAPI(ctx, g, d, cfg, siteStore, disp, mail, sec); err != nil {
			return err
		}
	}

	log.Info().Str("version", version).Bool("api", api).Bool("worker", worker).Bool("restrictedNetwork", cfg.Server.Network.Restricted).Msg("argus started")
	return g.Wait()
}

func startWorker(ctx context.Context, g *errgroup.Group, d *db.DB, cfg *config.Config, sec *secrets.Store, siteStore *sites.Store) (*notify.Dispatcher, *subscribers.Sender) {
	// Validated when the config loaded.
	guard, _ := cfg.Server.Network.Guard()
	disp := notify.New(d, cfg.SMTP)
	disp.Secrets = sec
	disp.Guard = guard
	mail := subscribers.New(d, cfg.SMTP, siteStore, cfg.Server.PublicURL)
	w := scheduler.NewWorker(d, &scheduler.Recorder{DB: d, Notify: disp})
	w.Secrets = sec
	w.Guard = guard
	g.Go(func() error { return w.Run(ctx) })
	g.Go(func() error { disp.Run(ctx); return nil })
	g.Go(func() error { mail.Run(ctx); return nil })
	g.Go(func() error {
		jobs.RunPeriodic(ctx, d, cfg.Storage.Retention, scheduler.LiveTimeout)
		return nil
	})
	return disp, mail
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envBool(k string, def bool) bool {
	if v, err := strconv.ParseBool(os.Getenv(k)); err == nil {
		return v
	}
	return def
}
