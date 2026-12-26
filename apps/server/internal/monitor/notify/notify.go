// Package notify sends alert notifications. Events are queued in the
// notifications table, in the same transaction as the state change that
// caused them, which exactly one worker wins. Every worker then sends from
// that table, so an event goes out once and survives the worker that queued
// it dying.
package notify

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/alerttarget"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/netguard"
	"github.com/ArnoldVanN/argus/apps/server/internal/secrets"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/db"
)

type Kind string

const (
	Triggered Kind = "triggered"
	Resolved  Kind = "resolved"
)

type Event struct {
	Kind Kind `json:"kind"`
	// Canonical ref of the alert target it's sent to.
	Target       string `json:"target"`
	EndpointKey  string `json:"endpointKey"`
	EndpointName string `json:"endpointName"`
	// Key of the site the endpoint belongs to, empty at the top level.
	Site        string    `json:"site,omitempty"`
	Description string    `json:"description,omitempty"`
	Error       string    `json:"error,omitempty"`
	At          time.Time `json:"at"`
	URL         string    `json:"url,omitempty"`
	// Triggered only: the conditions that failed, with the values they saw,
	// and how many checks in a row have failed.
	FailedConditions []string `json:"failedConditions,omitempty"`
	Failures         int      `json:"failures,omitempty"`
	// Resolved only: when the endpoint went down, if known.
	DownSince *time.Time `json:"downSince,omitempty"`
}

// Title is the one-line summary notifications lead with. The site tells apart
// endpoints with the same name on different sites.
func (ev Event) Title() string {
	name := ev.EndpointName
	if ev.Site != "" {
		name = ev.Site + " / " + name
	}
	if ev.Kind == Resolved {
		return name + " is back up"
	}
	return name + " is down"
}

type Notifier interface {
	Notify(ctx context.Context, ev Event) error
}

const (
	timeout      = 10 * time.Second
	maxAttempts  = 10
	pollInterval = 5 * time.Second
)

// Backoff after a failed send: 10s, doubling up to 10m. Ten attempts span
// about 40 minutes, enough to ride out a short outage of the receiver. A var so
// tests can shorten it.
var (
	firstBackoff = 10 * time.Second
	maxBackoff   = 10 * time.Minute
)

// Enqueue queues evs in tx. The caller commits it with the state change.
func Enqueue(ctx context.Context, tx *ent.Tx, endpointID int, evs []Event) error {
	for _, ev := range evs {
		b, err := json.Marshal(ev)
		if err != nil {
			return err
		}
		if err := tx.Notification.Create().
			SetEndpointID(endpointID).
			SetTarget(ev.Target).
			SetEvent(b).
			Exec(ctx); err != nil {
			return fmt.Errorf("queue notification: %w", err)
		}
	}
	return nil
}

// Dispatcher sends queued events to their alert targets.
type Dispatcher struct {
	db *db.DB
	// Resolves the targets' ${secret:NAME} references.
	Secrets *secrets.Store
	// Limits the addresses webhooks of targets from outside the config
	// files are sent to. Nil without restricted network mode. The smtp
	// server is the config files', so email isn't limited.
	Guard *netguard.Guard
	// The server email targets send through, if any.
	smtp *config.SMTP
	// Replace how targets of a type are sent, for tests.
	overrides map[string]Notifier
	wake      chan struct{}
}

func New(d *db.DB, smtp *config.SMTP) *Dispatcher {
	return &Dispatcher{db: d, smtp: smtp, overrides: map[string]Notifier{}, wake: make(chan struct{}, 1)}
}

// Register sends every event for a target of the given type through n.
func (d *Dispatcher) Register(targetType string, n Notifier) { d.overrides[targetType] = n }

