package secrets

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/ArnoldVanN/argus/apps/server/ent/replica"
	"github.com/ArnoldVanN/argus/apps/server/ent/secret"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/db"
)

const (
	HeartbeatInterval = 5 * time.Second
	// A replica missing heartbeats for this long no longer holds up a
	// rotation.
	LiveTimeout = 15 * time.Second
	// Rows of replicas that stopped without deregistering are deleted after
	// this long.
	staleAfter = time.Hour
)

// Replica heartbeats the fingerprint of this process's ARGUS_SECRETS_KEY.
// With Reencrypt, it also re-encrypts the secrets a previous key sealed,
// once every live replica has the current key, so no replica is left with
// secrets it can't decrypt.
type Replica struct {
	DB *db.DB
	// Nil without ARGUS_SECRETS_KEY.
	Secrets   *Store
	Reencrypt bool
	// HeartbeatInterval when zero.
	Interval time.Duration
}

// Run heartbeats until ctx is done, then deregisters.
func (r *Replica) Run(ctx context.Context) {
	id := uuid.NewString()
	host, _ := os.Hostname()
	interval := r.Interval
	if interval == 0 {
		interval = HeartbeatInterval
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	done := !r.Reencrypt || !r.Secrets.Rotating()
	for {
		if err := r.heartbeat(ctx, id, host); err != nil {
			if ctx.Err() == nil {
				log.Error().Err(err).Msg("replica heartbeat")
			}
		} else if !done {
			done = r.reencrypt(ctx)
		}
		select {
		case <-ctx.Done():
			_, err := r.DB.Ent.Replica.Delete().Where(replica.ID(id)).Exec(context.WithoutCancel(ctx))
			if err != nil {
				log.Error().Err(err).Msg("replica deregister")
			}
			return
		case <-t.C:
		}
	}
}

func (r *Replica) heartbeat(ctx context.Context, id, host string) error {
	now := time.Now()
	if err := r.DB.Ent.Replica.Create().
		SetID(id).SetHostname(host).SetKeyID(r.Secrets.KeyID()).SetLastHeartbeat(now).
		OnConflictColumns(replica.FieldID).
		UpdateLastHeartbeat().
		Exec(ctx); err != nil {
		return err
	}
	if !r.Reencrypt {
		return nil
	}
	_, err := r.DB.Ent.Replica.Delete().Where(replica.LastHeartbeatLT(now.Add(-staleAfter))).Exec(ctx)
	return err
}

// reencrypt reports whether the rotation is complete.
func (r *Replica) reencrypt(ctx context.Context) bool {
	st, err := r.Secrets.Status(ctx)
	if err != nil {
		log.Error().Err(err).Msg("secrets rotation status")
		return false
	}
	if st.Pending == 0 {
		if st.Unreadable > 0 {
			log.Warn().Int("unreadable", st.Unreadable).Msg("neither ARGUS_SECRETS_KEY nor ARGUS_SECRETS_KEY_PREVIOUS decrypts some secrets")
		}
		log.Info().Msg("every readable secret is encrypted with ARGUS_SECRETS_KEY, so ARGUS_SECRETS_KEY_PREVIOUS can be unset")
		return true
	}
	if st.ReplicasOnKey < st.Replicas {
		return false
	}
	_, err = r.DB.TryRun(ctx, db.LockSecretsRotate, func(ctx context.Context) error {
		n, err := r.Secrets.Rotate(ctx)
		log.Info().Int("reencrypted", n).Msg("re-encrypted secrets with the new ARGUS_SECRETS_KEY")
		return err
	})
	if err != nil {
		log.Error().Err(err).Msg("secrets rotation")
	}
	// The next status confirms that no secret is left on a previous key.
	return false
}

// Status is the progress of a ARGUS_SECRETS_KEY rotation.
type Status struct {
	// Live replicas, and those of them that have this replica's key.
	Replicas, ReplicasOnKey int
	// Secrets that a previous key sealed.
	Pending int
	// Secrets that neither ARGUS_SECRETS_KEY nor a previous key decrypts.
	Unreadable int
}

func (s *Store) Status(ctx context.Context) (Status, error) {
	if s == nil {
		return Status{}, ErrNoKey
	}
	var st Status
	live, err := s.db.Ent.Replica.Query().
		Where(replica.LastHeartbeatGT(time.Now().Add(-LiveTimeout))).
		Select(replica.FieldKeyID).Strings(ctx)
	if err != nil {
		return st, err
	}
	st.Replicas = len(live)
	for _, k := range live {
		if k == s.keyID {
			st.ReplicasOnKey++
		}
	}
	rows, err := s.db.Ent.Secret.Query().All(ctx)
	if err != nil {
		return st, err
	}
	for _, r := range rows {
		switch _, current, err := s.openAny(r.Site, r.Name, r.Value); {
		case err != nil:
			st.Unreadable++
		case !current:
			st.Pending++
		}
	}
	return st, nil
}

// Rotate encrypts every secret that a previous key sealed with the current
// key, and returns how many it re-encrypted. Replicas that only have a
// previous key can't read those secrets afterwards. Secrets that no key
// decrypts are left as they are.
func (s *Store) Rotate(ctx context.Context) (int, error) {
	if s == nil {
		return 0, ErrNoKey
	}
	if !s.Rotating() {
		return 0, errors.New("ARGUS_SECRETS_KEY_PREVIOUS isn't set, so no secret is sealed with a previous key")
	}
	rows, err := s.db.Ent.Secret.Query().All(ctx)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, r := range rows {
		v, current, err := s.openAny(r.Site, r.Name, r.Value)
		if err != nil || current {
			continue
		}
		sealed, err := s.seal(r.Site, r.Name, v)
		if err != nil {
			return done, err
		}
		// Matching the old value skips a secret replaced since the query,
		// which Set already sealed with the current key.
		n, err := s.db.Ent.Secret.Update().
			Where(secret.ID(r.ID), secret.Value(r.Value)).
			SetValue(sealed).SetUpdatedAt(r.UpdatedAt).
			Save(ctx)
		if err != nil {
			return done, err
		}
		done += n
	}
	return done, nil
}
