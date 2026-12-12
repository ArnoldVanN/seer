package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/ArnoldVanN/seer/apps/server/ent"
	"github.com/ArnoldVanN/seer/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/seer/apps/server/ent/endpointstate"
	"github.com/ArnoldVanN/seer/apps/server/ent/result"
	"github.com/ArnoldVanN/seer/apps/server/internal/config"
	"github.com/ArnoldVanN/seer/apps/server/internal/monitor/checker"
	"github.com/ArnoldVanN/seer/apps/server/internal/monitor/jobs"
	"github.com/ArnoldVanN/seer/apps/server/internal/monitor/maintenance"
	"github.com/ArnoldVanN/seer/apps/server/internal/store/testdb"
)

// TestRecordAcrossPause checks that nothing is stored while paused, and that
// the first result after resuming starts from a fresh state: no resolve for
// the alert that fired before the pause.
func TestRecordAcrossPause(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()

	spec := config.Endpoint{
		Key: "cron", Name: "cron", Type: "push", Token: "0123456789abcdef",
		Interval: config.Duration(time.Minute), Timeout: config.Duration(time.Second),
		FailureThreshold: 2, SuccessThreshold: 1,
		Alerts: []config.Alert{{Type: "test", FailureThreshold: 2, SuccessThreshold: 1}},
	}
	gen := int64(0)
	sync := func(paused bool) {
		t.Helper()
		gen++
		e := spec
		e.Paused = paused
		if err := jobs.SyncConfig(ctx, d, &config.Config{Endpoints: []config.Endpoint{e}, Hash: fmt.Sprint(gen)}, gen, "test"); err != nil {
			t.Fatal(err)
		}
	}
	sync(false)
	ep := d.Ent.Endpoint.Query().Where(endpoint.Key("cron")).OnlyX(ctx)

	rec := &Recorder{DB: d}
	record := func(success bool) bool {
		t.Helper()
		now := time.Now()
		stored, err := rec.Record(ctx, ep.ID, &spec, now.UnixMilli(), checker.Outcome{CheckedAt: now, Success: success})
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond) // one slot per millisecond
		return stored
	}
	notifications := func() int { return d.Ent.Notification.Query().CountX(ctx) }

	record(false)
	record(false)
	if n := notifications(); n != 1 {
		t.Fatalf("got %d notifications after going down, want 1", n)
	}

	sync(true)
	if record(false) {
		t.Error("a result was stored while paused")
	}

	sync(false)
	// One failure would fire again if the pre-pause counter carried over.
	record(false)
	if n := notifications(); n != 1 {
		t.Errorf("got %d notifications after one failure since resuming, want 1", n)
	}
	record(true)
	if n := notifications(); n != 1 {
		t.Errorf("got %d notifications after recovering, want 1 (no resolve for the pre-pause alert)", n)
	}
	st := d.Ent.EndpointState.Query().Where(endpointstate.EndpointID(ep.ID)).OnlyX(ctx)
	if st.Status != endpointstate.StatusUp || st.ConsecutiveFailures != 0 {
		t.Errorf("state = %s with %d failures, want up with 0", st.Status, st.ConsecutiveFailures)
	}
}

