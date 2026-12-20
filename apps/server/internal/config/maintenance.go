package config

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Maintenance is a planned window for some endpoints. Checks keep running,
// but their results don't count toward uptime, don't move the endpoint's
// state and don't alert. Dashboards show the endpoints as under maintenance.
//
// A window is one-off (start is a date and time, with end or duration, or
// neither to stay open until it's removed) or weekly (every lists weekdays,
// start is a time of day and duration is required).
type Maintenance struct {
	Key         string `yaml:"key,omitempty" json:"key"`
	Title       string `yaml:"title,omitempty" json:"title,omitempty"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	// Refs of the endpoints it covers. Canonical once the config is parsed.
	Endpoints []string `yaml:"endpoints,omitempty" json:"endpoints,omitempty"`

	// RFC 3339 for a one-off window, HH:MM for a weekly one.
	Start    string   `yaml:"start,omitempty" json:"start"`
	End      string   `yaml:"end,omitempty" json:"end,omitempty"`
	Duration Duration `yaml:"duration,omitempty" json:"duration,omitempty"`
	// Weekdays (monday or mon, …) or "daily". Makes the window weekly.
	Every []string `yaml:"every,omitempty" json:"every,omitempty"`
	// IANA name for a weekly window's start, UTC when empty.
	Timezone string `yaml:"timezone,omitempty" json:"timezone,omitempty"`

	// Key of the site that owns it, empty for none. Set by nesting it under
	// the site, or with site on a top-level definition.
	Site string `yaml:"site,omitempty" json:"-"`
}

func (m *Maintenance) where(i int) string { return where("maintenance", i, m.Key, m.Site) }

// MaxMaintenanceDuration bounds a weekly window, so occurrences can be found
// by looking a week around a time.
const MaxMaintenanceDuration = 7 * 24 * time.Hour

var weekdays = map[string]time.Weekday{
	"sunday": time.Sunday, "sun": time.Sunday,
	"monday": time.Monday, "mon": time.Monday,
	"tuesday": time.Tuesday, "tue": time.Tuesday,
	"wednesday": time.Wednesday, "wed": time.Wednesday,
	"thursday": time.Thursday, "thu": time.Thursday,
	"friday": time.Friday, "fri": time.Friday,
	"saturday": time.Saturday, "sat": time.Saturday,
}

// Schedule is a parsed Maintenance schedule.
type Schedule struct {
	weekly bool
	// One-off: end is zero while the window is open-ended.
	start, end time.Time
	// Weekly.
	days         [7]bool
	hour, minute int
	duration     time.Duration
	loc          *time.Location
}

// Schedule parses m's schedule.
func (m Maintenance) Schedule() (Schedule, error) {
	if len(m.Every) == 0 {
		start, err := time.Parse(time.RFC3339, m.Start)
		if err != nil {
			return Schedule{}, fmt.Errorf("start must be an RFC 3339 time, e.g. 2026-12-10T22:00:00Z (or set every for a weekly window)")
		}
		s := Schedule{start: start}
		switch {
		case m.End != "" && m.Duration != 0:
			return Schedule{}, fmt.Errorf("set end or duration, not both")
		case m.End != "":
			end, err := time.Parse(time.RFC3339, m.End)
			if err != nil {
				return Schedule{}, fmt.Errorf("end must be an RFC 3339 time")
			}
			if !end.After(start) {
				return Schedule{}, fmt.Errorf("end must be after start")
			}
			s.end = end
		case m.Duration < 0:
			return Schedule{}, fmt.Errorf("duration must be positive")
		case m.Duration > 0:
			s.end = start.Add(m.Duration.D())
		}
		if m.Timezone != "" {
			return Schedule{}, fmt.Errorf("timezone is only for weekly windows: put the offset in start")
		}
		return s, nil
	}

	s := Schedule{weekly: true, duration: m.Duration.D(), loc: time.UTC}
	for _, d := range m.Every {
		d = strings.ToLower(d)
		if d == "daily" {
			s.days = [7]bool{true, true, true, true, true, true, true}
			continue
		}
		wd, ok := weekdays[d]
		if !ok {
			return Schedule{}, fmt.Errorf("every: unknown day %q (use monday…sunday, mon…sun or daily)", d)
		}
		s.days[wd] = true
	}
	tod, err := time.Parse("15:04", m.Start)
	if err != nil {
		return Schedule{}, fmt.Errorf("start must be a time of day, HH:MM, for a weekly window")
	}
	s.hour, s.minute = tod.Hour(), tod.Minute()
	if m.End != "" {
		return Schedule{}, fmt.Errorf("end is only for one-off windows: use duration")
	}
	if s.duration <= 0 || s.duration > MaxMaintenanceDuration {
		return Schedule{}, fmt.Errorf("duration is required for a weekly window, up to 168h")
	}
	if m.Timezone != "" {
		loc, err := time.LoadLocation(m.Timezone)
		if err != nil {
			return Schedule{}, fmt.Errorf("timezone: %w", err)
		}
		s.loc = loc
	}
	return s, nil
}

// Occurrence returns the occurrence in progress at t, or else the next one
// after t. ok is false when there's none: a one-off window that has ended.
// end is zero for an open-ended window.
func (s Schedule) Occurrence(t time.Time) (start, end time.Time, ok bool) {
	if !s.weekly {
		if !s.end.IsZero() && !s.end.After(t) {
			return time.Time{}, time.Time{}, false
		}
		return s.start, s.end, true
	}
	lt := t.In(s.loc)
	day := time.Date(lt.Year(), lt.Month(), lt.Day(), 0, 0, 0, 0, s.loc)
	// Starts ascend and all share one duration, so the first occurrence
	// that ends after t is the one in progress or the next.
	for i := -8; i <= 8; i++ {
		d := day.AddDate(0, 0, i)
		if !s.days[d.Weekday()] {
			continue
		}
		// Wall-clock time, so a DST change doesn't move the start.
		st := time.Date(d.Year(), d.Month(), d.Day(), s.hour, s.minute, 0, 0, s.loc)
		if en := st.Add(s.duration); en.After(t) {
			return st, en, true
		}
	}
	return time.Time{}, time.Time{}, false
}

// Active reports whether an occurrence is in progress at t.
func (s Schedule) Active(t time.Time) bool {
	start, _, ok := s.Occurrence(t)
	return ok && !start.After(t)
}

// Covers reports whether the window applies to the endpoint with the
// canonical ref.
func (m Maintenance) Covers(ref string) bool {
	return slices.Contains(m.Endpoints, ref)
}

// Validate checks a window on its own. What it references is checked by the
// caller.
func (m Maintenance) Validate(where string) []error {
	var errs []error
	if !ValidKey(m.Key) {
		errs = append(errs, fmt.Errorf("%s: key must match %s", where, keyPattern))
	}
	if len(m.Endpoints) == 0 {
		errs = append(errs, fmt.Errorf("%s: endpoints is required", where))
	}
	if _, err := m.Schedule(); err != nil {
		errs = append(errs, fmt.Errorf("%s: %w", where, err))
	}
	return errs
}
