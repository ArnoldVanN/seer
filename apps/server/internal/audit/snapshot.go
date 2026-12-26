package audit

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/alerttarget"
	"github.com/ArnoldVanN/argus/apps/server/ent/checktemplate"
	"github.com/ArnoldVanN/argus/apps/server/ent/dashboard"
	"github.com/ArnoldVanN/argus/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/argus/apps/server/ent/incident"
	"github.com/ArnoldVanN/argus/apps/server/ent/maintenancewindow"
	"github.com/ArnoldVanN/argus/apps/server/ent/secret"
	"github.com/ArnoldVanN/argus/apps/server/ent/site"
	"github.com/ArnoldVanN/argus/apps/server/ent/statusupdate"
	"github.com/ArnoldVanN/argus/apps/server/ent/subscriber"
	"github.com/ArnoldVanN/argus/apps/server/ent/user"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/secrets"
)

const (
	KindSite              = "site"
	KindDashboard         = "dashboard"
	KindEndpoint          = "endpoint"
	KindAlertTarget       = "alert_target"
	KindMaintenanceWindow = "maintenance_window"
	KindCheckTemplate     = "check_template"
	KindSecret            = "secret"
	KindIncident          = "incident"
	KindStatusUpdate      = "status_update"
	KindSubscriber        = "subscriber"
	KindUser              = "user"
)

// Redact lists the fields of each kind whose values entries never store:
// credentials, and values that often hold them.
var Redact = map[string][]string{
	KindEndpoint:      {"headers", "body", "token"},
	KindCheckTemplate: {"headers", "body", "token"},
	KindAlertTarget:   {"url", "headers"},
	KindSite:          {"gitops.token"},
	KindSecret:        {"value"},
}

// urlFields are the URLs of each kind whose user info and query values are
// scrubbed, as they can hold credentials. Kinds whose whole URL can, such as
// alert targets', redact it instead.
var urlFields = map[string][]string{
	KindEndpoint:      {"url", "client.proxy"},
	KindCheckTemplate: {"url", "client.proxy"},
}

// scrubURLs replaces the password and query values of an item's URLs with
// "redacted", keeping the original in Versions so a change to them still
// counts. A URL that doesn't parse is replaced whole.
func scrubURLs(kind string, it *Item) {
	for _, path := range urlFields[kind] {
		parent, field := it.Def, path
		if dir, last, ok := strings.Cut(path, "."); ok {
			m, _ := it.Def[dir].(map[string]any)
			parent, field = m, last
		}
		raw, _ := parent[field].(string)
		if raw == "" {
			continue
		}
		scrubbed := scrubURL(raw)
		if scrubbed == raw {
			continue
		}
		parent[field] = scrubbed
		if it.Versions == nil {
			it.Versions = map[string]string{}
		}
		it.Versions[path] += "|" + raw
	}
}

func scrubURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "redacted"
	}
	if _, has := u.User.Password(); has {
		u.User = url.UserPassword(u.User.Username(), "redacted")
	}
	if u.RawQuery != "" {
		q := u.Query()
		for k := range q {
			q[k] = []string{"redacted"}
		}
		u.RawQuery = q.Encode()
	}
	return u.String()
}

// Item is an item as an entry records it. Site is the key of the site it
// belongs to, and a site's own key for a site.
type Item struct {
	Site string
	Name string
	Def  map[string]any
	// The GitOps source of a config row defined in a repository.
	Origin string
	// By field path, what the field's value in Def hides: the versions of
	// the secrets it references, or the credentials scrubbed from its URL.
	// Only compared, never stored.
	Versions map[string]string
	// The site whose secrets the item's references resolve against.
	scope string
}

// Snapshot loads an item's definition, or nil when there's no such item.
// Incidents, status updates and subscribers are keyed by their ID, users by
// their subject, and secrets by name.
func Snapshot(ctx context.Context, c *ent.Client, kind, on, key string) (*Item, error) {
	it, err := snapshot(ctx, c, kind, on, key)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err == nil {
		err = withVersions(ctx, c, it)
	}
	if err == nil {
		scrubURLs(kind, it)
	}
	if err != nil {
		return nil, fmt.Errorf("audit: load %s %s: %w", kind, key, err)
	}
	return it, nil
}