// TestRecordDuringMaintenance checks that results inside a window are stored
// flagged, leave the state and alerts alone, and that the first result after
// the window starts fresh while keeping the alert that fired before it.
func TestRecordDuringMaintenance(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()

	spec := config.Endpoint{
		Key: "api", Name: "api", Group: "core", Type: "push", Token: "0123456789abcdef",
		Interval: config.Duration(time.Minute), Timeout: config.Duration(time.Second),
		FailureThreshold: 2, SuccessThreshold: 1,
		Alerts: []config.Alert{{Type: "test", FailureThreshold: 2, SuccessThreshold: 1}},
	}
	if err := jobs.SyncConfig(ctx, d, &config.Config{Endpoints: []config.Endpoint{spec}, Hash: "1"}, 1, "test"); err != nil {
		t.Fatal(err)
	}
	ep := d.Ent.Endpoint.Query().Where(endpoint.Key("api")).OnlyX(ctx)

	rec := &Recorder{DB: d, Maintenance: &maintenance.Cache{Ent: d.Ent}}
	record := func(success bool) {
		t.Helper()
		now := time.Now()
		if _, err := rec.Record(ctx, ep.ID, &spec, now.UnixMilli(), checker.Outcome{CheckedAt: now, Success: success}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	notifications := func() int { return d.Ent.Notification.Query().CountX(ctx) }
	state := func() *ent.EndpointState {
		return d.Ent.EndpointState.Query().Where(endpointstate.EndpointID(ep.ID)).OnlyX(ctx)
	}

	record(false)
	record(false)
	if n := notifications(); n != 1 {
		t.Fatalf("got %d notifications after going down, want 1", n)
	}

	w, _ := json.Marshal(config.Maintenance{Groups: []string{"core"}, Start: time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)})
	d.Ent.MaintenanceWindow.Create().SetKey("deploy").SetSpec(w).SetSource("api").ExecX(ctx)

	record(true)
	record(false)
	record(false)
	record(false)
	if n := notifications(); n != 1 {
		t.Errorf("got %d notifications during maintenance, want 1", n)
	}
	if st := state(); st.Status != endpointstate.StatusDown || !st.Maintenance {
		t.Errorf("state during maintenance = %s (maintenance %v), want down from before, marked", st.Status, st.Maintenance)
	}
	if n := d.Ent.Result.Query().Where(result.EndpointID(ep.ID), result.Maintenance(true)).CountX(ctx); n != 4 {
		t.Errorf("got %d maintenance results, want 4", n)
	}

	d.Ent.MaintenanceWindow.Delete().ExecX(ctx)
	// The window's failures don't carry over: one success resolves the
	// alert that fired before it.
	record(true)
	if n := notifications(); n != 2 {
		t.Errorf("got %d notifications after recovering, want 2 (the resolve)", n)
	}
	if st := state(); st.Status != endpointstate.StatusUp || st.Maintenance {
		t.Errorf("state after maintenance = %s (maintenance %v), want up, unmarked", st.Status, st.Maintenance)
	}
}

// TestMaintenanceKeepsStatus checks that the window resets only the counters:
// a down endpoint stays down after it until enough successes, rather than
// dropping to unknown. Resuming during a window still forgets the alert that
// fired before the pause.
func TestMaintenanceKeepsStatus(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()

	spec := config.Endpoint{
		Key: "api", Name: "api", Group: "core", Type: "push", Token: "0123456789abcdef",
		Interval: config.Duration(time.Minute), Timeout: config.Duration(time.Second),
		FailureThreshold: 1, SuccessThreshold: 2,
		Alerts: []config.Alert{{Type: "test", FailureThreshold: 1, SuccessThreshold: 1}},
	}
	gen := int64(0)
	sync := func(paused bool) {
		t.Helper()
		gen++
		e := spec
		e.Paused = paused
		if err := jobs.SyncConfig(ctx, d, &config.Config{Endpoints: []config.Endpoint{e}, Hash: fmt.Sprint(gen)}, gen, "test"); err != nil {
			t.Fatal(err)
		}
	}
	sync(false)
	ep := d.Ent.Endpoint.Query().Where(endpoint.Key("api")).OnlyX(ctx)
	rec := &Recorder{DB: d, Maintenance: &maintenance.Cache{Ent: d.Ent}}
	record := func(success bool) {
		t.Helper()
		now := time.Now()
		if _, err := rec.Record(ctx, ep.ID, &spec, now.UnixMilli(), checker.Outcome{CheckedAt: now, Success: success}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	status := func() endpointstate.Status {
		return d.Ent.EndpointState.Query().Where(endpointstate.EndpointID(ep.ID)).OnlyX(ctx).Status
	}
	notifications := func() int { return d.Ent.Notification.Query().CountX(ctx) }
	openWindow := func() {
		w, _ := json.Marshal(config.Maintenance{Groups: []string{"core"}, Start: time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)})
		d.Ent.MaintenanceWindow.Create().SetKey("w").SetSpec(w).SetSource("api").ExecX(ctx)
	}
	closeWindow := func() { d.Ent.MaintenanceWindow.Delete().ExecX(ctx) }

	record(false)
	openWindow()
	record(true)
	closeWindow()
	record(true)
	if s := status(); s != endpointstate.StatusDown {
		t.Errorf("status after one success past the window = %s, want still down", s)
	}
	record(true)
	if s := status(); s != endpointstate.StatusUp {
		t.Errorf("status after two successes = %s, want up", s)
	}
	if n := notifications(); n != 2 {
		t.Fatalf("got %d notifications, want the trigger and its resolve", n)
	}

	record(false)
	if n := notifications(); n != 3 {
		t.Fatalf("got %d notifications after failing again, want 3", n)
	}
	sync(true)
	openWindow()
	sync(false)
	record(false)
	closeWindow()
	record(true)
	if n := notifications(); n != 3 {
		t.Errorf("got %d notifications after resuming during a window, want 3 (no resolve for the pre-pause alert)", n)
	}
}