// Wake makes Run look for events now rather than at its next poll. Call it
// after committing new ones. A nil Dispatcher (an API-only replica
// recording pings) does nothing; a worker's Run picks them up on its next
// poll.
func (d *Dispatcher) Wake() {
	if d == nil {
		return
	}
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

// Run sends queued events until ctx is done. A send in progress finishes
// first.
func (d *Dispatcher) Run(ctx context.Context) {
	t := time.NewTicker(pollInterval)
	defer t.Stop()
	for {
		for ctx.Err() == nil {
			sent, err := d.sendNext(ctx)
			if err != nil {
				log.Error().Err(err).Msg("send notifications")
			}
			if !sent || err != nil {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-d.wake:
		}
	}
}

// claimQuery locks the oldest due event. Only the first queued event per
// endpoint and target qualifies, so a resolve can't overtake its trigger
// while that's being retried or sent by another worker.
const claimQuery = `
SELECT id, target, event, attempts FROM notifications n
WHERE next_attempt_at <= $1
  AND NOT EXISTS (
    SELECT 1 FROM notifications o
    WHERE o.endpoint_id = n.endpoint_id AND o.target = n.target AND o.id < n.id)
ORDER BY id LIMIT 1
FOR UPDATE SKIP LOCKED`

// sendNext sends one event, holding its row lock while it does: if this
// worker dies mid-send, the lock goes with its connection and another worker
// retries. It reports whether there was an event to send.
func (d *Dispatcher) sendNext(ctx context.Context) (bool, error) {
	// Not cancelled on shutdown, so the send and its bookkeeping finish.
	ctx = context.WithoutCancel(ctx)
	tx, err := d.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	var (
		id       int64
		key      string
		raw      []byte
		attempts int
	)
	err = tx.QueryRowContext(ctx, claimQuery, time.Now()).Scan(&id, &key, &raw, &attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	var ev Event
	if err := json.Unmarshal(raw, &ev); err != nil {
		log.Error().Err(err).Int64("id", id).Msg("dropping unreadable notification")
		if _, err := tx.ExecContext(ctx, `DELETE FROM notifications WHERE id = $1`, id); err != nil {
			return false, err
		}
		return true, tx.Commit()
	}

	l := log.With().Str("target", key).Str("kind", string(ev.Kind)).Str("endpoint", ev.EndpointKey).Logger()
	t, scope, guard, err := d.target(ctx, key)
	if err != nil {
		return false, err
	}
	if t == nil {
		l.Warn().Msg("alert target no longer exists, dropping notification")
		if _, err := tx.ExecContext(ctx, `DELETE FROM notifications WHERE id = $1`, id); err != nil {
			return false, err
		}
		return true, tx.Commit()
	}
	n, redact, sendErr := d.notifier(ctx, *t, scope, guard)
	if sendErr == nil {
		sctx, cancel := context.WithTimeout(ctx, timeout)
		sendErr = n.Notify(sctx, ev)
		cancel()
	}
	if errors.Is(sendErr, netguard.ErrNotAllowed) {
		sendErr = netguard.ErrNotAllowed
	}
	if sendErr != nil {
		// An HTTP client error quotes the URL.
		sendErr = errors.New(redact(sendErr.Error()))
	}
	attempts++
	switch {
	case sendErr == nil:
		l.Info().Msg("notification sent")
		_, err = tx.ExecContext(ctx, `DELETE FROM notifications WHERE id = $1`, id)
	case attempts >= maxAttempts:
		l.Error().Err(sendErr).Int("attempts", attempts).Msg("notification failed; giving up")
		_, err = tx.ExecContext(ctx, `DELETE FROM notifications WHERE id = $1`, id)
	default:
		wait := min(firstBackoff<<(attempts-1), maxBackoff)
		l.Warn().Err(sendErr).Int("attempt", attempts).Dur("retryIn", wait).Msg("notification failed")
		_, err = tx.ExecContext(ctx,
			`UPDATE notifications SET attempts = $2, next_attempt_at = $3, last_error = $4 WHERE id = $1`,
			id, attempts, time.Now().Add(wait), truncate(sendErr.Error(), 1000))
	}
	if err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// target loads an alert target as it is now, so a changed URL or address
// applies to events already queued. Nil if it was deleted. scope is whose
// secrets its references resolve against, and guard limits the addresses
// its webhook is sent to.
func (d *Dispatcher) target(ctx context.Context, ref string) (*config.AlertTarget, string, *netguard.Guard, error) {
	site, key := config.ParseRef(ref)
	row, err := d.db.Ent.AlertTarget.Query().Where(alerttarget.Site(site), alerttarget.Key(key)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, "", nil, nil
	}
	if err != nil {
		return nil, "", nil, err
	}
	var t config.AlertTarget
	if err := json.Unmarshal(row.Spec, &t); err != nil {
		return nil, "", nil, fmt.Errorf("alert target %s: %w", ref, err)
	}
	guard := d.Guard
	if row.Source == alerttarget.SourceConfig && row.Origin == "" {
		// From argus's config files, which the operator writes.
		guard = nil
	}
	return &t, secrets.Scope(row.Source == alerttarget.SourceAPI, row.Origin, row.Site), guard, nil
}

// notifier sends to t with the secrets of scope resolved.
func (d *Dispatcher) notifier(ctx context.Context, t config.AlertTarget, scope string, guard *netguard.Guard) (Notifier, secrets.Redact, error) {
	redact, err := d.Secrets.ResolveTarget(ctx, scope, &t)
	if err != nil {
		return nil, redact, err
	}
	n, err := d.notifierFor(t, guard)
	return n, redact, err
}

func (d *Dispatcher) notifierFor(t config.AlertTarget, guard *netguard.Guard) (Notifier, error) {
	if n, ok := d.overrides[t.Type]; ok {
		return n, nil
	}
	client := httpClient(guard)
	switch t.Type {
	case "webhook":
		return &webhook{method: cmp.Or(t.Method, "POST"), url: t.URL, headers: t.Headers, client: client}, nil
	case "slack":
		return &slack{url: t.URL, client: client}, nil
	case "discord":
		return &discord{url: t.URL, client: client}, nil
	case "email":
		if d.smtp == nil {
			return nil, errors.New("email target, but smtp isn't configured")
		}
		return &email{smtp: *d.smtp, to: t.To}, nil
	}
	return nil, fmt.Errorf("unknown alert target type %q", t.Type)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
