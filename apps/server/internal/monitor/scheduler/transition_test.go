package scheduler

import (
	"testing"
	"time"

	"github.com/ArnoldVanN/seer/apps/server/internal/config"
	"github.com/ArnoldVanN/seer/apps/server/internal/monitor/checker"
	"github.com/ArnoldVanN/seer/apps/server/internal/monitor/notify"
)

func TestNextThresholds(t *testing.T) {
	spec := &config.Endpoint{
		Key: "api", FailureThreshold: 2, SuccessThreshold: 1,
		Alerts: []config.Alert{{Type: "slack", FailureThreshold: 3, SuccessThreshold: 2}},
	}
	s := state{Status: "unknown"}
	var all []notify.Event
	step := func(ok bool) {
		var evs []notify.Event
		s, evs = next(s, checker.Outcome{Success: ok, Error: "boom", CheckedAt: time.Now()}, spec)
		all = append(all, evs...)
	}

	step(true)
	if s.Status != "up" {
		t.Fatalf("status = %s after first success, want up", s.Status)
	}
	step(false)
	if s.Status != "up" {
		t.Fatalf("status = %s after 1 failure with threshold 2, want up", s.Status)
	}
	step(false)
	if s.Status != "down" {
		t.Fatalf("status = %s after 2 failures, want down", s.Status)
	}
	if len(all) != 0 {
		t.Fatalf("alert fired before its threshold: %+v", all)
	}
	step(false)
	step(false)
	if len(all) != 1 || all[0].Kind != notify.Triggered {
		t.Fatalf("want exactly one trigger after 4 failures, got %+v", all)
	}
	step(true)
	if s.Status != "up" || len(all) != 1 {
		t.Fatalf("resolved too early: status=%s events=%+v", s.Status, all)
	}
	step(true)
	if len(all) != 2 || all[1].Kind != notify.Resolved {
		t.Fatalf("want resolve after 2 successes, got %+v", all)
	}
	step(true)
	if len(all) != 2 {
		t.Fatalf("resolve fired twice: %+v", all)
	}
}

func TestNextCarriesAlertTarget(t *testing.T) {
	spec := &config.Endpoint{
		Key: "fleet", FailureThreshold: 1, SuccessThreshold: 1,
		Alerts: []config.Alert{{Target: "org-42", FailureThreshold: 1, SuccessThreshold: 1}},
	}
	_, evs := next(state{Status: "up"}, checker.Outcome{Success: false, CheckedAt: time.Now()}, spec)
	if len(evs) != 1 || evs[0].Target != "org-42" || evs[0].AlertType != "" {
		t.Fatalf("events = %+v, want one for target org-42", evs)
	}
}
