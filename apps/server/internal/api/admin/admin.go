// Package admin implements the admin API: sites, dashboards, endpoints, alert
// targets, maintenance windows and check templates created at runtime by
// another service. Rows written here are owned by the API. Config sync
// leaves them alone, and this package never changes rows the config owns:
// every write is guarded by source = 'api' in the database.
package admin

import (
	"context"
	"crypto/rand"
	stdsql "database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"entgo.io/ent/dialect/sql"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/dashboard"
	"github.com/ArnoldVanN/argus/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/argus/apps/server/ent/gitsource"
	"github.com/ArnoldVanN/argus/apps/server/ent/incident"
	"github.com/ArnoldVanN/argus/apps/server/ent/site"
	"github.com/ArnoldVanN/argus/apps/server/ent/subscriber"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/gitops"
	"github.com/ArnoldVanN/argus/apps/server/internal/secrets"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/db"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/sites"
	adminv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1/adminv1connect"
)

// Position of API-created sites and dashboards. Config rows count up from 0,
// so the config's first site keeps catching unknown hosts.
const apiPosition = 1000

type Service struct {
	DB *db.DB
	// The server email alert targets and subscribers are sent through, if
	// any.
	SMTP *config.SMTP
	// The repositories proposed changes go to: the deployment's and the
	// sites'.
	GitOps *gitops.Repos
	// Nil without ARGUS_SECRETS_KEY.
	Secrets *secrets.Store
	// Restricted network mode, in which endpoints can't set the client
	// options that reach past its guard.
	Restricted bool
	// Invalidated after site writes, so this replica serves them at once.
	// Others pick them up within sites.DefaultTTL.
	Sites *sites.Store
	// Called after queueing emails to subscribers, so a worker on this
	// replica sends them before its next poll. Nil on an API-only replica.
	Wake func()
}

var _ adminv1connect.AdminServiceHandler = (*Service)(nil)

func invalid(errs []error) error {
	return connect.NewError(connect.CodeInvalidArgument, errors.Join(errs...))
}

func configOwned(kind, key string) error {
	return connect.NewError(connect.CodeFailedPrecondition,
		fmt.Errorf("%s %q is defined in the config file; change it there", kind, key))
}

// guarded runs an upsert that only updates rows the API owns. On a row the
// config owns it updates nothing, which ent reports as sql.ErrNoRows.
func guarded(err error, kind, key string) error {
	if errors.Is(err, stdsql.ErrNoRows) {
		return configOwned(kind, key)
	}
	return err
}

// created maps the error of a create-only put's plain insert. The unique key
// rejects a taken key there, because a lookup before the insert races with a
// concurrent create of the same key.
func created(err error, kind, key string) error {
	if ent.IsConstraintError(err) {
		return connect.NewError(connect.CodeAlreadyExists, fmt.Errorf("%s with key %q already exists", kind, key))
	}
	return err
}

func onlyAPI(field string) sql.ConflictOption {
	return sql.UpdateWhere(sql.EQ(field, "api"))
}

func source(s string) adminv1.Source {
	if s == "api" {
		return adminv1.Source_SOURCE_API
	}
	return adminv1.Source_SOURCE_CONFIG
}

// Sites

func (s *Service) PutSite(ctx context.Context, req *connect.Request[adminv1.PutSiteRequest]) (*connect.Response[adminv1.PutSiteResponse], error) {
	in := req.Msg.GetSite()
	if in == nil {
		return nil, invalid([]error{errors.New("site is required")})
	}
	st, own, errs := siteFromProto(in)
	if !req.Msg.Propose {
		// A proposed site is checked with the rest of the repository's
		// config, where server.publicUrl applies. A site from the API is
		// reached only through its hosts.
		errs = append(errs, config.ValidateSubscribers("subscribers", st.Subscribers, st.Private, len(st.Hosts) > 0, s.SMTP)...)
	}
	if len(errs) > 0 {
		return nil, invalid(errs)
	}
	writes, err := s.siteToken(ctx, &st, req.Msg.Propose)
	if err != nil {
		return nil, err
	}
	undo, err := s.writeSecrets(ctx, writes)
	if err != nil {
		return nil, err
	}
	resp, err := s.putSite(ctx, req.Msg, st, own)
	if err != nil {
		undo()
	}
	return resp, err
}

