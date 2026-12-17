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
	"slices"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/ArnoldVanN/seer/apps/server/ent"
	"github.com/ArnoldVanN/seer/apps/server/ent/alerttarget"
	"github.com/ArnoldVanN/seer/apps/server/internal/config"
	"github.com/ArnoldVanN/seer/apps/server/internal/store/db"
)

type Kind string

const (
	Triggered Kind = "triggered"
	Resolved  Kind = "resolved"
)

type Event struct {
	Kind      Kind   `json:"kind"`
	AlertType string `json:"alertType"`
	// Set when the alert names an alert target instead of a provider.
	// AlertType is then filled in from the target when it's sent.
	Target       string `json:"target,omitempty"`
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

// Title is the one-line summary providers lead with. The site tells apart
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
// about 40 minutes, enough to ride out a short provider outage. A var so
// tests can shorten it.
var (
	firstBackoff = 10 * time.Second
	maxBackoff   = 10 * time.Minute
)

// targetPrefix marks queued events for an alert target rather than a
// provider from the config file.
const targetPrefix = "target:"

// route is what a queued event is sent through: a provider name, or an
// alert target.
func route(ev Event) string {
	if ev.Target != "" {
		return targetPrefix + ev.Target
	}
	return ev.AlertType
}

// Enqueue queues evs in tx. The caller commits it with the state change.
func Enqueue(ctx context.Context, tx *ent.Tx, endpointID int, evs []Event) error {
	for _, ev := range evs {
		b, err := json.Marshal(ev)
		if err != nil {
			return err
		}
		if err := tx.Notification.Create().
			SetEndpointID(endpointID).
			SetAlertType(route(ev)).
			SetEvent(b).
			Exec(ctx); err != nil {
			return fmt.Errorf("queue notification: %w", err)
		}
	}
	return nil
}

// Dispatcher sends queued events through the providers this replica has
// configured, and to alert targets.
type Dispatcher struct {
	db        *db.DB
	providers map[string]Notifier
	// The server email targets send through, if any.
	smtp *config.Email
	wake chan struct{}
}

func New(d *db.DB, a config.Alerting) *Dispatcher {
	disp := &Dispatcher{db: d, providers: map[string]Notifier{}, smtp: a.Email, wake: make(chan struct{}, 1)}
	if a.Webhook != nil {
		disp.Register("webhook", &webhook{cfg: *a.Webhook})
	}
	if a.Slack != nil {
		disp.Register("slack", &slack{url: a.Slack.WebhookURL})
	}
	if a.Discord != nil {
		disp.Register("discord", &discord{url: a.Discord.WebhookURL})
	}
	if a.Email != nil {
		disp.Register("email", &email{cfg: *a.Email})
	}
	return disp
}

func (d *Dispatcher) Register(alertType string, n Notifier) { d.providers[alertType] = n }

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

// claimQuery locks the oldest due event this replica can send: one for a
// provider it has, or for an alert target. Only the
// first queued event per endpoint and provider qualifies, so a resolve can't
// overtake its trigger while that's being retried or sent by another worker.
const claimQuery = `
SELECT id, alert_type, event, attempts FROM notifications n
WHERE next_attempt_at <= $1 AND (alert_type = ANY($2) OR alert_type LIKE 'target:%')
  AND NOT EXISTS (
    SELECT 1 FROM notifications o
    WHERE o.endpoint_id = n.endpoint_id AND o.alert_type = n.alert_type AND o.id < n.id)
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
		typ      string
		raw      []byte
		attempts int
	)
	types := make([]string, 0, len(d.providers))
	for t := range d.providers {
		types = append(types, t)
	}
	slices.Sort(types)
	err = tx.QueryRowContext(ctx, claimQuery, time.Now(), types).Scan(&id, &typ, &raw, &attempts)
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

	l := log.With().Str("type", typ).Str("kind", string(ev.Kind)).Str("endpoint", ev.EndpointKey).Logger()
	n, ok := d.providers[typ]
	var sendErr error
	if key, isTarget := strings.CutPrefix(typ, targetPrefix); isTarget {
		var t *config.AlertTarget
		t, err = d.target(ctx, key)
		if err != nil {
			return false, err
		}
		if t == nil {
			l.Warn().Msg("alert target no longer exists; dropping notification")
			if _, err := tx.ExecContext(ctx, `DELETE FROM notifications WHERE id = $1`, id); err != nil {
				return false, err
			}
			return true, tx.Commit()
		}
		ev.AlertType = t.Type
		n, sendErr = d.targetNotifier(*t)
		ok = sendErr == nil
	}
	if ok {
		sctx, cancel := context.WithTimeout(ctx, timeout)
		sendErr = n.Notify(sctx, ev)
		cancel()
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
// applies to events already queued. Nil if it was deleted.
func (d *Dispatcher) target(ctx context.Context, key string) (*config.AlertTarget, error) {
	row, err := d.db.Ent.AlertTarget.Query().Where(alerttarget.Key(key)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var t config.AlertTarget
	if err := json.Unmarshal(row.Spec, &t); err != nil {
		return nil, fmt.Errorf("alert target %s: %w", key, err)
	}
	return &t, nil
}

func (d *Dispatcher) targetNotifier(t config.AlertTarget) (Notifier, error) {
	switch t.Type {
	case "webhook":
		return &webhook{cfg: config.Webhook{URL: t.URL, Method: cmp.Or(t.Method, "POST"), Headers: t.Headers}}, nil
	case "slack":
		return &slack{url: t.URL}, nil
	case "discord":
		return &discord{url: t.URL}, nil
	case "email":
		if d.smtp == nil {
			return nil, errors.New("email target, but alerting.email isn't configured")
		}
		cfg := *d.smtp
		cfg.To = t.To
		return &email{cfg: cfg}, nil
	}
	return nil, fmt.Errorf("unknown alert target type %q", t.Type)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
