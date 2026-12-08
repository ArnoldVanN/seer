package config

import (
	"strings"
	"testing"
	"time"
)

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestScheduleOnce(t *testing.T) {
	m := Maintenance{Start: "2026-12-10T22:00:00Z", Duration: Duration(2 * time.Hour)}
	s, err := m.Schedule()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		at     string
		active bool
		ok     bool
	}{
		{"2026-12-10T21:59:59Z", false, true},
		{"2026-12-10T22:00:00Z", true, true},
		{"2026-12-10T23:59:59Z", true, true},
		{"2026-12-11T00:00:00Z", false, false},
	} {
		at := mustTime(t, c.at)
		if got := s.Active(at); got != c.active {
			t.Errorf("Active(%s) = %v, want %v", c.at, got, c.active)
		}
		if _, _, ok := s.Occurrence(at); ok != c.ok {
			t.Errorf("Occurrence(%s) ok = %v, want %v", c.at, ok, c.ok)
		}
	}
}

func TestScheduleOpenEnded(t *testing.T) {
	s, err := Maintenance{Start: "2026-12-10T22:00:00+01:00"}.Schedule()
	if err != nil {
		t.Fatal(err)
	}
	if !s.Active(mustTime(t, "2030-01-01T00:00:00Z")) {
		t.Error("open-ended window should stay active")
	}
	if s.Active(mustTime(t, "2026-12-10T20:59:00Z")) {
		t.Error("window active before its start")
	}
	if _, end, _ := s.Occurrence(mustTime(t, "2027-01-01T00:00:00Z")); !end.IsZero() {
		t.Errorf("end = %s, want zero", end)
	}
}

func TestScheduleWeekly(t *testing.T) {
	m := Maintenance{Every: []string{"Sun", "wednesday"}, Start: "23:30", Duration: Duration(time.Hour), Timezone: "Europe/Amsterdam"}
	s, err := m.Schedule()
	if err != nil {
		t.Fatal(err)
	}
	// Wednesday 2026-12-09 23:30 CET is 22:30 UTC, running past midnight.
	for _, c := range []struct {
		at     string
		active bool
	}{
		{"2026-12-09T22:29:00Z", false},
		{"2026-12-09T22:30:00Z", true},
		{"2026-12-09T23:15:00Z", true},
		{"2026-12-09T23:30:00Z", false},
		{"2026-12-10T22:45:00Z", false}, // Thursday
		{"2026-12-13T22:45:00Z", true},  // Sunday
	} {
		if got := s.Active(mustTime(t, c.at)); got != c.active {
			t.Errorf("Active(%s) = %v, want %v", c.at, got, c.active)
		}
	}
	start, end, ok := s.Occurrence(mustTime(t, "2026-12-10T12:00:00Z"))
	if !ok || !start.Equal(mustTime(t, "2026-12-13T22:30:00Z")) || !end.Equal(mustTime(t, "2026-12-13T23:30:00Z")) {
		t.Errorf("next occurrence = %s–%s (%v), want Sunday 22:30–23:30 UTC", start, end, ok)
	}
	// Summer time: 23:30 CEST is 21:30 UTC.
	if !s.Active(mustTime(t, "2027-06-06T21:45:00Z")) {
		t.Error("weekly start should follow the timezone's DST")
	}
}

func TestScheduleDaily(t *testing.T) {
	s, err := Maintenance{Every: []string{"daily"}, Start: "03:00", Duration: Duration(30 * time.Minute)}.Schedule()
	if err != nil {
		t.Fatal(err)
	}
	for d := 1; d <= 7; d++ {
		at := time.Date(2026, 12, d, 3, 10, 0, 0, time.UTC)
		if !s.Active(at) {
			t.Errorf("not active at %s", at)
		}
	}
}

func TestScheduleErrors(t *testing.T) {
	for _, c := range []struct {
		m    Maintenance
		want string
	}{
		{Maintenance{Start: "22:00"}, "RFC 3339"},
		{Maintenance{Start: "2026-12-10T22:00:00Z", End: "2026-12-10T21:00:00Z"}, "after start"},
		{Maintenance{Start: "2026-12-10T22:00:00Z", End: "2026-12-10T23:00:00Z", Duration: Duration(time.Hour)}, "not both"},
		{Maintenance{Every: []string{"funday"}, Start: "22:00", Duration: Duration(time.Hour)}, "unknown day"},
		{Maintenance{Every: []string{"mon"}, Start: "22:00"}, "duration is required"},
		{Maintenance{Every: []string{"mon"}, Start: "2026-12-10T22:00:00Z", Duration: Duration(time.Hour)}, "HH:MM"},
		{Maintenance{Every: []string{"mon"}, Start: "22:00", Duration: Duration(time.Hour), Timezone: "Mars/Olympus"}, "timezone"},
		{Maintenance{Start: "2026-12-10T22:00:00Z", Timezone: "UTC"}, "only for weekly"},
	} {
		_, err := c.m.Schedule()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: err = %v, want it to mention %q", c.m, err, c.want)
		}
	}
}

func TestMaintenanceConfig(t *testing.T) {
	cfg, err := Parse([]byte(`
endpoints:
  - { key: api, group: core, url: https://example.com, conditions: ["[STATUS] == 200"] }
sites:
  - key: main
    dashboards:
      - { key: status, groups: [web] }
    endpoints:
      - { key: web, group: web, url: https://example.com, conditions: ["[STATUS] == 200"] }
    maintenance:
      - { key: deploy, groups: [web], endpoints: [api], start: "2026-12-10T22:00:00Z", duration: 1h }
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Maintenance) != 1 || cfg.Maintenance[0].Site != "main" {
		t.Fatalf("maintenance = %+v, want one window on site main", cfg.Maintenance)
	}
	m := cfg.Maintenance[0]
	if !m.Covers("web", "web", "main") || !m.Covers("api", "core", "") || m.Covers("web", "web", "") {
		t.Error("Covers should match the site's group and listed keys only")
	}

	_, err = Parse([]byte(`
endpoints:
  - { key: api, group: core, url: https://example.com, conditions: ["[STATUS] == 200"] }
maintenance:
  - { key: deploy, groups: [nope], start: "2026-12-10T22:00:00Z" }
  - { key: deploy, endpoints: [missing], start: "2026-12-10T22:00:00Z" }
  - { key: empty, start: "2026-12-10T22:00:00Z" }
`))
	for _, want := range []string{`group "nope"`, "duplicate key", `unknown endpoint "missing"`, "groups or endpoints is required"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to mention %s", err, want)
		}
	}
}