func (s *Service) putSite(ctx context.Context, m *adminv1.PutSiteRequest, st config.Site, own config.UI) (*connect.Response[adminv1.PutSiteResponse], error) {
	if m.Propose {
		def := config.Site{Key: st.Key, Hosts: st.Hosts, UI: own, Private: st.Private, AllowedGroups: st.AllowedGroups, PublicOnly: st.PublicOnly, GitOps: st.GitOps, Subscribers: st.Subscribers}
		if st.AllDashboards {
			def.DashboardEntries = []config.SiteDashboard{{Key: "*"}}
		}
		for _, d := range st.Dashboards {
			def.DashboardEntries = append(def.DashboardEntries, config.SiteDashboard{Key: d})
		}
		// The config files' and the repository's hosts are checked when the
		// proposal is validated. Sites from the API are only in the database.
		apiSites, err := s.DB.Ent.Site.Query().Where(site.KeyNEQ(st.Key), site.SourceEQ(site.SourceAPI)).All(ctx)
		if err != nil {
			return nil, err
		}
		for _, o := range apiSites {
			for _, h := range st.Hosts {
				if slices.Contains(o.Hosts, h) {
					return nil, connect.NewError(connect.CodeAlreadyExists, fmt.Errorf("host %q is already on site %q", h, o.Key))
				}
			}
		}
		repo, err := s.repoFor(ctx, config.KindSite, st.Key, "")
		if err != nil {
			return nil, err
		}
		pr, err := s.propose(ctx, repo, config.KindSite, st.Key, m.CreateOnly, gitops.PutSite(def))
		if err != nil {
			return nil, err
		}
		return connect.NewResponse(&adminv1.PutSiteResponse{Site: siteToProto(st, own), ProposedIn: pr}), nil
	}
	var errs []error
	if st.Dashboards, errs = s.resolveRefs(ctx, config.KindDashboard, st.Key, "dashboards", st.Dashboards); len(errs) > 0 {
		return nil, invalid(errs)
	}
	ui, err := json.Marshal(own)
	if err != nil {
		return nil, err
	}
	var repo []byte
	if st.GitOps != nil {
		if repo, err = json.Marshal(st.GitOps); err != nil {
			return nil, err
		}
	}
	subs, err := st.Subscribers.Stored()
	if err != nil {
		return nil, err
	}
	// Under the config sync lock, so the host check sees a settled set of
	// sites and two writes can't claim the same host at once.
	err = s.DB.WithLock(ctx, db.LockConfigSync, func(ctx context.Context) error {
		others, err := s.DB.Ent.Site.Query().Where(site.KeyNEQ(st.Key)).All(ctx)
		if err != nil {
			return err
		}
		for _, o := range others {
			for _, h := range st.Hosts {
				if slices.Contains(o.Hosts, h) {
					return connect.NewError(connect.CodeAlreadyExists, fmt.Errorf("host %q is already on site %q", h, o.Key))
				}
			}
		}
		return s.tx(ctx, func(tx *ent.Tx) error {
			existed, err := tx.Site.Query().Where(site.Key(st.Key)).Exist(ctx)
			if err != nil {
				return err
			}
			create := tx.Site.Create().
				SetKey(st.Key).
				SetPosition(apiPosition).
				SetHosts(st.Hosts).
				SetDashboards(st.Dashboards).
				SetAllDashboards(st.AllDashboards).
				SetPrivate(st.Private).
				SetAllowedGroups(st.AllowedGroups).
				SetPublicOnly(st.PublicOnly).
				SetUI(ui).
				SetGitops(repo).
				SetSubscribers(subs).
				SetSource(site.SourceAPI)
			if m.CreateOnly {
				err = created(create.Exec(ctx), "a site", st.Key)
			} else {
				err = guarded(create.OnConflict(sql.ConflictColumns(site.FieldKey), sql.ResolveWithNewValues(), onlyAPI(site.FieldSource)).Exec(ctx), "site", st.Key)
			}
			if err != nil || existed {
				return err
			}
			// Config sync keeps the incidents and subscribers of a removed
			// config site with this key, for when the config adds it back.
			// This is a new site, which must not show or email them.
			return deleteSiteData(ctx, tx, st.Key)
		})
	})
	if err != nil {
		return nil, err
	}
	if s.Sites != nil {
		s.Sites.Invalidate()
	}
	return connect.NewResponse(&adminv1.PutSiteResponse{Site: siteToProto(st, own)}), nil
}

// deleteSiteData deletes the incidents and subscribers kept by site key.
// Deleting a subscriber deletes its queued emails.
func deleteSiteData(ctx context.Context, tx *ent.Tx, key string) error {
	if _, err := tx.Incident.Delete().Where(incident.Site(key)).Exec(ctx); err != nil {
		return err
	}
	_, err := tx.Subscriber.Delete().Where(subscriber.Site(key)).Exec(ctx)
	return err
}

