package scheduler

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/rs/zerolog/log"

	"github.com/ArnoldVanN/seer/apps/server/ent"
	"github.com/ArnoldVanN/seer/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/seer/apps/server/ent/endpointstate"
	"github.com/ArnoldVanN/seer/apps/server/ent/result"
	"github.com/ArnoldVanN/seer/apps/server/internal/config"
	"github.com/ArnoldVanN/seer/apps/server/internal/monitor/checker"
	"github.com/ArnoldVanN/seer/apps/server/internal/monitor/maintenance"
	"github.com/ArnoldVanN/seer/apps/server/internal/monitor/notify"
	"github.com/ArnoldVanN/seer/apps/server/internal/store/db"
	"github.com/ArnoldVanN/seer/apps/server/internal/store/events"
)

// Recorder stores results and applies state transitions.
type Recorder struct {
	DB     *db.DB
	Notify *notify.Dispatcher
	// Created on first use when nil.
	Maintenance *maintenance.Cache

	once sync.Once
}

func (r *Recorder) windows(ctx context.Context) *maintenance.Set {
	r.once.Do(func() {
		if r.Maintenance == nil {
			r.Maintenance = maintenance.NewCache(r.DB.Ent)
		}
	})
	return r.Maintenance.Get(ctx)
}

// Record stores out for slot and updates the endpoint's state. It returns
// false if another worker already stored this slot, in which case nothing
// else happens: the counters and alerts only move once per slot. It also
// returns false while the endpoint is paused, which catches a check that was
// already running when the pause landed.
//
// A result during a maintenance window is stored, flagged, but leaves the
// state and alerts alone.
func (r *Recorder) Record(ctx context.Context, endpointID int, spec *config.Endpoint, slot int64, out checker.Outcome) (bool, error) {
	ep, err := r.DB.Ent.Endpoint.Query().
		Where(endpoint.ID(endpointID)).
		Select(endpoint.FieldPaused, endpoint.FieldResumedAt, endpoint.FieldSite).
		Only(ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read endpoint: %w", err)
	}
	if ep.Paused {
		return false, nil
	}

	inMaintenance := r.windows(ctx).Active(maintenance.Target{Key: spec.Key, Group: spec.Group, Site: ep.Site}, out.CheckedAt)

	_, err = r.DB.Ent.Result.Create().
		SetEndpointID(endpointID).
		SetSlot(slot).
		SetCheckedAt(out.CheckedAt).
		SetSuccess(out.Success).
		SetResponseTimeMs(out.ResponseTime.Milliseconds()).
		SetError(truncate(out.Error, 1000)).
		SetConditions(out.Conditions).
		SetMaintenance(inMaintenance).
		OnConflict(entsql.ConflictColumns(result.FieldEndpointID, result.FieldSlot)).
		DoNothing().
		ID(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("insert result: %w", err)
	}

	var status string
	if inMaintenance {
		status, err = statusMaintenance, r.saveMaintenance(ctx, endpointID, out, ep.ResumedAt)
	} else {
		status, err = r.applyState(ctx, endpointID, spec, out, ep.ResumedAt)
	}
	if err != nil {
		return true, err
	}
	if err := events.Publish(ctx, r.DB.SQL, events.Update{
		Key:            spec.Key,
		Status:         status,
		Success:        out.Success,
		CheckedAt:      out.CheckedAt,
		ResponseTimeMs: out.ResponseTime.Milliseconds(),
	}); err != nil {
		log.Warn().Err(err).Str("endpoint", spec.Key).Msg("publish event")
	}
	return true, nil
}

// applyState is an optimistic read-modify-write on the state row's version.
// Results for different slots can land concurrently during a handoff, so it
// retries on conflict. Whichever write wins queues that transition's events,
// in the same transaction.
//
// The first result after a resume starts from a fresh state. Counters and
// alerts from before the pause would otherwise fire on one failure, or send
// a resolve for an outage that ended long ago.
//
// The first result after maintenance restarts the failure and success
// counts but keeps the status and triggered alerts. An alert that fired
// before the window still resolves after it, with its down-since, and one
// that's still failing doesn't fire again.
func (r *Recorder) applyState(ctx context.Context, endpointID int, spec *config.Endpoint, out checker.Outcome, resumedAt *time.Time) (string, error) {
	for attempt := 0; attempt < 5; attempt++ {
		st, err := r.loadState(ctx, endpointID)
		if err != nil {
			return "", err
		}
		prev := state{
			Status:    string(st.Status),
			Failures:  st.ConsecutiveFailures,
			Successes: st.ConsecutiveSuccesses,
			Triggered: st.TriggeredAlerts,
			ChangedAt: st.ChangedAt,
		}
		if resumed(st, resumedAt) {
			prev = state{Status: string(endpointstate.StatusUnknown)}
		} else if st.Maintenance {
			prev.Failures, prev.Successes = 0, 0
		}
		n, evs := next(prev, out, spec)

		won, err := r.saveState(ctx, st, n, string(st.Status), out, endpointID, evs)
		if err != nil {
			return "", err
		}
		if won {
			if n.Status != prev.Status {
				log.Info().Str("endpoint", spec.Key).Str("from", prev.Status).Str("to", n.Status).Msg("status changed")
			}
			if len(evs) > 0 {
				r.Notify.Wake()
			}
			return n.Status, nil
		}
		time.Sleep(time.Duration(attempt*20) * time.Millisecond)
	}
	return "", errors.New("update state: too many concurrent writers")
}