// withVersions sets the items' Versions. A secret's update time is its
// version, since every write replaces its value.
func withVersions(ctx context.Context, c *ent.Client, items ...*Item) error {
	type ref struct{ scope, name string }
	refs := map[*Item]map[string][]ref{}
	for _, it := range items {
		flat := map[string]any{}
		flatten("", it.Def, flat)
		for p, v := range flat {
			str, ok := v.(string)
			if !ok {
				continue
			}
			for _, name := range config.SecretRefs(str) {
				if refs[it] == nil {
					refs[it] = map[string][]ref{}
				}
				refs[it][p] = append(refs[it][p], ref{it.scope, name})
			}
		}
	}
	if len(refs) == 0 {
		return nil
	}
	rows, err := c.Secret.Query().Select(secret.FieldSite, secret.FieldName, secret.FieldUpdatedAt).All(ctx)
	if err != nil {
		return err
	}
	written := map[ref]string{}
	for _, r := range rows {
		written[ref{r.Site, r.Name}] = r.UpdatedAt.UTC().Format(time.RFC3339Nano)
	}
	for it, byPath := range refs {
		if it.Versions == nil {
			it.Versions = map[string]string{}
		}
		for p, rs := range byPath {
			var parts []string
			for _, r := range rs {
				parts = append(parts, r.name+"@"+written[r])
			}
			it.Versions[p] = strings.Join(parts, ",")
		}
	}
	return nil
}

func snapshot(ctx context.Context, c *ent.Client, kind, on, key string) (*Item, error) {
	switch kind {
	case KindSite:
		r, err := c.Site.Query().Where(site.Key(key)).Only(ctx)
		if err != nil {
			return nil, err
		}
		return siteItem(r)
	case KindDashboard:
		r, err := c.Dashboard.Query().Where(dashboard.Site(on), dashboard.Key(key)).Only(ctx)
		if err != nil {
			return nil, err
		}
		return dashboardItem(r)
	case KindEndpoint:
		r, err := c.Endpoint.Query().Where(endpoint.Site(on), endpoint.Key(key)).Only(ctx)
		if err != nil {
			return nil, err
		}
		return endpointItem(r)
	case KindAlertTarget:
		r, err := c.AlertTarget.Query().Where(alerttarget.Site(on), alerttarget.Key(key)).Only(ctx)
		if err != nil {
			return nil, err
		}
		return targetItem(r)
	case KindMaintenanceWindow:
		r, err := c.MaintenanceWindow.Query().Where(maintenancewindow.Site(on), maintenancewindow.Key(key)).Only(ctx)
		if err != nil {
			return nil, err
		}
		return maintenanceItem(r)
	case KindCheckTemplate:
		r, err := c.CheckTemplate.Query().Where(checktemplate.Key(key)).Only(ctx)
		if err != nil {
			return nil, err
		}
		it, err := specItem("", r.Name, r.Spec)
		if err != nil {
			return nil, err
		}
		it.Def["name"], it.Def["description"] = r.Name, r.Description
		return it, nil
	case KindSecret:
		r, err := c.Secret.Query().Where(secret.Site(on), secret.Name(key)).Only(ctx)
		if err != nil {
			return nil, err
		}
		// Puts always replace the value, so its time stands in for it.
		return &Item{Site: r.Site, Name: r.Name, Def: map[string]any{"value": r.UpdatedAt.Format(time.RFC3339Nano)}}, nil
	case KindIncident:
		id, err := intKey(key)
		if err != nil {
			return nil, err
		}
		r, err := c.Incident.Query().Where(incident.ID(id)).Only(ctx)
		if err != nil {
			return nil, err
		}
		return incidentItem(r)
	case KindStatusUpdate:
		id, err := intKey(key)
		if err != nil {
			return nil, err
		}
		r, err := c.StatusUpdate.Query().Where(statusupdate.ID(id)).WithIncident().Only(ctx)
		if err != nil {
			return nil, err
		}
		return statusUpdateItem(r), nil
	case KindSubscriber:
		id, err := intKey(key)
		if err != nil {
			return nil, err
		}
		r, err := c.Subscriber.Query().Where(subscriber.ID(id)).Only(ctx)
		if err != nil {
			return nil, err
		}
		return &Item{Site: r.Site, Def: map[string]any{"confirmed": r.ConfirmedAt != nil}}, nil
	case KindUser:
		r, err := c.User.Query().Where(user.ID(key)).Only(ctx)
		if err != nil {
			return nil, err
		}
		return &Item{Name: r.Name, Def: map[string]any{"role": string(r.Role), "blocked": r.Blocked}}, nil
	}
	return nil, fmt.Errorf("unknown kind %q", kind)
}

