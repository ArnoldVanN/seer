package gitops

import (
	"fmt"

	"github.com/ArnoldVanN/seer/apps/server/internal/config"
)

// Change edits a Doc.
type Change func(d *Doc) error

func siteKey(s config.Site) string               { return s.Key }
func dashboardKey(d config.Dashboard) string     { return d.Key }
func endpointKey(e config.Endpoint) string       { return e.Key }
func maintenanceKey(m config.Maintenance) string { return m.Key }
func targetKey(t config.AlertTarget) string      { return t.Key }

func index[T any](list []T, key func(T) string, k string) int {
	for i, x := range list {
		if key(x) == k {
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

// locate returns the list that defines k, or the top-level list when none
// does. Items of a site may be nested under it in the file.
func locate[T any](d *Doc, top *[]T, nested func(*config.Site) *[]T, key func(T) string, k string) (list[T], int) {
	if i := index(*top, key, k); i >= 0 {
		return list[T]{top, ""}, i
	}
	for j := range d.Sites {
		if n := nested(&d.Sites[j]); n != nil {
			if i := index(*n, key, k); i >= 0 {
				return list[T]{n, d.Sites[j].Key}, i
			}
		}
	}
	return list[T]{top, ""}, -1
}

// put writes v where the file defines it, without the fields apply would
// fill in anyway. An item nested under a site stays there, unless v moves
// it to another site, which makes it a top-level item naming that site. In
// a site's file, v keeps the site as the file spells it.
func put[T any](d *Doc, top *[]T, nested func(*config.Site) *[]T, key func(T) string, site func(*T) *string, v T, apply func(*T)) error {
	if d.site != "" {
		if s := *site(&v); s != d.site {
			return fmt.Errorf("the repository of site %s only holds the site's items. Move the item by deleting it and creating it on the other site", d.site)
		}
		*site(&v) = ""
		if i := index(*top, key, key(v)); i >= 0 {
			*site(&v) = *site(&(*top)[i])
		}
	}
	l, i := locate(d, top, nested, key, key(v))
	var prev *T
	if i >= 0 {
		p := (*l.items)[i]
		prev = &p
		if l.site != "" && *site(&v) != l.site {
			*l.items = append((*l.items)[:i], (*l.items)[i+1:]...)
			l, i, prev = list[T]{top, ""}, -1, nil
		}
	}
	if l.site != "" {
		// Nesting names the site.
		*site(&v) = ""
		if prev != nil {
			*site(prev) = ""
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

func remove[T any](d *Doc, top *[]T, nested func(*config.Site) *[]T, key func(T) string, k string) {
	if l, i := locate(d, top, nested, key, k); i >= 0 {
		*l.items = append((*l.items)[:i], (*l.items)[i+1:]...)
	}
}

func find[T any](d *Doc, top *[]T, nested func(*config.Site) *[]T, key func(T) string, site func(*T) *string, k string) *T {
	l, i := locate(d, top, nested, key, k)
	if i < 0 {
		return nil
	}
	v := (*l.items)[i]
	if l.site != "" {
		*site(&v) = l.site
	}
	if d.site != "" {
		*site(&v) = d.site
	}
	return &v
}

func siteEndpoints(s *config.Site) *[]config.Endpoint      { return &s.Endpoints }
func siteMaintenance(s *config.Site) *[]config.Maintenance { return &s.Maintenance }
func siteTargets(s *config.Site) *[]config.AlertTarget     { return &s.AlertTargets }
func noNesting[T any](*config.Site) *[]T                   { return nil }

func endpointSite(e *config.Endpoint) *string       { return &e.Site }
func maintenanceSite(m *config.Maintenance) *string { return &m.Site }
func targetSite(t *config.AlertTarget) *string      { return &t.Site }
func dashboardSite(x *config.Dashboard) *string     { return &x.Site }
func noSite(*config.Site) *string                   { var s string; return &s }

// PutSite writes s's settings. What the editor doesn't edit stays as the
// file has it: the endpoints, maintenance windows and alert targets nested
// under the site, and the dashboards defined inline in its list.
func PutSite(s config.Site) Change {
	return func(d *Doc) error {
		if d.site != "" {
			return fmt.Errorf("the repository of site %s can't define sites", d.site)
		}
		if i := index(d.Sites, siteKey, s.Key); i >= 0 {
			prev := d.Sites[i]
			s.Endpoints, s.Maintenance, s.AlertTargets = prev.Endpoints, prev.Maintenance, prev.AlertTargets
			entries := s.DashboardEntries
			s.DashboardEntries = nil
			for _, e := range entries {
				if j := index(prev.DashboardEntries, entryKey, e.Key); j >= 0 {
					e = prev.DashboardEntries[j]
				}
				s.DashboardEntries = append(s.DashboardEntries, e)
			}
			for _, e := range prev.DashboardEntries {
				if e.Def != nil && index(s.DashboardEntries, entryKey, e.Def.Key) < 0 {
					s.DashboardEntries = append(s.DashboardEntries, e)
				}
			}
		}
		return put(d, &d.Sites, noNesting[config.Site], siteKey, noSite, s, nil)
	}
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
		if s, j := d.inlineDashboard(v.Key); s != nil {
			prev := *s.DashboardEntries[j].Def
			if v.Site == "" || v.Site == s.Key {
				v.Site, prev.Site = "", ""
				config.OmitDefaults(&v, &prev, (*config.Dashboard).ApplyDefaults)
				s.DashboardEntries[j].Def = &v
				return nil
			}
			s.DashboardEntries = append(s.DashboardEntries[:j], s.DashboardEntries[j+1:]...)
		}
		return put(d, &d.Dashboards, noNesting[config.Dashboard], dashboardKey, dashboardSite, v, (*config.Dashboard).ApplyDefaults)
	}
}

func (d *Doc) inlineDashboard(key string) (*config.Site, int) {
	for i := range d.Sites {
		for j, e := range d.Sites[i].DashboardEntries {
			if e.Def != nil && e.Def.Key == key {
				return &d.Sites[i], j
			}
		}
	}
	return nil, -1
}

func PutEndpoint(e config.Endpoint) Change {
	return func(d *Doc) error {
		return put(d, &d.Endpoints, siteEndpoints, endpointKey, endpointSite, e, (*config.Endpoint).ApplyDefaults)
	}
}

func PutMaintenance(m config.Maintenance) Change {
	return func(d *Doc) error {
		return put(d, &d.Maintenance, siteMaintenance, maintenanceKey, maintenanceSite, m, nil)
	}
}

func PutAlertTarget(t config.AlertTarget) Change {
	return func(d *Doc) error {
		return put(d, &d.AlertTargets, siteTargets, targetKey, targetSite, t, nil)
	}
}

// Delete removes the definition of kind with key, wherever d has it.
func Delete(kind config.Kind, key string) Change {
	return func(d *Doc) error {
		switch kind {
		case config.KindSite:
			remove(d, &d.Sites, noNesting[config.Site], siteKey, key)
		case config.KindDashboard:
			if s, j := d.inlineDashboard(key); s != nil {
				s.DashboardEntries = append(s.DashboardEntries[:j], s.DashboardEntries[j+1:]...)
			}
			remove(d, &d.Dashboards, noNesting[config.Dashboard], dashboardKey, key)
		case config.KindEndpoint:
			remove(d, &d.Endpoints, siteEndpoints, endpointKey, key)
		case config.KindMaintenance:
			remove(d, &d.Maintenance, siteMaintenance, maintenanceKey, key)
		case config.KindAlertTarget:
			remove(d, &d.AlertTargets, siteTargets, targetKey, key)
		}
		return nil
	}
}

// Has reports whether d defines kind with key.
func (d *Doc) Has(kind config.Kind, key string) bool {
	switch kind {
	case config.KindSite:
		return d.Site(key) != nil
	case config.KindDashboard:
		return d.Dashboard(key) != nil
	case config.KindEndpoint:
		return d.Endpoint(key) != nil
	case config.KindMaintenance:
		return d.MaintenanceWindow(key) != nil
	case config.KindAlertTarget:
		return d.AlertTarget(key) != nil
	}
	return false
}

func (d *Doc) Site(key string) *config.Site {
	return find(d, &d.Sites, noNesting[config.Site], siteKey, noSite, key)
}

func (d *Doc) Dashboard(key string) *config.Dashboard {
	if s, j := d.inlineDashboard(key); s != nil {
		v := *s.DashboardEntries[j].Def
		v.Site = s.Key
		return &v
	}
	return find(d, &d.Dashboards, noNesting[config.Dashboard], dashboardKey, dashboardSite, key)
}

func (d *Doc) Endpoint(key string) *config.Endpoint {
	return find(d, &d.Endpoints, siteEndpoints, endpointKey, endpointSite, key)
}

func (d *Doc) MaintenanceWindow(key string) *config.Maintenance {
	return find(d, &d.Maintenance, siteMaintenance, maintenanceKey, maintenanceSite, key)
}

func (d *Doc) AlertTarget(key string) *config.AlertTarget {
	return find(d, &d.AlertTargets, siteTargets, targetKey, targetSite, key)
}
