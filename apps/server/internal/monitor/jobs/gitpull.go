package jobs

import (
	"context"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	"github.com/ArnoldVanN/seer/apps/server/internal/config"
	"github.com/ArnoldVanN/seer/apps/server/internal/gitops"
	"github.com/ArnoldVanN/seer/apps/server/internal/store/db"
)

// PullInterval is how often the GitOps repository is checked for a new
// commit.
const PullInterval = time.Minute

// RunGitPull pulls the GitOps repository's file on whichever replica gets
// the lock, then syncs the config. The sync runs on every pull, not only
// when the file changed: a sync that failed, or that a replica with an older
// config generation skipped during a rollout, is retried until it applies.
func RunGitPull(ctx context.Context, d *db.DB, local *config.Config, repo *gitops.Repo, generation int64, replicaID string) {
	t := time.NewTicker(PullInterval)
	defer t.Stop()
	pull := func() {
		jctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		_, err := d.TryRun(jctx, db.LockGitPull, func(ctx context.Context) error {
			if _, err := repo.Pull(ctx); err != nil {
				return err
			}
			return syncConfig(ctx, d, local, generation, replicaID, zerolog.DebugLevel)
		})
		if err != nil && ctx.Err() == nil {
			log.Error().Err(err).Str("repo", repo.Config().Repo).Msg("gitops pull failed")
		}
	}
	for {
		pull()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
