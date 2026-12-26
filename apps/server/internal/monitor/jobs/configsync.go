// Package jobs holds the cluster-wide singleton jobs. Each runs under its own
// advisory lock, so any replica can run it and only one does at a time.
package jobs

import (
	"context"
	stdsql "database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"entgo.io/ent/dialect/sql"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/alerttarget"
	"github.com/ArnoldVanN/argus/apps/server/ent/dashboard"
	"github.com/ArnoldVanN/argus/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/argus/apps/server/ent/maintenancewindow"
	"github.com/ArnoldVanN/argus/apps/server/ent/site"
	"github.com/ArnoldVanN/argus/apps/server/internal/audit"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/gitops"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/db"
)

// SyncConfig writes the sites, endpoints, dashboards, maintenance windows
// and alert targets of the local config and the GitOps repositories' files
// to the DB, which is what workers and the API read, so all replicas agree even
// mid-rollout.
//
// generation orders configs (the Helm chart passes the release revision).
// A config with a higher generation wins; an equal generation with a different
// hash also wins, so without generations the most recently started replica's
// config applies. Older replicas never overwrite a newer config.
func SyncConfig(ctx context.Context, d *db.DB, local *config.Config, generation int64, replicaID string) error {
	return syncConfig(ctx, d, local, generation, replicaID, false)
}

