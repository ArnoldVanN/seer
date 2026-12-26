// Package subscribers sends the emails queued for a site's subscribers:
// confirmation emails, and the incident updates posted on the site. Like
// alerts, they're queued in Postgres and any worker sends them, but from a
// loop of their own, so a long backlog doesn't delay alerts.
package subscribers

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/statusupdate"
	"github.com/ArnoldVanN/argus/apps/server/internal/api/status"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/smtpmail"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/db"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/sites"
)

const (
	timeout      = 10 * time.Second
	maxAttempts  = 10
	pollInterval = 5 * time.Second
	// Servers limit the messages of one session, often to about 100.
	maxPerSession = 50
)

// Backoff after a failed send, as for alerts: 10s, doubling up to 10m.
var (
	firstBackoff = 10 * time.Second
	maxBackoff   = 10 * time.Minute
)

// mailSession is an open SMTP session, a *smtpmail.Conn outside tests.
type mailSession interface {
	Send(ctx context.Context, to []string, msg []byte) error
	Ready(ctx context.Context) error
	Close()
}

// Sender sends queued subscriber emails. It keeps one SMTP session open
// while emails are due, so an update to many subscribers doesn't connect
// once per email.
type Sender struct {
	db    *db.DB
	smtp  *config.SMTP
	sites *sites.Store
	// server.publicUrl, the base of the links of a site without hosts.
	publicURL string
	dial      func(ctx context.Context) (mailSession, error)
	wake      chan struct{}

	conn mailSession
	// Emails sent in conn.
	sent int
}

func New(d *db.DB, smtp *config.SMTP, st *sites.Store, publicURL string) *Sender {
	s := &Sender{db: d, smtp: smtp, sites: st, publicURL: publicURL, wake: make(chan struct{}, 1)}
	s.dial = func(ctx context.Context) (mailSession, error) {
		if s.smtp == nil {
			return nil, errors.New("smtp isn't configured")
		}
		c, err := smtpmail.Dial(ctx, *s.smtp)
		if err != nil {
			return nil, err
		}
		return c, nil
	}
	return s
}