func siteFromProto(in *adminv1.Site) (config.Site, config.UI, []error) {
	st := config.Site{
		Key:           in.Key,
		Dashboards:    in.Dashboards,
		AllDashboards: in.AllDashboards,
		Private:       in.Private,
		AllowedGroups: in.AllowedGroups,
		PublicOnly:    in.PublicOnly,
		Subscribers:   config.Subscribers{Email: in.GetSubscribers().GetEmail(), Max: int(in.GetSubscribers().GetMax())},
	}
	var errs []error
	if !config.ValidKey(st.Key) {
		errs = append(errs, fmt.Errorf("site key %q must be lowercase letters, digits, - and _", st.Key))
	}
	seen := map[string]bool{}
	for _, h := range in.Hosts {
		if !config.ValidHost(h) {
			errs = append(errs, fmt.Errorf("hosts: %q is not a hostname", h))
			continue
		}
		h = config.NormalizeHost(h)
		if !seen[h] {
			seen[h] = true
			st.Hosts = append(st.Hosts, h)
		}
	}
	if st.AllDashboards && len(st.Dashboards) > 0 {
		errs = append(errs, errors.New("dashboards and all_dashboards can't both be set"))
	}
	for _, d := range st.Dashboards {
		if !config.ValidKey(d) {
			errs = append(errs, fmt.Errorf("dashboards: invalid key %q", d))
		}
	}
	if len(st.AllowedGroups) > 0 && !st.Private {
		errs = append(errs, errors.New("allowed_groups needs private"))
	}
	if st.PublicOnly && st.Private {
		errs = append(errs, errors.New("public_only and private can't both be set"))
	}
	var own config.UI
	if u := in.Ui; u != nil {
		own = config.UI{
			Title:         u.Title,
			Description:   u.Description,
			Logo:          u.LogoUrl,
			LogoDark:      u.LogoDarkUrl,
			HomeURL:       u.HomeUrl,
			Favicon:       u.FaviconUrl,
			CustomCSS:     strings.TrimSpace(u.CustomCss),
			Footer:        u.Footer,
			FooterLinks:   linksFromProto(u.FooterLinks),
			HidePoweredBy: u.HidePoweredBy,
		}
		errs = append(errs, config.ValidateLinks("ui.footer_links", own.FooterLinks)...)
	}
	if g := in.Gitops; g != nil {
		// Validated once siteToken has the token.
		st.GitOps = &config.GitOps{Repo: g.Repo, Path: g.Path, Branch: g.Branch, PRBranch: g.PrBranch, APIURL: g.ApiUrl, Token: g.Token}
		st.GitOps.ApplyDefaults(st.Key)
	}
	return st, own, errs
}

// siteToken replaces a pasted token of st's repository with a reference to
// the secret it's stored as, and validates the repository. An empty token
// keeps the saved one. A site from the admin API keeps the token in its own
// secrets. A proposed site's token is one of the deployment's, which the
// deployment's repository references.
func (s *Service) siteToken(ctx context.Context, st *config.Site, propose bool) ([]*secretWrite, error) {
	g := st.GitOps
	if g == nil {
		return nil, nil
	}
	scope := st.Key
	if propose {
		scope = ""
	}
	var saved, savedScope string
	row, err := s.DB.Ent.Site.Query().Where(site.Key(st.Key)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	}
	if row != nil && len(row.Gitops) > 0 {
		var prev config.GitOps
		if err := json.Unmarshal(row.Gitops, &prev); err != nil {
			return nil, fmt.Errorf("site %q: gitops: %w", st.Key, err)
		}
		saved = prev.Token
		if row.Source == site.SourceAPI {
			savedScope = row.Key
		}
	}
	c := &secretFields{ctx: ctx, sec: s.Secrets, scope: scope, storedScope: savedScope, refOnly: propose}
	g.Token, _ = c.field("gitops.token", secretName(st.Key, "GITOPS_TOKEN"), g.Token, saved, false)
	errs := append(c.errs, g.Validate("gitops")...)
	if err := s.GitOps.Clash(ctx, st.Key, *g); err != nil {
		errs = append(errs, err)
	}
	// The site's row isn't encrypted.
	if len(c.errs) == 0 && g.Token != "" && !config.OneSecretRef(g.Token) {
		errs = append(errs, errors.New("gitops.token: argus stores the token as a secret, which needs ARGUS_SECRETS_KEY. Or reference a stored secret as ${secret:NAME}"))
	}
	if len(errs) > 0 {
		return nil, invalid(errs)
	}
	return c.writes, nil
}

func siteToProto(st config.Site, own config.UI) *adminv1.Site {
	return &adminv1.Site{
		Key:           st.Key,
		Hosts:         st.Hosts,
		Dashboards:    relative(st.Key, st.Dashboards),
		AllDashboards: st.AllDashboards,
		Private:       st.Private,
		AllowedGroups: st.AllowedGroups,
		PublicOnly:    st.PublicOnly,
		Ui: &adminv1.SiteUI{
			Title:         own.Title,
			Description:   own.Description,
			LogoUrl:       own.Logo,
			LogoDarkUrl:   own.LogoDark,
			HomeUrl:       own.HomeURL,
			FaviconUrl:    own.Favicon,
			CustomCss:     own.CustomCSS,
			Footer:        own.Footer,
			FooterLinks:   linksToProto(own.FooterLinks),
			HidePoweredBy: own.HidePoweredBy,
		},
		Gitops:      gitopsToProto(st.GitOps),
		Subscribers: &adminv1.SiteSubscribers{Email: st.Subscribers.Email, Max: int32(st.Subscribers.Max)},
	}
}

