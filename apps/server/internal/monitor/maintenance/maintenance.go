// Package maintenance evaluates maintenance windows against endpoints.
package maintenance

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
)

type window struct {
	def   config.Maintenance
	sched config.Schedule
}

// Set is every stored window, parsed.
type Set struct {
	windows []window
}

// Load reads and parses all windows. One that no longer parses is skipped
// rather than failing everything.
func Load(ctx context.Context, c *ent.Client) (*Set, error) {
	rows, err := c.MaintenanceWindow.Query().All(ctx)
	if err != nil {
		return nil, err
	}
	s := &Set{}
	for _, r := range rows {
		var m config.Maintenance
		if err := json.Unmarshal(r.Spec, &m); err != nil {
			log.Warn().Err(err).Str("maintenance", r.Key).Msg("skipping unreadable maintenance window")
			continue
		}
		m.Key, m.Site = r.Key, r.Site
		sched, err := m.Schedule()
		if err != nil {
			log.Warn().Err(err).Str("maintenance", r.Key).Msg("skipping invalid maintenance window")
			continue
		}
		s.windows = append(s.windows, window{m, sched})
	}
	return s, nil
}

// Active reports whether a window covering the endpoint with the canonical
// ref is in progress at at.
func (s *Set) Active(ref string, at time.Time) bool {
	if s == nil {
		return false
	}
	for _, w := range s.windows {
		if w.def.Covers(ref) && w.sched.Active(at) {
			return true
		}
	}
	return false
}

// Occurrence is one window's current or next occurrence.
type Occurrence struct {
	// The window's site, "" at the top level.
	Site                    string
	Key, Title, Description string
	Start                   time.Time
	// Zero while open-ended.
	End time.Time
	// The given endpoint refs it covers.
	Endpoints []string
}

// Upcoming returns each window covering any of the endpoints with the
// canonical refs that is in progress at now or starts within ahead, soonest
// first.
func (s *Set) Upcoming(refs []string, now time.Time, ahead time.Duration) []Occurrence {
	if s == nil {
		return nil
	}
	var out []Occurrence
	for _, w := range s.windows {
		start, end, ok := w.sched.Occurrence(now)
		if !ok || start.After(now.Add(ahead)) {
			continue
		}
		var covered []string
		for _, k := range refs {
			if w.def.Covers(k) {
				covered = append(covered, k)
			}
		}
		if len(covered) == 0 {
			continue
		}
		out = append(out, Occurrence{
			Site: w.def.Site, Key: w.def.Key, Title: w.def.Title, Description: w.def.Description,
			Start: start, End: end, Endpoints: covered,
		})
	}
	slices.SortFunc(out, func(a, b Occurrence) int { return a.Start.Compare(b.Start) })
	return out
}

// Cache reloads the set at most once per TTL, so checks and page loads don't
// each query the table. A window change reaches every replica within a TTL.
type Cache struct {
	Ent *ent.Client
	TTL time.Duration

	mu     sync.Mutex
	set    *Set
	loaded time.Time
}

// DefaultTTL is how stale a Cache may be.
const DefaultTTL = 5 * time.Second

func NewCache(c *ent.Client) *Cache { return &Cache{Ent: c, TTL: DefaultTTL} }

// loadTimeout bounds a reload, which callers wait on while holding the lock.
const loadTimeout = 5 * time.Second

// Get returns the current set. A reload runs under its own timeout rather
// than the caller's context, since every waiting caller gets its result. On
// a load error it keeps serving the last set it had, or none, and waits a
// TTL before trying again.
func (c *Cache) Get(ctx context.Context) *Set {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.loaded.IsZero() && time.Since(c.loaded) < c.TTL {
		return c.set
	}
	lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), loadTimeout)
	defer cancel()
	s, err := Load(lctx, c.Ent)
	c.loaded = time.Now()
	if err != nil {
		log.Warn().Err(err).Msg("load maintenance windows")
		return c.set
	}
	c.set = s
	return s
}