// saveState writes n if st is still the current version, along with evs. It
// reports false if another writer got there first.
func (r *Recorder) saveState(ctx context.Context, st *ent.EndpointState, n state, prevStatus string, out checker.Outcome, endpointID int, evs []notify.Event) (bool, error) {
	tx, err := r.DB.Ent.Tx(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	upd := tx.EndpointState.Update().
		Where(endpointstate.ID(st.ID), endpointstate.Version(st.Version)).
		SetVersion(st.Version + 1).
		SetStatus(endpointstate.Status(n.Status)).
		SetConsecutiveFailures(n.Failures).
		SetConsecutiveSuccesses(n.Successes).
		SetTriggeredAlerts(n.Triggered).
		SetLastCheckedAt(out.CheckedAt).
		SetLastResponseTimeMs(out.ResponseTime.Milliseconds()).
		SetLastError(truncate(out.Error, 1000)).
		SetMaintenance(false)
	if n.Status != prevStatus {
		upd.SetChangedAt(out.CheckedAt)
	}
	affected, err := upd.Save(ctx)
	if err != nil {
		return false, fmt.Errorf("update state: %w", err)
	}
	if affected != 1 {
		return false, nil
	}
	if err := notify.Enqueue(ctx, tx, endpointID, evs); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("update state: %w", err)
	}
	return true, nil
}

// statusMaintenance is the live status sent for a result during maintenance.
// It's never stored: the state keeps its status from before the window.
const statusMaintenance = "maintenance"

// resumed reports whether st predates the endpoint's last resume, so the
// next result must start from a fresh state.
func resumed(st *ent.EndpointState, resumedAt *time.Time) bool {
	return resumedAt != nil && (st.LastCheckedAt == nil || st.LastCheckedAt.Before(*resumedAt))
}

// saveMaintenance records a maintenance result's last-check fields and marks
// the state, without touching its status, counters or alerts. The first
// result after a resume still clears them, as applyState would, since this
// result moves last_checked_at past the resume.
func (r *Recorder) saveMaintenance(ctx context.Context, endpointID int, out checker.Outcome, resumedAt *time.Time) error {
	for attempt := 0; attempt < 5; attempt++ {
		st, err := r.loadState(ctx, endpointID)
		if err != nil {
			return err
		}
		upd := r.DB.Ent.EndpointState.Update().
			Where(endpointstate.ID(st.ID), endpointstate.Version(st.Version)).
			SetVersion(st.Version + 1).
			SetMaintenance(true).
			SetLastCheckedAt(out.CheckedAt).
			SetLastResponseTimeMs(out.ResponseTime.Milliseconds()).
			SetLastError(truncate(out.Error, 1000))
		if resumed(st, resumedAt) {
			upd.SetStatus(endpointstate.StatusUnknown).
				SetConsecutiveFailures(0).
				SetConsecutiveSuccesses(0).
				SetTriggeredAlerts([]bool{}).
				SetChangedAt(out.CheckedAt)
		}
		affected, err := upd.Save(ctx)
		if err != nil {
			return fmt.Errorf("update state: %w", err)
		}
		if affected == 1 {
			return nil
		}
		time.Sleep(time.Duration(attempt*20) * time.Millisecond)
	}
	return errors.New("update state: too many concurrent writers")
}

func (r *Recorder) loadState(ctx context.Context, endpointID int) (*ent.EndpointState, error) {
	st, err := r.DB.Ent.EndpointState.Query().Where(endpointstate.EndpointID(endpointID)).Only(ctx)
	if ent.IsNotFound(err) {
		err = r.DB.Ent.EndpointState.Create().
			SetEndpointID(endpointID).
			OnConflict(entsql.ConflictColumns(endpointstate.FieldEndpointID)).
			DoNothing().
			Exec(ctx)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("create state: %w", err)
		}
		st, err = r.DB.Ent.EndpointState.Query().Where(endpointstate.EndpointID(endpointID)).Only(ctx)
	}
	return st, err
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