// gitopsToProto blanks a token that isn't a ${secret:NAME} reference. A
// config file's token is stored expanded from argus's environment.
func gitopsToProto(g *config.GitOps) *adminv1.SiteGitOps {
	if g == nil {
		return nil
	}
	token := g.Token
	if !config.OneSecretRef(token) {
		token = ""
	}
	return &adminv1.SiteGitOps{Repo: g.Repo, Path: g.Path, Branch: g.Branch, PrBranch: g.PRBranch, ApiUrl: g.APIURL, Token: token}
}

func (s *Service) DeleteSite(ctx context.Context, req *connect.Request[adminv1.DeleteSiteRequest]) (*connect.Response[adminv1.DeleteSiteResponse], error) {
	key := req.Msg.Key
	if req.Msg.Propose {
		if pr, ok, err := s.proposeDelete(ctx, config.KindSite, key); err != nil || ok {
			return connect.NewResponse(&adminv1.DeleteSiteResponse{ProposedIn: pr}), err
		}
	}
	used, err := s.GitOps.SiteUsed(ctx, key)
	if err != nil {
		return nil, err
	}
	if len(used) > 0 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("site %q still has items in %s: %s. Remove them there first",
			key, s.GitOps.Deployment().Config().Repo, strings.Join(used, ", ")))
	}
	var n int
	err = s.tx(ctx, func(tx *ent.Tx) error {
		if n, err = tx.Site.Delete().Where(site.Key(key), site.SourceEQ(site.SourceAPI)).Exec(ctx); err != nil || n == 0 {
			return err
		}
		// The next config sync removes what the repository defined.
		if _, err := tx.GitSource.Delete().Where(gitsource.Key(config.SiteSource(key))).Exec(ctx); err != nil {
			return err
		}
		// A later site with the same key must not show or email them.
		return deleteSiteData(ctx, tx, key)
	})
	if err != nil {
		return nil, err
	}
	if n == 0 {
		if err := s.checkNotConfig(ctx, s.DB.Ent.Site.Query().Where(site.Key(key)).Exist, "site", key); err != nil {
			return nil, err
		}
	}
	if s.Sites != nil {
		s.Sites.Invalidate()
	}
	return connect.NewResponse(&adminv1.DeleteSiteResponse{}), nil
}

func (s *Service) ListSites(ctx context.Context, _ *connect.Request[adminv1.ListSitesRequest]) (*connect.Response[adminv1.ListSitesResponse], error) {
	rows, err := s.DB.Ent.Site.Query().Order(ent.Asc(site.FieldKey)).All(ctx)
	if err != nil {
		return nil, err
	}
	repoOf, err := s.repoNames(ctx)
	if err != nil {
		return nil, err
	}
	resp := &adminv1.ListSitesResponse{}
	for _, r := range rows {
		resp.Sites = append(resp.Sites, &adminv1.Item{Key: r.Key, Source: source(string(r.Source)),
			Repo: repoOf(r.Origin), Hosts: r.Hosts, Private: r.Private, Implicit: r.TopLevelDashboards})
	}
	return connect.NewResponse(resp), nil
}

func (s *Service) GetSite(ctx context.Context, req *connect.Request[adminv1.GetSiteRequest]) (*connect.Response[adminv1.GetSiteResponse], error) {
	r, err := s.DB.Ent.Site.Query().Where(site.Key(req.Msg.Key)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	}
	var origin string
	if r != nil {
		origin = r.Origin
	}
	has := func(d *gitops.Doc) bool { return d.Site(req.Msg.Key) != nil }
	if repo, pr, doc := s.pending(ctx, r != nil, origin, has); doc != nil {
		if def := doc.Site(req.Msg.Key); def != nil {
			st := config.Site{Key: def.Key, Hosts: def.Hosts, Private: def.Private, AllowedGroups: def.AllowedGroups, PublicOnly: def.PublicOnly, GitOps: def.GitOps, Subscribers: def.Subscribers}
			for _, e := range def.DashboardEntries {
				switch {
				case e.Key == "*":
					st.AllDashboards = true
				case e.Def != nil:
					st.Dashboards = append(st.Dashboards, e.Def.Key)
				default:
					st.Dashboards = append(st.Dashboards, e.Key)
				}
			}
			return connect.NewResponse(&adminv1.GetSiteResponse{
				Source: source("config"), Repo: repo.Config().Repo, ProposedIn: pr, Site: siteToProto(st, def.UI),
			}), nil
		}
	}
	if r == nil {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no site %q", req.Msg.Key))
	}
	var own config.UI
	if len(r.UI) > 0 {
		if err := json.Unmarshal(r.UI, &own); err != nil {
			return nil, fmt.Errorf("site %q: ui: %w", r.Key, err)
		}
	}
	var repo *config.GitOps
	if len(r.Gitops) > 0 {
		repo = new(config.GitOps)
		if err := json.Unmarshal(r.Gitops, repo); err != nil {
			return nil, fmt.Errorf("site %q: gitops: %w", r.Key, err)
		}
	}
	var subs config.Subscribers
	if len(r.Subscribers) > 0 {
		if err := json.Unmarshal(r.Subscribers, &subs); err != nil {
			return nil, fmt.Errorf("site %q: subscribers: %w", r.Key, err)
		}
	}
	return connect.NewResponse(&adminv1.GetSiteResponse{
		Source: source(string(r.Source)),
		Repo:   s.repoOf(ctx, r.Origin),
		Site: siteToProto(config.Site{
			Key:           r.Key,
			Hosts:         r.Hosts,
			Dashboards:    r.Dashboards,
			AllDashboards: r.AllDashboards,
			Private:       r.Private,
			AllowedGroups: r.AllowedGroups,
			PublicOnly:    r.PublicOnly,
			GitOps:        repo,
			Subscribers:   subs,
		}, own),
	}), nil
}