// syncConfig with periodic is the GitOps pull's sync, which runs every
// minute. It logs a config that's already synced at debug level. It skips a
// config that has nothing from a repository while the database has nothing
// from one either, since the replica's startup sync already applied it.
// Replicas with different config files would otherwise overwrite each other's
// config every minute.
func syncConfig(ctx context.Context, d *db.DB, local *config.Config, generation int64, replicaID string, periodic bool) error {
	quiet := zerolog.InfoLevel
	if periodic {
		quiet = zerolog.DebugLevel
	}
	return d.WithLock(ctx, db.LockConfigSync, func(ctx context.Context) error {
		cfg, err := gitops.Build(ctx, d, local)
		if err != nil {
			return err
		}
		if periodic && len(cfg.Origin) == 0 {
			synced, err := fromRepos(ctx, d)
			if err != nil || !synced {
				return err
			}
		}
		cur, err := d.Ent.ConfigVersion.Query().Order(ent.Desc("id")).First(ctx)
		if err != nil && !ent.IsNotFound(err) {
			return err
		}
		if cur != nil {
			switch {
			case cur.Hash == cfg.Hash:
				log.WithLevel(quiet).Str("hash", short(cfg.Hash)).Msg("config already synced")
				return nil
			case generation < cur.Generation:
				log.Warn().Int64("ours", generation).Int64("synced", cur.Generation).
					Msg("a newer config generation is already synced; not applying ours")
				return nil
			}
		}

		tx, err := d.Ent.Tx(ctx)
		if err != nil {
			return err
		}
		if err := applyAudited(ctx, tx, cfg); err != nil {
			tx.Rollback() //nolint:errcheck
			return err
		}
		if err := tx.ConfigVersion.Create().
			SetHash(cfg.Hash).SetGeneration(generation).SetAppliedBy(replicaID).
			Exec(ctx); err != nil {
			tx.Rollback() //nolint:errcheck
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		log.Info().Str("hash", short(cfg.Hash)).Int64("generation", generation).
			Int("sites", len(cfg.Sites)).Int("endpoints", len(cfg.Endpoints)).Int("dashboards", len(cfg.Dashboards)).
			Msg("config synced")
		return nil
	})
}

// fromRepos reports whether the database has a config row from a GitOps
// repository.
func fromRepos(ctx context.Context, d *db.DB) (bool, error) {
	for _, exist := range []func(context.Context) (bool, error){
		d.Ent.Site.Query().Where(site.OriginNEQ("")).Exist,
		d.Ent.Dashboard.Query().Where(dashboard.OriginNEQ("")).Exist,
		d.Ent.Endpoint.Query().Where(endpoint.OriginNEQ("")).Exist,
		d.Ent.MaintenanceWindow.Query().Where(maintenancewindow.OriginNEQ("")).Exist,
		d.Ent.AlertTarget.Query().Where(alerttarget.OriginNEQ("")).Exist,
	} {
		if ok, err := exist(ctx); ok || err != nil {
			return ok, err
		}
	}
	return false, nil
}

// applyAudited applies cfg and records what it changed in the audit log.
func applyAudited(ctx context.Context, tx *ent.Tx, cfg *config.Config) error {
	before, err := audit.LoadConfigRows(ctx, tx.Client())
	if err != nil {
		return err
	}
	if err := apply(ctx, tx, cfg); err != nil {
		return err
	}
	after, err := audit.LoadConfigRows(ctx, tx.Client())
	if err != nil {
		return err
	}
	sources, err := tx.GitSource.Query().All(ctx)
	if err != nil {
		return err
	}
	repos := map[string]string{}
	for _, s := range sources {
		repos[s.Key] = s.Repo
	}
	return audit.Record(ctx, tx.Client(), audit.ConfigChanges(before, after, repos)...)
}

func apply(ctx context.Context, tx *ent.Tx, cfg *config.Config) error {
	// Every upsert only overwrites a config row. On a key the write API owns
	// it updates nothing, and ent reports that as sql.ErrNoRows.
	keys := map[string]bool{}
	for _, e := range cfg.Endpoints {
		ref := config.Ref(e.Site, e.Key)
		keys[ref] = true
		spec, err := json.Marshal(e)
		if err != nil {
			return err
		}
		err = tx.Endpoint.Create().
			SetKey(e.Key).
			SetName(e.Name).
			SetType(e.Type).
			SetIntervalSeconds(max(1, int(e.Interval.D().Seconds()))).
			SetEnabled(e.IsEnabled()).
			SetPaused(e.Paused).
			SetSpec(spec).
			SetSite(e.Site).
			SetOrigin(cfg.OriginOf(config.KindEndpoint, ref)).
			SetSource(endpoint.SourceConfig).
			OnConflict(
				sql.ConflictColumns(endpoint.FieldSite, endpoint.FieldKey),
				sql.ResolveWithNewValues(),
				db.StampResume(),
				sql.UpdateWhere(sql.EQ(endpoint.FieldSource, endpoint.SourceConfig.String())),
			).
			Exec(ctx)
		if errors.Is(err, stdsql.ErrNoRows) {
			log.Warn().Str("endpoint", ref).Msg("endpoint key is owned by the API, skipping the config's version")
			continue
		}
		if err != nil {
			return fmt.Errorf("upsert endpoint %s: %w", ref, err)
		}
	}
	// Endpoints removed from the config are disabled rather than deleted so
	// their history survives a typo or a temporary removal.
	rows, err := tx.Endpoint.Query().Where(endpoint.SourceEQ(endpoint.SourceConfig)).Select(endpoint.FieldID, endpoint.FieldSite, endpoint.FieldKey).All(ctx)
	if err != nil {
		return err
	}
	var gone []int
	for _, r := range rows {
		if !keys[config.Ref(r.Site, r.Key)] {
			gone = append(gone, r.ID)
		}
	}
	if _, err := tx.Endpoint.Update().Where(endpoint.IDIn(gone...)).SetEnabled(false).Save(ctx); err != nil {
		return err
	}

	dkeys := map[string]bool{}
	for i, dsh := range cfg.Dashboards {
		ref := config.Ref(dsh.Site, dsh.Key)
		dkeys[ref] = true
		err := tx.Dashboard.Create().
			SetKey(dsh.Key).
			SetTitle(dsh.Title).
			SetVisibility(dashboard.Visibility(dsh.Visibility)).
			SetPosition(i).
			SetSections(db.ToSchemaSections(dsh.Sections)).
			SetTopLevelEndpoints(dsh.TopLevelEndpoints).
			SetAllowedGroups(dsh.AllowedGroups).
			SetSite(dsh.Site).
			SetDescription(dsh.Description).
			SetDefaultRange(dsh.DefaultRange).
			SetCustomCSS(dsh.CustomCSS).
			SetUnlisted(dsh.Unlisted).
			SetOrigin(cfg.OriginOf(config.KindDashboard, ref)).
			SetSource(dashboard.SourceConfig).
			OnConflict(
				sql.ConflictColumns(dashboard.FieldSite, dashboard.FieldKey),
				sql.ResolveWithNewValues(),
				sql.UpdateWhere(sql.EQ(dashboard.FieldSource, dashboard.SourceConfig.String())),
			).
			Exec(ctx)
		if errors.Is(err, stdsql.ErrNoRows) {
			log.Warn().Str("dashboard", ref).Msg("dashboard key is owned by the API, skipping the config's version")
			continue
		}
		if err != nil {
			return fmt.Errorf("upsert dashboard %s: %w", ref, err)
		}
	}
	drows, err := tx.Dashboard.Query().Where(dashboard.SourceEQ(dashboard.SourceConfig)).Select(dashboard.FieldID, dashboard.FieldSite, dashboard.FieldKey).All(ctx)
	if err != nil {
		return err
	}
	var dgone []int
	for _, r := range drows {
		if !dkeys[config.Ref(r.Site, r.Key)] {
			dgone = append(dgone, r.ID)
		}
	}
	if _, err := tx.Dashboard.Delete().Where(dashboard.IDIn(dgone...)).Exec(ctx); err != nil {
		return err
	}
	if err := applyMaintenance(ctx, tx, cfg); err != nil {
		return err
	}
	if err := applyTargets(ctx, tx, cfg); err != nil {
		return err
	}
	return applySites(ctx, tx, cfg)
}

func applyMaintenance(ctx context.Context, tx *ent.Tx, cfg *config.Config) error {
	mkeys := map[string]bool{}
	for _, m := range cfg.Maintenance {
		ref := config.Ref(m.Site, m.Key)
		mkeys[ref] = true
		spec, err := json.Marshal(m)
		if err != nil {
			return err
		}
		err = tx.MaintenanceWindow.Create().
			SetKey(m.Key).
			SetSpec(spec).
			SetSite(m.Site).
			SetOrigin(cfg.OriginOf(config.KindMaintenance, ref)).
			SetSource(maintenancewindow.SourceConfig).
			OnConflict(
				sql.ConflictColumns(maintenancewindow.FieldSite, maintenancewindow.FieldKey),
				sql.ResolveWithNewValues(),
				sql.UpdateWhere(sql.EQ(maintenancewindow.FieldSource, maintenancewindow.SourceConfig.String())),
			).
			Exec(ctx)
		if errors.Is(err, stdsql.ErrNoRows) {
			log.Warn().Str("maintenance", ref).Msg("maintenance key is owned by the API, skipping the config's version")
			continue
		}
		if err != nil {
			return fmt.Errorf("upsert maintenance %s: %w", ref, err)
		}
	}
	rows, err := tx.MaintenanceWindow.Query().Where(maintenancewindow.SourceEQ(maintenancewindow.SourceConfig)).Select(maintenancewindow.FieldID, maintenancewindow.FieldSite, maintenancewindow.FieldKey).All(ctx)
	if err != nil {
		return err
	}
	var gone []int
	for _, r := range rows {
		if !mkeys[config.Ref(r.Site, r.Key)] {
			gone = append(gone, r.ID)
		}
	}
	_, err = tx.MaintenanceWindow.Delete().Where(maintenancewindow.IDIn(gone...)).Exec(ctx)
	return err
}

func applyTargets(ctx context.Context, tx *ent.Tx, cfg *config.Config) error {
	keys := map[string]bool{}
	for _, t := range cfg.AlertTargets {
		ref := config.Ref(t.Site, t.Key)
		keys[ref] = true
		spec, err := json.Marshal(t)
		if err != nil {
			return err
		}
		err = tx.AlertTarget.Create().
			SetKey(t.Key).
			SetSpec(spec).
			SetSite(t.Site).
			SetOrigin(cfg.OriginOf(config.KindAlertTarget, ref)).
			SetSource(alerttarget.SourceConfig).
			OnConflict(
				sql.ConflictColumns(alerttarget.FieldSite, alerttarget.FieldKey),
				sql.ResolveWithNewValues(),
				sql.UpdateWhere(sql.EQ(alerttarget.FieldSource, alerttarget.SourceConfig.String())),
			).
			Exec(ctx)
		if errors.Is(err, stdsql.ErrNoRows) {
			log.Warn().Str("target", ref).Msg("alert target key is owned by the API, skipping the config's version")
			continue
		}
		if err != nil {
			return fmt.Errorf("upsert alert target %s: %w", ref, err)
		}
	}
	rows, err := tx.AlertTarget.Query().Where(alerttarget.SourceEQ(alerttarget.SourceConfig)).Select(alerttarget.FieldID, alerttarget.FieldSite, alerttarget.FieldKey).All(ctx)
	if err != nil {
		return err
	}
	var gone []int
	for _, r := range rows {
		if !keys[config.Ref(r.Site, r.Key)] {
			gone = append(gone, r.ID)
		}
	}
	_, err = tx.AlertTarget.Delete().Where(alerttarget.IDIn(gone...)).Exec(ctx)
	return err
}

func applySites(ctx context.Context, tx *ent.Tx, cfg *config.Config) error {
	skeys := make([]string, 0, len(cfg.Sites))
	for i, st := range cfg.Sites {
		skeys = append(skeys, st.Key)
		ui, err := json.Marshal(st.OwnUI)
		if err != nil {
			return err
		}
		dashboards := st.Dashboards
		if st.AllDashboards {
			dashboards = nil
		}
		var repo []byte
		if st.GitOps != nil {
			g := *st.GitOps
			// The row isn't encrypted. gitops.Repos reads a token that isn't
			// a ${secret:NAME} reference from the config files instead.
			if !config.OneSecretRef(g.Token) {
				g.Token = ""
			}
			if repo, err = json.Marshal(g); err != nil {
				return err
			}
		}
		subs, err := st.Subscribers.Stored()
		if err != nil {
			return err
		}
		err = tx.Site.Create().
			SetKey(st.Key).
			SetPosition(i).
			SetHosts(st.Hosts).
			SetDashboards(dashboards).
			SetAllDashboards(st.AllDashboards).
			SetTopLevelDashboards(st.TopLevelDashboards).
			SetPrivate(st.Private).
			SetAllowedGroups(st.AllowedGroups).
			SetPublicOnly(st.PublicOnly).
			SetUI(ui).
			SetGitops(repo).
			SetSubscribers(subs).
			SetOrigin(cfg.OriginOf(config.KindSite, st.Key)).
			SetSource(site.SourceConfig).
			OnConflict(
				sql.ConflictColumns(site.FieldKey),
				sql.ResolveWithNewValues(),
				sql.UpdateWhere(sql.EQ(site.FieldSource, site.SourceConfig.String())),
			).
			Exec(ctx)
		if errors.Is(err, stdsql.ErrNoRows) {
			log.Warn().Str("site", st.Key).Msg("site key is owned by the API; skipping the config's version")
			continue
		}
		if err != nil {
			return fmt.Errorf("upsert site %s: %w", st.Key, err)
		}
	}
	// The incidents of a site removed from the config are kept, so adding the
	// site back restores its history. The admin API deletes them when it
	// creates a site with the same key.
	_, err := tx.Site.Delete().
		Where(site.SourceEQ(site.SourceConfig), site.KeyNotIn(skeys...)).
		Exec(ctx)
	return err
}

func short(h string) string { return h[:min(12, len(h))] }
