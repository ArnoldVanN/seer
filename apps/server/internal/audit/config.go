package audit

import (
	"cmp"
	"context"
	"slices"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/alerttarget"
	"github.com/ArnoldVanN/argus/apps/server/ent/dashboard"
	"github.com/ArnoldVanN/argus/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/argus/apps/server/ent/maintenancewindow"
	"github.com/ArnoldVanN/argus/apps/server/ent/site"
)

type rowKey struct{ kind, site, key string }

// ConfigRows holds the rows config sync owns, to compare them before and
// after a sync.
type ConfigRows map[rowKey]*Item

// LoadConfigRows loads every row config sync owns.
func LoadConfigRows(ctx context.Context, c *ent.Client) (ConfigRows, error) {
	out := ConfigRows{}
	sites, err := c.Site.Query().Where(site.SourceEQ(site.SourceConfig)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range sites {
		if out[rowKey{KindSite, r.Key, r.Key}], err = siteItem(r); err != nil {
			return nil, err
		}
	}
	dashboards, err := c.Dashboard.Query().Where(dashboard.SourceEQ(dashboard.SourceConfig)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range dashboards {
		if out[rowKey{KindDashboard, r.Site, r.Key}], err = dashboardItem(r); err != nil {
			return nil, err
		}
	}
	endpoints, err := c.Endpoint.Query().Where(endpoint.SourceEQ(endpoint.SourceConfig)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range endpoints {
		if out[rowKey{KindEndpoint, r.Site, r.Key}], err = endpointItem(r); err != nil {
			return nil, err
		}
	}
	targets, err := c.AlertTarget.Query().Where(alerttarget.SourceEQ(alerttarget.SourceConfig)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range targets {
		if out[rowKey{KindAlertTarget, r.Site, r.Key}], err = targetItem(r); err != nil {
			return nil, err
		}
	}
	windows, err := c.MaintenanceWindow.Query().Where(maintenancewindow.SourceEQ(maintenancewindow.SourceConfig)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range windows {
		if out[rowKey{KindMaintenanceWindow, r.Site, r.Key}], err = maintenanceItem(r); err != nil {
			return nil, err
		}
	}
	items := make([]*Item, 0, len(out))
	for _, it := range out {
		items = append(items, it)
	}
	if err := withVersions(ctx, c, items...); err != nil {
		return nil, err
	}
	for k, it := range out {
		scrubURLs(k.kind, it)
	}
	return out, nil
}

// ConfigChanges lists the entries of a sync that turned before into after.
// Each names as its actor the GitOps repository that defines the item, by
// repos from source key to owner/name, or the config files.
func ConfigChanges(before, after ConfigRows, repos map[string]string) []Entry {
	keys := make([]rowKey, 0, len(after))
	for k := range after {
		keys = append(keys, k)
	}
	for k := range before {
		if _, ok := after[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b rowKey) int {
		if a.kind != b.kind {
			return cmp.Compare(a.kind, b.kind)
		}
		if a.site != b.site {
			return cmp.Compare(a.site, b.site)
		}
		return cmp.Compare(a.key, b.key)
	})
	var out []Entry
	for _, k := range keys {
		b, a := before[k], after[k]
		origin := ""
		if a != nil {
			origin = a.Origin
		} else if b != nil {
			origin = b.Origin
		}
		actor := Actor{Kind: ActorSystem, ID: SystemConfig, Name: "Config file"}
		if origin != "" {
			name := repos[origin]
			if name == "" {
				name = origin
			}
			actor = Actor{Kind: ActorSystem, ID: name, Name: name}
		}
		if e, ok := Change(actor, k.kind, k.key, b, a); ok {
			out = append(out, e)
		}
	}
	return out
}