// Wake makes Run look for emails now rather than at its next poll. Call it
// after committing new ones. A nil Sender, on an API-only replica, does
// nothing, and a worker sends them at its next poll.
func (s *Sender) Wake() {
	if s == nil {
		return
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run sends queued emails until ctx is done. A send in progress finishes
// first.
func (s *Sender) Run(ctx context.Context) {
	t := time.NewTicker(pollInterval)
	defer t.Stop()
	for {
		for ctx.Err() == nil {
			more, err := s.sendNext(ctx)
			if err != nil {
				log.Error().Err(err).Msg("send subscriber emails")
			}
			if !more || err != nil {
				break
			}
		}
		// Idle sessions are closed by the server anyway.
		s.closeSession()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.wake:
		}
	}
}

// session returns the open session if the server still answers on it, and
// otherwise a new one.
func (s *Sender) session(ctx context.Context) (mailSession, error) {
	if s.conn != nil && s.sent < maxPerSession && s.conn.Ready(ctx) == nil {
		return s.conn, nil
	}
	s.closeSession()
	c, err := s.dial(ctx)
	if err != nil {
		return nil, err
	}
	s.conn = c
	return c, nil
}

func (s *Sender) closeSession() {
	if s.conn != nil {
		s.conn.Close()
		s.conn, s.sent = nil, 0
	}
}

// claimQuery locks the oldest due email. An earlier email to the same
// subscriber holds it back while it's being retried, so updates arrive in
// order. One scheduled for later, such as a scheduled announcement's,
// doesn't.
const claimQuery = `
SELECT m.id, m.kind, m.status_update_id, m.attempts, s.site, s.email, s.token, s.confirmed_at IS NOT NULL
FROM subscriber_messages m JOIN subscribers s ON s.id = m.subscriber_id
WHERE m.next_attempt_at <= $1
  AND NOT EXISTS (
    SELECT 1 FROM subscriber_messages o
    WHERE o.subscriber_id = m.subscriber_id AND o.id < m.id
      AND (o.attempts > 0 OR o.next_attempt_at <= $1))
ORDER BY m.id LIMIT 1
FOR UPDATE OF m SKIP LOCKED`

// sendNext sends one email, holding its row lock while it does: if this
// worker dies mid-send, the lock goes with its connection and another worker
// retries. It reports whether to go on sending: false when nothing is due,
// or when the smtp server couldn't be reached, which the next emails would
// wait on too.
func (s *Sender) sendNext(ctx context.Context) (bool, error) {
	// Not cancelled on shutdown, so the send and its bookkeeping finish.
	ctx = context.WithoutCancel(ctx)
	tx, err := s.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	var (
		id              int64
		kind            string
		updateID        sql.NullInt64
		attempts        int
		site, to, token string
		confirmed       bool
	)
	err = tx.QueryRowContext(ctx, claimQuery, time.Now()).
		Scan(&id, &kind, &updateID, &attempts, &site, &to, &token, &confirmed)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	l := log.With().Int64("id", id).Str("kind", kind).Str("site", site).Logger()
	drop := func(why string) (bool, error) {
		l.Warn().Msg(why + ", dropping subscriber email")
		if _, err := tx.ExecContext(ctx, `DELETE FROM subscriber_messages WHERE id = $1`, id); err != nil {
			return false, err
		}
		return true, tx.Commit()
	}

	st, err := s.sites.ByKey(ctx, site)
	if err != nil {
		return false, err
	}
	if st == nil || !st.Subscribers.Email || st.Private {
		return drop("site no longer takes email subscribers")
	}
	base := st.URL(s.publicURL)
	sub := subscription{site: cmp.Or(st.UI.Title, st.Key), base: base, token: token}
	var m mailBody
	switch {
	case kind == "confirm" && !confirmed:
		m = sub.confirmEmail()
	case kind == "update" && confirmed && updateID.Valid:
		u, err := s.db.Ent.StatusUpdate.Query().
			Where(statusupdate.ID(int(updateID.Int64))).
			WithIncident().
			Only(ctx)
		if ent.IsNotFound(err) {
			return drop("status update no longer exists")
		}
		if err != nil {
			return false, err
		}
		// Checked again because the incident or the site's dashboards may
		// have changed since the email was queued, such as a scheduled
		// announcement moved to endpoints on private dashboards only.
		shown, err := status.PublicShows(ctx, s.db, st, u.Edges.Incident)
		if err != nil {
			return false, err
		}
		if !shown {
			return drop("the public status page no longer shows the incident")
		}
		m = sub.updateEmail(u.Edges.Incident, u)
	default:
		return drop("nothing to send")
	}

	from := ""
	if s.smtp != nil {
		from = s.smtp.From
	}
	raw := m.encode(from, to, id, time.Now())
	sctx, cancel := context.WithTimeout(ctx, timeout)
	var sendErr error
	unreachable := false
	if base == "" {
		sendErr = errors.New("the site has no hosts and server.publicUrl isn't set, so the email has no links")
	} else if c, err := s.session(sctx); err != nil {
		sendErr, unreachable = err, true
	} else {
		sendErr = c.Send(sctx, []string{to}, raw)
		switch {
		case sendErr == nil:
			s.sent++
		case !smtpmail.Rejected(sendErr):
			// A network error leaves the session unusable.
			s.closeSession()
			unreachable = true
		}
	}
	cancel()
	attempts++
	switch {
	case sendErr == nil:
		l.Info().Msg("subscriber email sent")
		_, err = tx.ExecContext(ctx, `DELETE FROM subscriber_messages WHERE id = $1`, id)
	case attempts >= maxAttempts:
		l.Error().Err(sendErr).Int("attempts", attempts).Msg("subscriber email failed too many times and was dropped")
		_, err = tx.ExecContext(ctx, `DELETE FROM subscriber_messages WHERE id = $1`, id)
	default:
		wait := min(firstBackoff<<(attempts-1), maxBackoff)
		l.Warn().Err(sendErr).Int("attempt", attempts).Dur("retryIn", wait).Msg("subscriber email failed")
		_, err = tx.ExecContext(ctx,
			`UPDATE subscriber_messages SET attempts = $2, next_attempt_at = $3, last_error = $4 WHERE id = $1`,
			id, attempts, time.Now().Add(wait), truncate(sendErr.Error(), 1000))
	}
	if err != nil {
		return false, err
	}
	return !unreachable, tx.Commit()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