// checkNotConfig runs after a delete matched no API row: a row that still
// exists belongs to the config.
func (s *Service) checkNotConfig(ctx context.Context, exists func(context.Context) (bool, error), kind, key string) error {
	ok, err := exists(ctx)
	if err != nil {
		return err
	}
	if ok {
		return configOwned(kind, key)
	}
	return nil
}

// Dashboards

func (s *Service) PutDashboard(ctx context.Context, req *connect.Request[adminv1.PutDashboardRequest]) (*connect.Response[adminv1.PutDashboardResponse], error) {
	in := req.Msg.GetDashboard()
	if in == nil {
		return nil, invalid([]error{errors.New("dashboard is required")})
	}
	d := config.Dashboard{
		Key:           in.Key,
		Title:         in.Title,
		Description:   in.Description,
		Visibility:    visibilityFromProto(in.Visibility),
		Sections:      sectionsFromProto(in.Sections),
		AllowedGroups: in.AllowedGroups,
		DefaultRange:  rangeFromProto(in.DefaultRange),
		CustomCSS:     strings.TrimSpace(in.CustomCss),
		Unlisted:      in.Unlisted,
		Site:          in.Site,
	}
	given := d
	d.ApplyDefaults()
	errs := d.Validate("dashboard")
	if d.Site != "" && !config.ValidKey(d.Site) {
		errs = append(errs, fmt.Errorf("site: invalid key %q", d.Site))
	}
	for i, sec := range d.Sections {
		for _, k := range sec.Endpoints {
			if !config.ValidRef(k) {
				errs = append(errs, fmt.Errorf("sections[%d].endpoint_keys: invalid endpoint %q: use a key, or site/key for another site's", i, k))
			}
		}
	}
	if len(errs) > 0 {
		return nil, invalid(errs)
	}
	ref := config.Ref(d.Site, d.Key)
	if req.Msg.Propose {
		repo, err := s.repoFor(ctx, config.KindDashboard, ref, d.Site)
		if err != nil {
			return nil, err
		}
		pr, err := s.propose(ctx, repo, config.KindDashboard, ref, req.Msg.CreateOnly, gitops.PutDashboard(given))
		if err != nil {
			return nil, err
		}
		return connect.NewResponse(&adminv1.PutDashboardResponse{Dashboard: dashboardToProto(d), ProposedIn: pr}), nil
	}
	if err := s.checkReserved(ctx, config.KindDashboard, d.Site, d.Key); err != nil {
		return nil, err
	}
	for i := range d.Sections {
		sec := &d.Sections[i]
		var errs []error
		if sec.Endpoints, errs = s.resolveRefs(ctx, config.KindEndpoint, d.Site, fmt.Sprintf("sections[%d]", i), sec.Endpoints); len(errs) > 0 {
			return nil, invalid(errs)
		}
	}
	create := s.DB.Ent.Dashboard.Create().
		SetKey(d.Key).
		SetTitle(d.Title).
		SetVisibility(dashboard.Visibility(d.Visibility)).
		SetPosition(apiPosition).
		SetSections(db.ToSchemaSections(d.Sections)).
		SetAllowedGroups(d.AllowedGroups).
		SetSite(d.Site).
		SetDescription(d.Description).
		SetDefaultRange(d.DefaultRange).
		SetCustomCSS(d.CustomCSS).
		SetUnlisted(d.Unlisted).
		SetSource(dashboard.SourceAPI)
	var err error
	if req.Msg.CreateOnly {
		err = created(create.Exec(ctx), "a dashboard", ref)
	} else {
		err = guarded(create.OnConflict(sql.ConflictColumns(dashboard.FieldSite, dashboard.FieldKey), sql.ResolveWithNewValues(), onlyAPI(dashboard.FieldSource)).Exec(ctx), "dashboard", ref)
	}
	if err != nil {
		return nil, err
	}
	// A site listing every dashboard resolves them when its sites load.
	if s.Sites != nil {
		s.Sites.Invalidate()
	}
	return connect.NewResponse(&adminv1.PutDashboardResponse{Dashboard: dashboardToProto(d)}), nil
}

