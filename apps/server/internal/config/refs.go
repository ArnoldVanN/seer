package config

import (
	"fmt"
	"strings"
)

// Keys of endpoints, dashboards, maintenance windows and alert targets are
// unique within their site, so two sites can both have an endpoint api. A
// site can't reuse a top-level key. A ref names one item: its key at the
// top level, site/key on a site.

// Ref returns the ref of the item with key on site, "" at the top level.
func Ref(site, key string) string {
	if site == "" {
		return key
	}
	return site + "/" + key
}

// ParseRef splits ref into its site, "" for a bare key, and key.
func ParseRef(ref string) (site, key string) {
	if s, k, ok := strings.Cut(ref, "/"); ok {
		return s, k
	}
	return "", ref
}

// ValidRef reports whether ref is a key, or a site key and a key.
func ValidRef(ref string) bool {
	site, key := ParseRef(ref)
	return (site == "" && !strings.Contains(ref, "/") || ValidKey(site)) && ValidKey(key)
}

// Resolve returns the canonical ref that ref names from an item of site
// from: a bare key is the site's own item when exists reports one, else the
// top-level item. A qualified ref is kept as is. Sites can't reuse top-level
// keys, so a bare key names one item, except where a top-level key was
// added after a site of the admin API took it.
func Resolve(from, ref string, exists func(ref string) bool) string {
	if site, _ := ParseRef(ref); site != "" || from == "" {
		return ref
	}
	if own := Ref(from, ref); exists(own) {
		return own
	}
	return ref
}

// Relative returns ref as an item of site from names it: without the site
// when it's from's own item, which a bare key always resolves to first.
func Relative(from, ref string) string {
	if site, key := ParseRef(ref); site != "" && site == from {
		return key
	}
	return ref
}

// refsIndex is the refs of one kind of definition.
type refsIndex map[string]bool

func (x refsIndex) has(ref string) bool { return x[ref] }

// reserved rejects a site's item whose key a top-level item of its kind
// has. A bare key on the site's pages then names one item only.
func (c *Config) reserved() []error {
	var errs []error
	check := func(kind Kind, top map[string]bool, where string, site, key string) {
		if site != "" && top[key] {
			errs = append(errs, fmt.Errorf("%s: a top-level %s has key %q, and sites can't reuse top-level keys", where, kind, key))
		}
	}
	tops := func(n int, at func(int) (string, string)) map[string]bool {
		out := map[string]bool{}
		for i := range n {
			if site, key := at(i); site == "" {
				out[key] = true
			}
		}
		return out
	}
	es := tops(len(c.Endpoints), func(i int) (string, string) { return c.Endpoints[i].Site, c.Endpoints[i].Key })
	for i, e := range c.Endpoints {
		check(KindEndpoint, es, e.where(i), e.Site, e.Key)
	}
	ds := tops(len(c.Dashboards), func(i int) (string, string) { return c.Dashboards[i].Site, c.Dashboards[i].Key })
	for i, d := range c.Dashboards {
		check(KindDashboard, ds, d.where(i), d.Site, d.Key)
	}
	ms := tops(len(c.Maintenance), func(i int) (string, string) { return c.Maintenance[i].Site, c.Maintenance[i].Key })
	for i, m := range c.Maintenance {
		check(KindMaintenance, ms, m.where(i), m.Site, m.Key)
	}
	ts := tops(len(c.AlertTargets), func(i int) (string, string) { return c.AlertTargets[i].Site, c.AlertTargets[i].Key })
	for i, t := range c.AlertTargets {
		check(KindAlertTarget, ts, t.where(i), t.Site, t.Key)
	}
	return errs
}

// resolveRefs checks the references of each definition and rewrites them
// to canonical refs, so the rest of argus compares refs without resolving
// them again.
func (c *Config) resolveRefs() []error {
	var errs []error
	endpoints, dashboards, targets := refsIndex{}, refsIndex{}, map[string]AlertTarget{}
	for _, e := range c.Endpoints {
		endpoints[Ref(e.Site, e.Key)] = true
	}
	for _, d := range c.Dashboards {
		dashboards[Ref(d.Site, d.Key)] = true
	}
	for _, t := range c.AlertTargets {
		targets[Ref(t.Site, t.Key)] = t
	}
	// resolve returns the canonical ref of ref, or "" after recording why it
	// names nothing.
	resolve := func(where, what, from, ref string, x refsIndex) string {
		if !ValidRef(ref) {
			errs = append(errs, fmt.Errorf("%s: invalid %s %q: use a key, or site/key for another site's", where, what, ref))
			return ""
		}
		r := Resolve(from, ref, x.has)
		if !x.has(r) {
			errs = append(errs, fmt.Errorf("%s: unknown %s %q", where, what, ref))
			return ""
		}
		return r
	}
	for i := range c.Dashboards {
		d := &c.Dashboards[i]
		where := d.where(i)
		for j := range d.Sections {
			sec := &d.Sections[j]
			for k, ref := range sec.Endpoints {
				if r := resolve(fmt.Sprintf("%s: sections[%d]", where, j), "endpoint", d.Site, ref, endpoints); r != "" {
					sec.Endpoints[k] = r
				}
			}
		}
	}
	for i := range c.Maintenance {
		m := &c.Maintenance[i]
		for k, ref := range m.Endpoints {
			if r := resolve(m.where(i), "endpoint", m.Site, ref, endpoints); r != "" {
				m.Endpoints[k] = r
			}
		}
	}
	has := func(ref string) bool { _, ok := targets[ref]; return ok }
	for i := range c.Endpoints {
		e := &c.Endpoints[i]
		for k := range e.Alerts {
			a := &e.Alerts[k]
			if a.Target == "" {
				continue
			}
			r := Resolve(e.Site, a.Target, has)
			t, ok := targets[r]
			switch {
			case !ValidRef(a.Target):
				errs = append(errs, fmt.Errorf("%s: invalid alert target %q", e.where(i), a.Target))
			case !ok:
				errs = append(errs, fmt.Errorf("%s: unknown alert target %q", e.where(i), a.Target))
			case !t.UsableFrom(e.Site):
				errs = append(errs, fmt.Errorf("%s: alert target %q belongs to site %s", e.where(i), a.Target, t.Site))
			default:
				a.Target = r
			}
		}
	}
	for i := range c.Sites {
		s := &c.Sites[i]
		for k, ref := range s.Dashboards {
			if r := resolve(fmt.Sprintf("sites[%d] (%s)", i, s.Key), "dashboard", s.Key, ref, dashboards); r != "" {
				s.Dashboards[k] = r
			}
		}
	}
	return errs
}
