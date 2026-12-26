package jobs

import (
	"context"
	"time"

	"github.com/rs/zerolog/log"
	"golang.org/x/sync/errgroup"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/gitops"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/db"
)

// PullInterval is how often the GitOps repositories are checked for a new
// commit.
const PullInterval = time.Minute

// pullTimeout bounds one repository's pull, and pullsTimeout the pulls of
// the sites' repositories together. The sync after them gets its own
// syncTimeout, so slow git hosts can't keep it from applying.
const (
	pullTimeout  = 45 * time.Second
	pullsTimeout = 90 * time.Second
	syncTimeout  = 2 * time.Minute
)

// RunGitPull pulls the GitOps repositories' files on whichever replica gets
// the lock, then syncs the config. The deployment's repository is pulled and
// synced first, since it can define sites and their repositories. A
// repository that fails to pull keeps its last file and doesn't hold back
// the others.
//
// The sync runs on every tick, not only when a file changed: a sync that
// failed, or that a replica with an older config generation skipped during
// a rollout, is retried until it applies, and a site whose repository was
// removed or that was deleted loses the repository's items. Without anything
// from a repository, in the config or the database, the sync does nothing.
func RunGitPull(ctx context.Context, d *db.DB, local *config.Config, repos *gitops.Repos, generation int64, replicaID string) {
	t := time.NewTicker(PullInterval)
	defer t.Stop()
	pull := func(ctx context.Context, r *gitops.Repo) {
		ctx, cancel := context.WithTimeout(ctx, pullTimeout)
		defer cancel()
		if _, err := r.Pull(ctx); err != nil && ctx.Err() == nil {
			log.Error().Err(err).Str("source", r.Key()).Str("repo", r.Config().Repo).Msg("gitops pull failed")
		}
	}
	sync := func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, syncTimeout)
		defer cancel()
		return syncConfig(ctx, d, local, generation, replicaID, true)
	}
	tick := func() {
		_, err := d.TryRun(ctx, db.LockGitPull, func(ctx context.Context) error {
			if r := repos.Deployment(); r != nil {
				pull(ctx, r)
				if err := sync(ctx); err != nil {
					return err
				}
			}
			sites, err := repos.Sites(ctx)
			if err != nil {
				return err
			}
			// At once, so a slow git host doesn't hold back the others.
			pctx, cancel := context.WithTimeout(ctx, pullsTimeout)
			defer cancel()
			var g errgroup.Group
			g.SetLimit(8)
			for _, r := range sites {
				g.Go(func() error { pull(pctx, r); return nil })
			}
			g.Wait() //nolint:errcheck
			return sync(ctx)
		})
		if err != nil && ctx.Err() == nil {
			log.Error().Err(err).Msg("gitops sync failed")
		}
	}
	for {
		tick()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