// dashboardToProto names the endpoints of d's sections as d's site does.
func dashboardToProto(d config.Dashboard) *adminv1.Dashboard {
	return &adminv1.Dashboard{
		Key:           d.Key,
		Title:         d.Title,
		Description:   d.Description,
		Visibility:    visibilityToProto(d.Visibility),
		Sections:      sectionsToProto(d.Site, d.Sections),
		AllowedGroups: d.AllowedGroups,
		DefaultRange:  rangeToProto(d.DefaultRange),
		CustomCss:     d.CustomCSS,
		Unlisted:      d.Unlisted,
		Site:          d.Site,
	}
}

func sectionsFromProto(in []*adminv1.DashboardSection) []config.Section {
	out := make([]config.Section, len(in))
	for i, sec := range in {
		out[i] = config.Section{Title: strings.TrimSpace(sec.Title), Endpoints: sec.EndpointKeys}
	}
	return out
}

func sectionsToProto(on string, in []config.Section) []*adminv1.DashboardSection {
	out := make([]*adminv1.DashboardSection, len(in))
	for i, sec := range in {
		out[i] = &adminv1.DashboardSection{Title: sec.Title, EndpointKeys: relative(on, sec.Endpoints)}
	}
	return out
}

// relative returns refs as an item of site on names them.
func relative(on string, refs []string) []string {
	out := make([]string, len(refs))
	for i, r := range refs {
		out[i] = config.Relative(on, r)
	}
	return out
}

func (s *Service) DeleteDashboard(ctx context.Context, req *connect.Request[adminv1.DeleteDashboardRequest]) (*connect.Response[adminv1.DeleteDashboardResponse], error) {
	on, key := req.Msg.Site, req.Msg.Key
	ref := config.Ref(on, key)
	if req.Msg.Propose {
		if pr, ok, err := s.proposeDelete(ctx, config.KindDashboard, ref); err != nil || ok {
			return connect.NewResponse(&adminv1.DeleteDashboardResponse{ProposedIn: pr}), err
		}
	}
	n, err := s.DB.Ent.Dashboard.Delete().Where(dashboard.Site(on), dashboard.Key(key), dashboard.SourceEQ(dashboard.SourceAPI)).Exec(ctx)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		if err := s.checkNotConfig(ctx, s.DB.Ent.Dashboard.Query().Where(dashboard.Site(on), dashboard.Key(key)).Exist, "dashboard", ref); err != nil {
			return nil, err
		}
	}
	if s.Sites != nil {
		s.Sites.Invalidate()
	}
	return connect.NewResponse(&adminv1.DeleteDashboardResponse{}), nil
}

func (s *Service) ListDashboards(ctx context.Context, _ *connect.Request[adminv1.ListDashboardsRequest]) (*connect.Response[adminv1.ListDashboardsResponse], error) {
	rows, err := s.DB.Ent.Dashboard.Query().Order(ent.Asc(dashboard.FieldKey)).All(ctx)
	if err != nil {
		return nil, err
	}
	repoOf, err := s.repoNames(ctx)
	if err != nil {
		return nil, err
	}
	resp := &adminv1.ListDashboardsResponse{}
	for _, r := range rows {
		resp.Dashboards = append(resp.Dashboards, &adminv1.Item{
			Key:        r.Key,
			Source:     source(string(r.Source)),
			Repo:       repoOf(r.Origin),
			Site:       r.Site,
			Name:       r.Title,
			Visibility: visibilityToProto(string(r.Visibility)),
			Unlisted:   r.Unlisted,
		})
	}
	return connect.NewResponse(resp), nil
}

func (s *Service) GetDashboard(ctx context.Context, req *connect.Request[adminv1.GetDashboardRequest]) (*connect.Response[adminv1.GetDashboardResponse], error) {
	ref := config.Ref(req.Msg.Site, req.Msg.Key)
	r, err := s.DB.Ent.Dashboard.Query().Where(dashboard.Site(req.Msg.Site), dashboard.Key(req.Msg.Key)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	}
	var origin string
	if r != nil {
		origin = r.Origin
	}
	has := func(d *gitops.Doc) bool { return d.Dashboard(ref) != nil }
	if repo, pr, doc := s.pending(ctx, r != nil, origin, has); doc != nil {
		if def := doc.Dashboard(ref); def != nil {
			d := *def
			d.ApplyDefaults()
			return connect.NewResponse(&adminv1.GetDashboardResponse{
				Source: source("config"), Repo: repo.Config().Repo, ProposedIn: pr, Dashboard: dashboardToProto(d),
			}), nil
		}
	}
	if r == nil {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no dashboard %q", ref))
	}
	return connect.NewResponse(&adminv1.GetDashboardResponse{
		Source:   source(string(r.Source)),
		Repo:     s.repoOf(ctx, r.Origin),
		Implicit: r.TopLevelEndpoints,
		Dashboard: dashboardToProto(config.Dashboard{
			Key:           r.Key,
			Title:         r.Title,
			Description:   r.Description,
			Visibility:    string(r.Visibility),
			Sections:      db.ToConfigSections(r.Sections),
			AllowedGroups: r.AllowedGroups,
			DefaultRange:  r.DefaultRange,
			CustomCSS:     r.CustomCSS,
			Unlisted:      r.Unlisted,
			Site:          r.Site,
		}),
	}), nil
}