// intKey parses an ID key. One that isn't a number names no item.
func intKey(key string) (int, error) {
	id, err := strconv.Atoi(key)
	if err != nil {
		return 0, &ent.NotFoundError{}
	}
	return id, nil
}

func siteItem(r *ent.Site) (*Item, error) {
	def := map[string]any{
		"hosts":              r.Hosts,
		"dashboards":         r.Dashboards,
		"allDashboards":      r.AllDashboards,
		"topLevelDashboards": r.TopLevelDashboards,
		"private":            r.Private,
		"publicOnly":         r.PublicOnly,
		"allowedGroups":      r.AllowedGroups,
	}
	for name, raw := range map[string][]byte{"ui": r.UI, "gitops": r.Gitops, "subscribers": r.Subscribers} {
		m, err := rawMap(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		def[name] = m
	}
	return normalized(&Item{Site: r.Key, Def: def, Origin: r.Origin, scope: secrets.Scope(r.Source == site.SourceAPI, r.Origin, r.Key)})
}

func dashboardItem(r *ent.Dashboard) (*Item, error) {
	return normalized(&Item{Site: r.Site, Name: r.Title, Origin: r.Origin, Def: map[string]any{
		"title":             r.Title,
		"description":       r.Description,
		"visibility":        string(r.Visibility),
		"sections":          r.Sections,
		"topLevelEndpoints": r.TopLevelEndpoints,
		"allowedGroups":     r.AllowedGroups,
		"defaultRange":      r.DefaultRange,
		"customCss":         r.CustomCSS,
		"unlisted":          r.Unlisted,
	}})
}

func endpointItem(r *ent.Endpoint) (*Item, error) {
	it, err := specItem(r.Site, r.Name, r.Spec)
	if err != nil {
		return nil, err
	}
	// Deleting without purge keeps the row and disables it.
	it.Def["enabled"] = r.Enabled
	it.Def["paused"] = r.Paused
	it.Origin, it.scope = r.Origin, secrets.Scope(r.Source == endpoint.SourceAPI, r.Origin, r.Site)
	return it, nil
}

func maintenanceItem(r *ent.MaintenanceWindow) (*Item, error) {
	it, err := specItem(r.Site, "", r.Spec)
	if err != nil {
		return nil, err
	}
	if t, ok := it.Def["title"].(string); ok {
		it.Name = t
	}
	it.Origin = r.Origin
	return it, nil
}

func targetItem(r *ent.AlertTarget) (*Item, error) {
	it, err := specItem(r.Site, "", r.Spec)
	if err != nil {
		return nil, err
	}
	it.Origin, it.scope = r.Origin, secrets.Scope(r.Source == alerttarget.SourceAPI, r.Origin, r.Site)
	return it, nil
}

func incidentItem(r *ent.Incident) (*Item, error) {
	def := map[string]any{
		"kind":      string(r.Kind),
		"title":     r.Title,
		"endpoints": r.Endpoints,
		"startedAt": r.StartedAt.UTC().Format(time.RFC3339),
	}
	if r.EndsAt != nil {
		def["endsAt"] = r.EndsAt.UTC().Format(time.RFC3339)
	}
	return normalized(&Item{Site: r.Site, Name: r.Title, Def: def})
}

func statusUpdateItem(r *ent.StatusUpdate) *Item {
	it := &Item{Def: map[string]any{
		"incident": strconv.Itoa(r.IncidentID),
		"status":   r.Status,
		"message":  r.Message,
		"postedAt": r.PostedAt.UTC().Format(time.RFC3339),
	}}
	if in := r.Edges.Incident; in != nil {
		it.Site, it.Name = in.Site, in.Title
	}
	return it
}

func specItem(on, name string, spec []byte) (*Item, error) {
	def, err := rawMap(spec)
	if err != nil {
		return nil, fmt.Errorf("decode spec: %w", err)
	}
	if name == "" {
		if n, ok := def["name"].(string); ok {
			name = n
		}
	}
	return &Item{Site: on, Name: name, Def: def}, nil
}

// normalized passes a definition built from typed values through JSON, so
// it compares like one decoded from a spec.
func normalized(it *Item) (*Item, error) {
	m, err := toMap(it.Def)
	if err != nil {
		return nil, err
	}
	it.Def = m
	return it, nil
}
