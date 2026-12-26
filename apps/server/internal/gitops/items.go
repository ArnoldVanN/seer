package gitops

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
)

// Change edits a Doc.
type Change func(d *Doc) error

func siteKey(s config.Site) string               { return s.Key }
func dashboardKey(d config.Dashboard) string     { return d.Key }
func endpointKey(e config.Endpoint) string       { return e.Key }
func maintenanceKey(m config.Maintenance) string { return m.Key }
func targetKey(t config.AlertTarget) string      { return t.Key }

// kind is how put, remove and find read one kind of item.
type kind[T any] struct {
	key  func(T) string
	site func(*T) *string
	// The list nested under a site, nil when items can't nest.
	nested func(*config.Site) *[]T
}

// ref returns the ref of x in a list nested under site, "" for the
// top-level list.
func (k kind[T]) ref(d *Doc, site string, x T) string {
	return config.Ref(cmp.Or(d.site, site, *k.site(&x)), k.key(x))
}

func (k kind[T]) index(d *Doc, items []T, site, ref string) int {
	for i, x := range items {
		if k.ref(d, site, x) == ref {
			return i
		}
	}
	return -1
}

// list is where an item of one kind is defined: the doc's top-level list,
// or a list nested under a site.
type list[T any] struct {
	items *[]T
	site  string // the site it's nested under, or ""
}

// locate returns the list that defines ref, or the top-level list when none
// does. Items of a site may be nested under it in the file.
func locate[T any](d *Doc, top *[]T, k kind[T], ref string) (list[T], int) {
	if i := k.index(d, *top, "", ref); i >= 0 {
		return list[T]{top, ""}, i
	}
	if k.nested != nil {
		for j := range d.Sites {
			n := k.nested(&d.Sites[j])
			if i := k.index(d, *n, d.Sites[j].Key, ref); i >= 0 {
				return list[T]{n, d.Sites[j].Key}, i
			}
		}
	}
	return list[T]{top, ""}, -1
}

// put writes v where the file defines it, without the fields apply would
// fill in anyway. An item nested under a site stays there. In a site's
// file, v keeps the site as the file spells it.
func put[T any](d *Doc, top *[]T, k kind[T], v T, apply func(*T)) error {
	ref := k.ref(d, "", v)
	if d.site != "" {
		if s := *k.site(&v); s != d.site {
			return fmt.Errorf("the repository of site %s only holds the site's items. Create the item on the other site instead", d.site)
		}
		*k.site(&v) = ""
		if i := k.index(d, *top, "", ref); i >= 0 {
			*k.site(&v) = *k.site(&(*top)[i])
		}
	}
	l, i := locate(d, top, k, ref)
	var prev *T
	if i >= 0 {
		p := (*l.items)[i]
		prev = &p
	}
	if l.site != "" {
		// Nesting names the site.
		*k.site(&v) = ""
		if prev != nil {
			*k.site(prev) = ""
		}
	}
	config.OmitDefaults(&v, prev, apply)
	if i >= 0 {
		(*l.items)[i] = v
		return nil
	}
	*l.items = append(*l.items, v)
	return nil
}

func remove[T any](d *Doc, top *[]T, k kind[T], ref string) {
	if l, i := locate(d, top, k, ref); i >= 0 {
		*l.items = append((*l.items)[:i], (*l.items)[i+1:]...)
	}
}

func find[T any](d *Doc, top *[]T, k kind[T], ref string) *T {
	l, i := locate(d, top, k, ref)
	if i < 0 {
		return nil
	}
	v := (*l.items)[i]
	*k.site(&v) = cmp.Or(d.site, l.site, *k.site(&v))
	return &v
}

func siteEndpoints(s *config.Site) *[]config.Endpoint      { return &s.Endpoints }
func siteMaintenance(s *config.Site) *[]config.Maintenance { return &s.Maintenance }
func siteTargets(s *config.Site) *[]config.AlertTarget     { return &s.AlertTargets }

func endpointSite(e *config.Endpoint) *string       { return &e.Site }
func maintenanceSite(m *config.Maintenance) *string { return &m.Site }
func targetSite(t *config.AlertTarget) *string      { return &t.Site }
func dashboardSite(x *config.Dashboard) *string     { return &x.Site }
func noSite(*config.Site) *string                   { var s string; return &s }

var (
	sites       = kind[config.Site]{key: siteKey, site: noSite}
	dashboards  = kind[config.Dashboard]{key: dashboardKey, site: dashboardSite}
	endpoints   = kind[config.Endpoint]{key: endpointKey, site: endpointSite, nested: siteEndpoints}
	maintenance = kind[config.Maintenance]{key: maintenanceKey, site: maintenanceSite, nested: siteMaintenance}
	targets     = kind[config.AlertTarget]{key: targetKey, site: targetSite, nested: siteTargets}
)