// Endpoints

func (s *Service) PutEndpoint(ctx context.Context, req *connect.Request[adminv1.PutEndpointRequest]) (*connect.Response[adminv1.PutEndpointResponse], error) {
	in := req.Msg.GetEndpoint()
	if in == nil {
		return nil, invalid([]error{errors.New("endpoint is required")})
	}
	e := endpointFromProto(in)
	if e.Site != "" && !config.ValidKey(e.Site) {
		return nil, invalid([]error{fmt.Errorf("site: invalid key %q", e.Site)})
	}
	if errs := s.restrictedClient(e); len(errs) > 0 {
		return nil, invalid(errs)
	}
	if req.Msg.Propose {
		return s.proposeEndpoint(ctx, e, req.Msg.CreateOnly)
	}

	// A push endpoint without a token keeps its stored one, so a reconcile
	// loop can send the same definition every pass, or gets a new one.
	stored, storedSite, err := s.storedEndpoint(ctx, e.Site, e.Key)
	if err != nil {
		return nil, err
	}
	if e.Type == "push" || (e.Type == "" && e.URL == "") {
		e.Type = "push"
		if e.Token == "" && (stored == nil || stored.Token == "") {
			if e.Token, err = newToken(); err != nil {
				return nil, err
			}
		}
	}
	check, writes, errs := s.endpointSecrets(ctx, &e, stored, storedSite, e.Site, false)
	e.ApplyDefaults()
	check.ApplyDefaults()
	errs = append(errs, check.Validate("endpoint")...)
	missing, err := s.checkTargets(ctx, &e)
	if err != nil {
		return nil, err
	}
	if errs = append(errs, missing...); len(errs) > 0 {
		return nil, invalid(errs)
	}
	if err := s.checkReserved(ctx, config.KindEndpoint, e.Site, e.Key); err != nil {
		return nil, err
	}
	undo, err := s.writeSecrets(ctx, writes)
	if err != nil {
		return nil, err
	}

	spec, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	create := s.DB.Ent.Endpoint.Create().
		SetKey(e.Key).
		SetName(e.Name).
		SetType(e.Type).
		SetIntervalSeconds(max(1, int(e.Interval.D().Seconds()))).
		SetEnabled(e.IsEnabled()).
		SetPaused(e.Paused).
		SetSpec(spec).
		SetSite(e.Site).
		SetSource(endpoint.SourceAPI)
	ref := config.Ref(e.Site, e.Key)
	if req.Msg.CreateOnly {
		err = created(create.Exec(ctx), "an endpoint", ref)
	} else {
		err = guarded(create.OnConflict(sql.ConflictColumns(endpoint.FieldSite, endpoint.FieldKey), sql.ResolveWithNewValues(), db.StampResume(), onlyAPI(endpoint.FieldSource)).Exec(ctx), "endpoint", ref)
	}
	if err != nil {
		undo()
		return nil, err
	}
	// The response carries the token resolved, so a generated one can be
	// copied.
	out := e
	s.showToken(ctx, e.Site, &out)
	return connect.NewResponse(&adminv1.PutEndpointResponse{Endpoint: endpointToProto(out)}), nil
}

// restrictedClient refuses the client options restricted mode keeps to the
// config files.
func (s *Service) restrictedClient(e config.Endpoint) []error {
	if !s.Restricted {
		return nil
	}
	var errs []error
	for _, f := range config.RestrictedClient(e.Client) {
		errs = append(errs, fmt.Errorf("%s isn't allowed in restricted network mode. Define the endpoint in argus's config files instead", f))
	}
	return errs
}

// showToken resolves e's push token, which the editor shows for the push
// URL.
func (s *Service) showToken(ctx context.Context, scope string, e *config.Endpoint) {
	e.Token = s.Secrets.ShowToken(ctx, scope, e.Token)
}

