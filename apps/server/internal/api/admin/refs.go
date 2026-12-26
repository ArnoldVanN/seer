package admin

import (
	"context"
	"fmt"

	"github.com/ArnoldVanN/argus/apps/server/ent/alerttarget"
	"github.com/ArnoldVanN/argus/apps/server/ent/dashboard"
	"github.com/ArnoldVanN/argus/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/argus/apps/server/ent/maintenancewindow"
	"github.com/ArnoldVanN/argus/apps/server/ent/site"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
)

// exists reports whether the database has a row of kind with ref.
func (s *Service) exists(ctx context.Context, kind config.Kind, ref string) (bool, error) {
	ok, _, _, err := s.rowOf(kind, ref)(ctx)
	return ok, err
}

// onOtherSites reports whether a row of kind with key is on a site.
func (s *Service) onOtherSites(ctx context.Context, kind config.Kind, key string) (bool, error) {
	switch kind {
	case config.KindDashboard:
		return s.DB.Ent.Dashboard.Query().Where(dashboard.Key(key), dashboard.SiteNEQ("")).Exist(ctx)
	case config.KindEndpoint:
		return s.DB.Ent.Endpoint.Query().Where(endpoint.Key(key), endpoint.SiteNEQ("")).Exist(ctx)
	case config.KindMaintenance:
		return s.DB.Ent.MaintenanceWindow.Query().Where(maintenancewindow.Key(key), maintenancewindow.SiteNEQ("")).Exist(ctx)
	default:
		return s.DB.Ent.AlertTarget.Query().Where(alerttarget.Key(key), alerttarget.SiteNEQ("")).Exist(ctx)
	}
}

// checkReserved rejects a new site's item with the key of a top-level item
// of its kind, and a new top-level item with a key a site uses. A bare key
// on a site's pages then names one item. An existing row stays writable
// when the config file adds the same key on the other level later.
func (s *Service) checkReserved(ctx context.Context, kind config.Kind, on, key string) error {
	if stored, err := s.exists(ctx, kind, config.Ref(on, key)); err != nil || stored {
		return err
	}
	if on != "" {
		top, err := s.exists(ctx, kind, key)
		if err != nil || !top {
			return err
		}
		return invalid([]error{fmt.Errorf("key: a top-level %s has key %q, and sites can't reuse top-level keys", kind, key)})
	}
	used, err := s.onOtherSites(ctx, kind, key)
	if err != nil || !used {
		return err
	}
	return invalid([]error{fmt.Errorf("key: a site's %s has key %q, and the top level can't reuse a site's keys", kind, key)})
}

// resolveRefs returns the canonical refs of refs to items of kind, named
// by an item of site on, as config.Resolve resolves them. Only the items of
// a config site can name another site's items. A site without a row yet can
// only be created through the admin API, so its items can't either.
func (s *Service) resolveRefs(ctx context.Context, kind config.Kind, on, where string, refs []string) ([]string, []error) {
	var errs []error
	restricted := false
	if on != "" {
		configSite, err := s.DB.Ent.Site.Query().Where(site.Key(on), site.SourceEQ(site.SourceConfig)).Exist(ctx)
		if err != nil {
			return nil, []error{err}
		}
		restricted = !configSite
	}
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		if !config.ValidRef(ref) {
			errs = append(errs, fmt.Errorf("%s: invalid %s %q: use a key, or site/key for another site's", where, kind, ref))
			continue
		}
		other, key := config.ParseRef(ref)
		switch {
		case other != "" && other != on && restricted:
			errs = append(errs, fmt.Errorf("%s: %s %q is on another site. Site %s's items can only name its own and top-level ones", where, kind, ref, on))
			continue
		case other != "" || on == "":
		default:
			own, err := s.exists(ctx, kind, config.Ref(on, key))
			if err != nil {
				return nil, []error{err}
			}
			if own {
				ref = config.Ref(on, key)
			}
		}
		out = append(out, ref)
	}
	return out, errs
}
