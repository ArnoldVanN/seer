// Package session keeps signed-in viewers' sessions in Postgres, so they can
// be revoked. The web app's cookie holds a random ID, and only its SHA-256 is
// stored.
package session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	entsession "github.com/ArnoldVanN/argus/apps/server/ent/session"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/db"
)

const (
	// DefaultTTL is how long a session lasts from sign-in unless
	// server.sessionTtl sets it.
	DefaultTTL = 8 * time.Hour
	// last_seen_at is only written this often, not on every call.
	touchEvery = 5 * time.Minute
	// Longer user agents are truncated.
	maxUserAgent = 512
)

// ErrInvalid means the session doesn't exist, expired or was revoked.
var ErrInvalid = errors.New("session expired or revoked")

type Store struct {
	db *db.DB
	// How long a session lasts from sign-in.
	TTL time.Duration
}

func New(d *db.DB) *Store {
	return &Store{db: d, TTL: DefaultTTL}
}

// Hash is what the sessions table is keyed by.
func Hash(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

// User is who a session is for. Email and Username are optional.
type User struct {
	Subject  string
	Name     string
	Email    string
	Username string
	Groups   []string
}

// Create starts a session and returns its ID, which only the caller sees.
func (s *Store) Create(ctx context.Context, u User, userAgent, ip string) (string, *ent.Session, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	id := base64.RawURLEncoding.EncodeToString(b)
	if len(userAgent) > maxUserAgent {
		userAgent = userAgent[:maxUserAgent]
	}
	sess, err := s.db.Ent.Session.Create().
		SetID(Hash(id)).
		SetSubject(u.Subject).
		SetName(u.Name).
		SetEmail(u.Email).
		SetUsername(u.Username).
		SetGroups(u.Groups).
		SetUserAgent(userAgent).
		SetIP(ip).
		SetExpiresAt(time.Now().Add(s.TTL)).
		Save(ctx)
	if err != nil {
		return "", nil, err
	}
	return id, sess, nil
}

// Active returns the session for id, or ErrInvalid.
func (s *Store) Active(ctx context.Context, id string) (*ent.Session, error) {
	if id == "" {
		return nil, ErrInvalid
	}
	h := Hash(id)
	now := time.Now()
	sess, err := s.db.Ent.Session.Query().
		Where(entsession.ID(h), entsession.RevokedAtIsNil(), entsession.ExpiresAtGT(now)).
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrInvalid
	}
	if err != nil {
		return nil, err
	}
	if now.Sub(sess.LastSeenAt) > touchEvery {
		if err := s.db.Ent.Session.UpdateOneID(h).SetLastSeenAt(now).Exec(ctx); err != nil {
			return nil, err
		}
	}
	return sess, nil
}

// Revoke revokes the session for id. An unknown, expired or already revoked
// session is not an error.
func (s *Store) Revoke(ctx context.Context, id string) error {
	return s.db.Ent.Session.Update().
		Where(entsession.ID(Hash(id)), entsession.RevokedAtIsNil()).
		SetRevokedAt(time.Now()).
		Exec(ctx)
}

// ActiveFor returns subject's active sessions, newest first.
func (s *Store) ActiveFor(ctx context.Context, subject string) ([]*ent.Session, error) {
	return s.db.Ent.Session.Query().
		Where(entsession.Subject(subject), entsession.RevokedAtIsNil(), entsession.ExpiresAtGT(time.Now())).
		Order(ent.Desc(entsession.FieldCreatedAt)).
		All(ctx)
}

// ActiveCounts returns the number of active sessions per subject.
func (s *Store) ActiveCounts(ctx context.Context) (map[string]int, error) {
	var rows []struct {
		Subject string `json:"subject"`
		Count   int    `json:"count"`
	}
	err := s.db.Ent.Session.Query().
		Where(entsession.RevokedAtIsNil(), entsession.ExpiresAtGT(time.Now())).
		GroupBy(entsession.FieldSubject).
		Aggregate(ent.Count()).
		Scan(ctx, &rows)
	if err != nil {
		return nil, err
	}
	counts := make(map[string]int, len(rows))
	for _, r := range rows {
		counts[r.Subject] = r.Count
	}
	return counts, nil
}

// RevokeSubject revokes every active session of subject and returns how many
// there were.
func (s *Store) RevokeSubject(ctx context.Context, subject string) (int, error) {
	return s.db.Ent.Session.Update().
		Where(entsession.Subject(subject), entsession.RevokedAtIsNil(), entsession.ExpiresAtGT(time.Now())).
		SetRevokedAt(time.Now()).
		Save(ctx)
}