// PutSite writes s's settings. What the editor doesn't edit stays as the
// file has it: the endpoints, maintenance windows and alert targets nested
// under the site, and the dashboards defined inline in its list.
func PutSite(s config.Site) Change {
	return func(d *Doc) error {
		if d.site != "" {
			return fmt.Errorf("the repository of site %s can't define sites", d.site)
		}
		s.DashboardEntries = slices.Clone(s.DashboardEntries)
		for i, e := range s.DashboardEntries {
			if e.Def == nil {
				s.DashboardEntries[i].Key = config.Relative(s.Key, e.Key)
			}
		}
		if i := sites.index(d, d.Sites, "", s.Key); i >= 0 {
			prev := d.Sites[i]
			s.Endpoints, s.Maintenance, s.AlertTargets = prev.Endpoints, prev.Maintenance, prev.AlertTargets
			entries := s.DashboardEntries
			s.DashboardEntries = nil
			for _, e := range entries {
				if j := slices.IndexFunc(prev.DashboardEntries, func(p config.SiteDashboard) bool { return entryKey(p) == e.Key }); j >= 0 {
					e = prev.DashboardEntries[j]
				}
				s.DashboardEntries = append(s.DashboardEntries, e)
			}
			for _, e := range prev.DashboardEntries {
				if e.Def != nil && !slices.ContainsFunc(s.DashboardEntries, func(n config.SiteDashboard) bool { return entryKey(n) == e.Def.Key }) {
					s.DashboardEntries = append(s.DashboardEntries, e)
				}
			}
		}
		return put(d, &d.Sites, sites, s, nil)
	}
}

// relative writes refs to the site's own items as bare keys.
func relative(site string, refs []string) []string {
	if refs == nil {
		return nil
	}
	out := make([]string, len(refs))
	for i, r := range refs {
		out[i] = config.Relative(site, r)
	}
	return out
}

func entryKey(e config.SiteDashboard) string {
	if e.Def != nil {
		return e.Def.Key
	}
	return e.Key
}

// PutDashboard writes v. A dashboard defined inline in a site's list is
// replaced there.
func PutDashboard(v config.Dashboard) Change {
	return func(d *Doc) error {
		v.Sections = slices.Clone(v.Sections)
		for i, sec := range v.Sections {
			v.Sections[i].Endpoints = relative(v.Site, sec.Endpoints)
		}
		if s, j := d.inlineDashboard(config.Ref(v.Site, v.Key)); s != nil {
			prev := *s.DashboardEntries[j].Def
			v.Site, prev.Site = "", ""
			config.OmitDefaults(&v, &prev, (*config.Dashboard).ApplyDefaults)
			s.DashboardEntries[j].Def = &v
			return nil
		}
		return put(d, &d.Dashboards, dashboards, v, (*config.Dashboard).ApplyDefaults)
	}
}

// inlineDashboard finds the dashboard with ref defined in a site's list.
func (d *Doc) inlineDashboard(ref string) (*config.Site, int) {
	for i := range d.Sites {
		for j, e := range d.Sites[i].DashboardEntries {
			if e.Def != nil && config.Ref(d.Sites[i].Key, e.Def.Key) == ref {
				return &d.Sites[i], j
			}
		}
	}
	return nil, -1
}

func PutEndpoint(e config.Endpoint) Change {
	return func(d *Doc) error {
		e.Alerts = slices.Clone(e.Alerts)
		for i, a := range e.Alerts {
			e.Alerts[i].Target = config.Relative(e.Site, a.Target)
		}
		return put(d, &d.Endpoints, endpoints, e, (*config.Endpoint).ApplyDefaults)
	}
}

func PutMaintenance(m config.Maintenance) Change {
	return func(d *Doc) error {
		m.Endpoints = relative(m.Site, m.Endpoints)
		return put(d, &d.Maintenance, maintenance, m, nil)
	}
}

func PutAlertTarget(t config.AlertTarget) Change {
	return func(d *Doc) error {
		return put(d, &d.AlertTargets, targets, t, nil)
	}
}

// Delete removes the definition of kind with ref, wherever d has it. A
// site's ref is its key.
func Delete(kind config.Kind, ref string) Change {
	return func(d *Doc) error {
		switch kind {
		case config.KindSite:
			remove(d, &d.Sites, sites, ref)
		case config.KindDashboard:
			if s, j := d.inlineDashboard(ref); s != nil {
				s.DashboardEntries = append(s.DashboardEntries[:j], s.DashboardEntries[j+1:]...)
			}
			remove(d, &d.Dashboards, dashboards, ref)
		case config.KindEndpoint:
			remove(d, &d.Endpoints, endpoints, ref)
		case config.KindMaintenance:
			remove(d, &d.Maintenance, maintenance, ref)
		case config.KindAlertTarget:
			remove(d, &d.AlertTargets, targets, ref)
		}
		return nil
	}
}

// Has reports whether d defines kind with ref.
func (d *Doc) Has(kind config.Kind, ref string) bool {
	switch kind {
	case config.KindSite:
		return d.Site(ref) != nil
	case config.KindDashboard:
		return d.Dashboard(ref) != nil
	case config.KindEndpoint:
		return d.Endpoint(ref) != nil
	case config.KindMaintenance:
		return d.MaintenanceWindow(ref) != nil
	case config.KindAlertTarget:
		return d.AlertTarget(ref) != nil
	}
	return false
}

func (d *Doc) Site(key string) *config.Site { return find(d, &d.Sites, sites, key) }

func (d *Doc) Dashboard(ref string) *config.Dashboard {
	if s, j := d.inlineDashboard(ref); s != nil {
		v := *s.DashboardEntries[j].Def
		v.Site = s.Key
		return &v
	}
	return find(d, &d.Dashboards, dashboards, ref)
}

func (d *Doc) Endpoint(ref string) *config.Endpoint {
	return find(d, &d.Endpoints, endpoints, ref)
}

func (d *Doc) MaintenanceWindow(ref string) *config.Maintenance {
	return find(d, &d.Maintenance, maintenance, ref)
}

func (d *Doc) AlertTarget(ref string) *config.AlertTarget {
	return find(d, &d.AlertTargets, targets, ref)
}
