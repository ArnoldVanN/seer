package status

import (
	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/dashboard"
	"github.com/ArnoldVanN/argus/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/argus/apps/server/ent/predicate"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/sites"
)

func dashboardRef(d *ent.Dashboard) string { return config.Ref(d.Site, d.Key) }
func endpointRef(e *ent.Endpoint) string   { return config.Ref(e.Site, e.Key) }

// dashboardsIn matches the dashboards with the canonical refs.
func dashboardsIn(refs []string) predicate.Dashboard {
	ps := []predicate.Dashboard{dashboard.IDIn()}
	for _, r := range refs {
		site, key := config.ParseRef(r)
		ps = append(ps, dashboard.And(dashboard.Site(site), dashboard.Key(key)))
	}
	return dashboard.Or(ps...)
}

// endpointsIn matches the endpoints with the canonical refs.
func endpointsIn(refs []string) predicate.Endpoint {
	ps := []predicate.Endpoint{endpoint.IDIn()}
	for _, r := range refs {
		site, key := config.ParseRef(r)
		ps = append(ps, endpoint.And(endpoint.Site(site), endpoint.Key(key)))
	}
	return endpoint.Or(ps...)
}

// candidates returns the canonical refs a ref from the request's site can
// name: a bare key is the site's own item or a top-level one, the site's
// first.
func candidates(site *sites.Site, ref string) []string {
	if !config.ValidRef(ref) {
		return nil
	}
	if on, _ := config.ParseRef(ref); on != "" {
		return []string{ref}
	}
	return []string{config.Ref(site.Key, ref), ref}
}

// shown returns ref as the request's site names it.
func shown(site *sites.Site, ref string) string { return config.Relative(site.Key, ref) }
