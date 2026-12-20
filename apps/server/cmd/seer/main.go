// Command seer runs the status checker and API.
//
//	seer all       API + worker in one process (homelab, compose)
//	seer api       public + private Connect APIs
//	seer worker    runs checks for the endpoints it owns
//	seer migrate   applies database migrations and exits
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

	"github.com/ArnoldVanN/seer/apps/server/internal/config"
	"github.com/ArnoldVanN/seer/apps/server/internal/gitops"
	"github.com/ArnoldVanN/seer/apps/server/internal/monitor/jobs"
	"github.com/ArnoldVanN/seer/apps/server/internal/monitor/notify"
	"github.com/ArnoldVanN/seer/apps/server/internal/monitor/subscribers"
	"github.com/ArnoldVanN/seer/apps/server/internal/monitor/scheduler"
	"github.com/ArnoldVanN/seer/apps/server/internal/secrets"
	"github.com/ArnoldVanN/seer/apps/server/internal/store/db"
	"github.com/ArnoldVanN/seer/apps/server/internal/store/sites"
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
	configPath := fs.String("config", envOr("SEER_CONFIG", "seer.yaml"), "path to the config file")
	migrate := fs.Bool("migrate", envBool("SEER_MIGRATE_ON_START", true), "apply migrations on startup")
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
	fmt.Fprintln(os.Stderr, "usage: seer <all|api|worker|migrate|version> [-config seer.yaml] [-migrate=false]")
}

func setupLogging() {
	zerolog.TimeFieldFormat = time.RFC3339
	if lvl, err := zerolog.ParseLevel(envOr("SEER_LOG_LEVEL", "info")); err == nil {
		zerolog.SetGlobalLevel(lvl)
	}
	if os.Getenv("SEER_LOG_FORMAT") == "console" {
		log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stderr})
	}
}

// runMigrate only needs a DSN, so the config file is optional: the Helm
// pre-upgrade Job runs before the new ConfigMap exists.
func runMigrate(ctx context.Context, configPath string) error {
	dsn := os.Getenv("SEER_DB_DSN")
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

	key := os.Getenv("SEER_SECRETS_KEY")
	if key != "" {
		if err := checkSecret("SEER_SECRETS_KEY", key); err != nil {
			return err
		}
	}
	sec, err := secrets.New(d, key)
	if err != nil {
		return err
	}
	if !sec.Enabled() {
		log.Info().Msg("SEER_SECRETS_KEY is not set, so ${secret:NAME} references can't be resolved and the editor stores credentials unencrypted")
	}

	host, _ := os.Hostname()
	generation, _ := strconv.ParseInt(os.Getenv("SEER_CONFIG_GENERATION"), 10, 64)
	if err := jobs.SyncConfig(ctx, d, cfg, generation, host); err != nil {
		return fmt.Errorf("config sync: %w", err)
	}

	g, ctx := errgroup.WithContext(ctx)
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

	log.Info().Str("version", version).Bool("api", api).Bool("worker", worker).Bool("restrictedNetwork", cfg.Server.Network.Restricted).Msg("seer started")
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