// storedEndpoint returns an API-owned endpoint as saved and its site, or
// nil.
func (s *Service) storedEndpoint(ctx context.Context, on, key string) (*config.Endpoint, string, error) {
	row, err := s.DB.Ent.Endpoint.Query().Where(endpoint.Site(on), endpoint.Key(key), endpoint.SourceEQ(endpoint.SourceAPI)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	var spec config.Endpoint
	if err := json.Unmarshal(row.Spec, &spec); err != nil {
		return nil, "", fmt.Errorf("endpoint %s: decode spec: %w", key, err)
	}
	return &spec, row.Site, nil
}

func newToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *Service) DeleteEndpoint(ctx context.Context, req *connect.Request[adminv1.DeleteEndpointRequest]) (*connect.Response[adminv1.DeleteEndpointResponse], error) {
	on, key := req.Msg.Site, req.Msg.Key
	ref := config.Ref(on, key)
	if req.Msg.Propose {
		if pr, ok, err := s.proposeDelete(ctx, config.KindEndpoint, ref); err != nil || ok {
			return connect.NewResponse(&adminv1.DeleteEndpointResponse{ProposedIn: pr}), err
		}
	}
	var n int
	var err error
	if req.Msg.Purge {
		n, err = s.DB.Ent.Endpoint.Delete().Where(endpoint.Site(on), endpoint.Key(key), endpoint.SourceEQ(endpoint.SourceAPI)).Exec(ctx)
	} else {
		n, err = s.DB.Ent.Endpoint.Update().Where(endpoint.Site(on), endpoint.Key(key), endpoint.SourceEQ(endpoint.SourceAPI)).SetEnabled(false).Save(ctx)
	}
	if err != nil {
		return nil, err
	}
	if n == 0 {
		if err := s.checkNotConfig(ctx, s.DB.Ent.Endpoint.Query().Where(endpoint.Site(on), endpoint.Key(key)).Exist, "endpoint", ref); err != nil {
			return nil, err
		}
	}
	return connect.NewResponse(&adminv1.DeleteEndpointResponse{}), nil
}

func (s *Service) ListEndpoints(ctx context.Context, _ *connect.Request[adminv1.ListEndpointsRequest]) (*connect.Response[adminv1.ListEndpointsResponse], error) {
	rows, err := s.DB.Ent.Endpoint.Query().Order(ent.Asc(endpoint.FieldKey)).All(ctx)
	if err != nil {
		return nil, err
	}
	repoOf, err := s.repoNames(ctx)
	if err != nil {
		return nil, err
	}
	resp := &adminv1.ListEndpointsResponse{}
	for _, r := range rows {
		resp.Endpoints = append(resp.Endpoints, &adminv1.Item{
			Key:     r.Key,
			Source:  source(string(r.Source)),
			Repo:    repoOf(r.Origin),
			Site:    r.Site,
			Enabled: r.Enabled,
			Paused:  r.Paused,
			Name:    r.Name,
			Type:    r.Type,
		})
	}
	return connect.NewResponse(resp), nil
}

func (s *Service) GetEndpoint(ctx context.Context, req *connect.Request[adminv1.GetEndpointRequest]) (*connect.Response[adminv1.GetEndpointResponse], error) {
	ref := config.Ref(req.Msg.Site, req.Msg.Key)
	row, err := s.DB.Ent.Endpoint.Query().Where(endpoint.Site(req.Msg.Site), endpoint.Key(req.Msg.Key)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	}
	var origin string
	if row != nil {
		origin = row.Origin
	}
	has := func(d *gitops.Doc) bool { return d.Endpoint(ref) != nil }
	if repo, pr, doc := s.pending(ctx, row != nil, origin, has); doc != nil {
		if def := doc.Endpoint(ref); def != nil {
			e := *def
			e.ApplyDefaults()
			redactEndpoint(&e)
			s.showToken(ctx, repo.Site(), &e)
			if row != nil {
				e.Paused = row.Paused
			}
			return connect.NewResponse(&adminv1.GetEndpointResponse{
				Source: source("config"), Repo: repo.Config().Repo, ProposedIn: pr, Endpoint: endpointToProto(e),
			}), nil
		}
	}
	if row == nil {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no endpoint %q", ref))
	}
	var e config.Endpoint
	if err := json.Unmarshal(row.Spec, &e); err != nil {
		return nil, fmt.Errorf("endpoint %s: decode spec: %w", row.Key, err)
	}
	e.Site = row.Site
	e.Paused = row.Paused
	resp := &adminv1.GetEndpointResponse{Source: source(string(row.Source)), Repo: s.repoOf(ctx, row.Origin)}
	if row.Source == endpoint.SourceAPI {
		// A delete without purge only clears the column.
		resp.Deleted = !row.Enabled && e.IsEnabled()
		s.showToken(ctx, row.Site, &e)
	} else {
		// The config files' credentials may be expanded from argus's
		// environment.
		redactEndpoint(&e)
		s.showToken(ctx, secrets.Scope(false, row.Origin, row.Site), &e)
		if !row.Enabled {
			off := false
			e.Enabled = &off
		}
	}
	resp.Endpoint = endpointToProto(e)
	return connect.NewResponse(resp), nil
}
