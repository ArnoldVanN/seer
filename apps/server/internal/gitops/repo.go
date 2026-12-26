// Package gitops pulls definitions from a git repository and proposes config
// editor changes to it, as commits to one pull request that stays open until
// it's merged or closed. Argus owns one file in the repository.
package gitops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/gitsource"
	"github.com/ArnoldVanN/argus/apps/server/ent/site"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/netguard"
	"github.com/ArnoldVanN/argus/apps/server/internal/secrets"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/db"
)

// Deployment is the source key of the repository under gitops in the config
// file.
const Deployment = config.SourceDeployment

// Content is a source's file.
type Content struct {
	Key  string
	Data []byte
}

// Effective parses argus's config files together with the sources' files,
// marking each definition from a source with its key. Items can be on
// apiSites, the sites the admin API created, which a site's repository can
// belong to.
func Effective(local []config.File, apiSites []string, sources ...Content) (*config.Config, error) {
	files := append([]config.File(nil), local...)
	origin := map[string]string{}
	for _, s := range sources {
		doc, err := DecodeSite(s.Data, config.SourceSite(s.Key))
		if err != nil {
			return nil, fmt.Errorf("gitops %s: %w", s.Key, err)
		}
		for kind, refs := range doc.Refs() {
			for _, r := range refs {
				origin[config.OriginKey(kind, r)] = s.Key
			}
		}
		data := s.Data
		if doc.site != "" {
			if data, err = doc.Expanded(); err != nil {
				return nil, err
			}
		}
		files = append(files, config.File{Name: "gitops " + s.Key, Data: data, Repo: true})
	}
	cfg, err := config.ParseFilesOn(apiSites, files...)
	if err != nil {
		return nil, err
	}
	if err := cfg.SetOrigin(origin); err != nil {
		return nil, err
	}
	if err := ownEndpoints(cfg, origin); err != nil {
		return nil, err
	}
	if cfg.Server.Network.Restricted {
		var errs []error
		for _, e := range cfg.Endpoints {
			src := origin[config.OriginKey(config.KindEndpoint, config.Ref(e.Site, e.Key))]
			if src == "" {
				continue
			}
			for _, f := range config.RestrictedClient(e.Client) {
				errs = append(errs, fmt.Errorf("gitops %s: endpoint %s: %s isn't allowed in restricted network mode. Define the endpoint in argus's config files instead", src, config.Ref(e.Site, e.Key), f))
			}
		}
		if len(errs) > 0 {
			return nil, errors.Join(errs...)
		}
	}
	return cfg, nil
}

// ownEndpoints rejects maintenance windows and dashboards from a site's
// repository that name endpoints of other sites, or top-level ones, and
// endpoints that send alerts to another site's targets. A window would
// silence their alerts and uptime, and a dashboard would show them on the
// site's pages. References are canonical refs by now.
func ownEndpoints(cfg *config.Config, origin map[string]string) error {
	var errs []error
	check := func(kind config.Kind, x config.Kind, site, key string, refs []string) {
		src := origin[config.OriginKey(kind, config.Ref(site, key))]
		if config.SourceSite(src) == "" {
			return
		}
		for _, r := range refs {
			if s, _ := config.ParseRef(r); s != site {
				errs = append(errs, fmt.Errorf("gitops %s: %s %s: %s %q isn't one of site %s's %ss", src, kind, key, x, r, site, x))
			}
		}
	}
	for _, m := range cfg.Maintenance {
		check(config.KindMaintenance, config.KindEndpoint, m.Site, m.Key, m.Endpoints)
	}
	for _, d := range cfg.Dashboards {
		for _, sec := range d.Sections {
			check(config.KindDashboard, config.KindEndpoint, d.Site, d.Key, sec.Endpoints)
		}
	}
	return errors.Join(errs...)
}

// apiSites returns the sites the admin API created, with their rows.
func apiSites(ctx context.Context, d *db.DB) ([]string, []*ent.Site, error) {
	rows, err := d.Ent.Site.Query().Where(site.SourceEQ(site.SourceAPI)).All(ctx)
	if err != nil {
		return nil, nil, err
	}
	keys := make([]string, len(rows))
	for i, r := range rows {
		keys[i] = r.Key
	}
	return keys, rows, nil
}

// Build returns the config to sync: cfg with the last valid content of each
// configured source. The deployment's repository comes first, since it can
// define the sites whose repositories come next, then the repositories of
// the sites from the config and from the admin API. A source that no longer
// fits, which a change to cfg or to another source can cause, is left out,
// and its row records why.
func Build(ctx context.Context, d *db.DB, cfg *config.Config) (*config.Config, error) {
	rows, err := d.Ent.GitSource.Query().All(ctx)
	if err != nil {
		return nil, err
	}
	apiKeys, apiRows, err := apiSites(ctx, d)
	if err != nil {
		return nil, err
	}
	byKey := map[string]*ent.GitSource{}
	for _, r := range rows {
		byKey[r.Key] = r
	}
	out := cfg
	var sources []Content
	try := func(key string, g *config.GitOps) error {
		row := byKey[key]
		if g == nil || row == nil || !sameSource(row, g) || len(row.Content) == 0 {
			return nil
		}
		eff, err := Effective(cfg.Files, apiKeys, append(slices.Clone(sources), Content{key, row.Content})...)
		if err != nil {
			log.Error().Err(err).Str("source", key).Msg("gitops file doesn't fit the config, syncing without it")
			return d.Ent.GitSource.UpdateOne(row).SetError(err.Error()).Exec(ctx)
		}
		// An error from a change that has been undone since. While the
		// head isn't the applied content, the error is the head's.
		if row.Error != "" && row.Commit == row.ContentCommit {
			if err := d.Ent.GitSource.UpdateOne(row).SetError("").Exec(ctx); err != nil {
				return err
			}
		}
		sources = append(sources, Content{key, row.Content})
		out = eff
		return nil
	}
	if err := try(Deployment, cfg.GitOps); err != nil {
		return nil, err
	}
	repos := map[string]*config.GitOps{}
	for _, s := range out.Sites {
		repos[s.Key] = s.GitOps
	}
	for _, r := range apiRows {
		if _, ok := repos[r.Key]; ok {
			// The config's site, which the row doesn't hold.
			continue
		}
		g, err := siteGitOps(r)
		if err != nil {
			log.Error().Err(err).Str("site", r.Key).Msg("site's gitops settings are unreadable, syncing without its repository")
			continue
		}
		repos[r.Key] = g
	}
	for _, k := range slices.Sorted(maps.Keys(repos)) {
		if err := try(config.SiteSource(k), repos[k]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// siteGitOps returns the repository settings row stores, or nil.
func siteGitOps(row *ent.Site) (*config.GitOps, error) {
	if len(row.Gitops) == 0 {
		return nil, nil
	}
	var g config.GitOps
	if err := json.Unmarshal(row.Gitops, &g); err != nil {
		return nil, fmt.Errorf("site %s: gitops: %w", row.Key, err)
	}
	return &g, nil
}

func sameSource(row *ent.GitSource, g *config.GitOps) bool {
	return row.Repo == g.Repo && row.Path == g.Path && row.Branch == g.Branch
}

// Repos are the repositories the config editor proposes changes to: the
// deployment's, under gitops in the config files, and the sites'. A site's
// repository is configured on the site: in the config files or the
// deployment's repository, where config sync stores it with the site, or
// through the admin API. Either way it's read from the site's row.
type Repos struct {
	db      *db.DB
	secrets *secrets.Store
	// Limits the addresses of the repositories not configured in argus's
	// config files. Nil without restricted network mode.
	guard *netguard.Guard
	// Argus's config files, which a repository's file must parse with.
	local []config.File
	// Keys the config files define, which only change there.
	elsewhere map[string]bool
	// Tokens of the repositories on the config files' sites, by site. Config
	// sync doesn't store those that aren't ${secret:NAME} references.
	tokens     map[string]string
	deployment *Repo

	mu    sync.Mutex
	sites map[string]*Repo
}

// New returns the repositories of cfg, the config as loaded from the config
// files. Repositories' ${secret:NAME} references, and their tokens, must
// be in sec.
func New(d *db.DB, cfg *config.Config, sec *secrets.Store) *Repos {
	// Validated when the config loaded.
	guard, _ := cfg.Server.Network.Guard()
	rs := &Repos{db: d, secrets: sec, guard: guard, local: cfg.Files, elsewhere: map[string]bool{}, tokens: map[string]string{}, sites: map[string]*Repo{}}
	for _, s := range cfg.Sites {
		if s.GitOps != nil {
			rs.tokens[s.Key] = s.GitOps.Token
		}
	}
	for kind, refs := range configRefs(cfg) {
		for _, r := range refs {
			rs.elsewhere[config.OriginKey(kind, r)] = true
		}
	}
	if cfg.GitOps != nil {
		rs.deployment = rs.newRepo(Deployment, "", *cfg.GitOps, "", nil)
	}
	return rs
}

// newRepo returns the repository with source key. Its token resolves in the
// secrets of scope, and guard limits the addresses its API calls use.
func (rs *Repos) newRepo(key, site string, g config.GitOps, scope string, guard *netguard.Guard) *Repo {
	r := &Repo{key: key, site: site, cfg: g, scope: scope, rs: rs}
	r.gh = newGitHub(g.APIURL, g.Repo, guard, func(ctx context.Context) (string, error) {
		if !config.HasSecretRef(g.Token) {
			return g.Token, nil
		}
		return rs.secrets.Resolve(ctx, scope, g.Token)
	})
	return r
}

// Deployment returns the repository under gitops in the config files, or
// nil.
func (rs *Repos) Deployment() *Repo {
	if rs == nil {
		return nil
	}
	return rs.deployment
}

// Elsewhere reports whether argus's config files define kind with ref, so it
// can only change there.
func (rs *Repos) Elsewhere(kind config.Kind, ref string) bool {
	return rs != nil && rs.elsewhere[config.OriginKey(kind, ref)]
}

// Site returns the repository of site, or nil when it has none.
func (rs *Repos) Site(ctx context.Context, key string) (*Repo, error) {
	if rs == nil {
		return nil, nil
	}
	row, err := rs.db.Ent.Site.Query().Where(site.Key(key)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return rs.siteRepo(row)
}

func (rs *Repos) siteRepo(row *ent.Site) (*Repo, error) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	g, err := siteGitOps(row)
	if g == nil || err != nil {
		delete(rs.sites, row.Key)
		return nil, err
	}
	// A site from the admin API keeps its repository's token in its own
	// secrets. Repositories on the config's sites are the operator's.
	scope := ""
	if row.Source == site.SourceAPI {
		scope = row.Key
	}
	guard := rs.guard
	if row.Source == site.SourceConfig && row.Origin == "" {
		// From argus's config files, which the operator writes.
		guard = nil
		if t, ok := rs.tokens[row.Key]; ok {
			g.Token = t
		}
	}
	// Kept while the settings are the same, so its cached pull request is.
	if r := rs.sites[row.Key]; r != nil && r.cfg == *g && r.scope == scope {
		return r, nil
	}
	r := rs.newRepo(config.SiteSource(row.Key), row.Key, *g, scope, guard)
	rs.sites[row.Key] = r
	return r, nil
}

// Sites returns the repositories of every site that has one, by site.
func (rs *Repos) Sites(ctx context.Context) ([]*Repo, error) {
	if rs == nil {
		return nil, nil
	}
	rows, err := rs.db.Ent.Site.Query().
		Where(site.GitopsNotNil()).
		Order(ent.Asc(site.FieldKey)).All(ctx)
	if err != nil {
		return nil, err
	}
	var out []*Repo
	for _, row := range rows {
		r, err := rs.siteRepo(row)
		if err != nil {
			return nil, err
		}
		if r != nil {
			out = append(out, r)
		}
	}
	return out, nil
}

// All returns the deployment's repository, if any, followed by the sites'.
func (rs *Repos) All(ctx context.Context) ([]*Repo, error) {
	sites, err := rs.Sites(ctx)
	if err != nil {
		return nil, err
	}
	if rs.Deployment() == nil {
		return sites, nil
	}
	return append([]*Repo{rs.deployment}, sites...), nil
}

// For returns the repository a new item of site is proposed to: the site's
// own, or else the deployment's. Nil when neither exists.
func (rs *Repos) For(ctx context.Context, site string) (*Repo, error) {
	if site != "" {
		r, err := rs.Site(ctx, site)
		if r != nil || err != nil {
			return r, err
		}
	}
	return rs.Deployment(), nil
}

// Source returns the repository with the source key, or nil for argus's
// config files and for a source that's no longer configured.
func (rs *Repos) Source(ctx context.Context, key string) (*Repo, error) {
	if key == Deployment {
		return rs.Deployment(), nil
	}
	if site := config.SourceSite(key); site != "" {
		return rs.Site(ctx, site)
	}
	return nil, nil
}

// Repo is one repository and the file argus owns in it.
type Repo struct {
	// The source key its definitions' rows record as their origin.
	key string
	// The site whose repository it is, "" for the deployment's.
	site string
	cfg  config.GitOps
	// Whose secrets the token resolves in.
	scope string
	gh    *github
	rs    *Repos

	pendingMu sync.Mutex
	pending   *pendingState
}

type pendingState struct {
	pr  *PR
	doc *Doc
	at  time.Time
}

// pendingTTL bounds how stale Pending's answer is when the pull request
// changes outside argus, such as a merge or a commit pushed to its branch.
const pendingTTL = 5 * time.Second

func configRefs(cfg *config.Config) map[config.Kind][]string {
	out := map[config.Kind][]string{}
	for _, x := range cfg.Sites {
		out[config.KindSite] = append(out[config.KindSite], x.Key)
	}
	for _, x := range cfg.Dashboards {
		if !x.TopLevelEndpoints {
			out[config.KindDashboard] = append(out[config.KindDashboard], config.Ref(x.Site, x.Key))
		}
	}
	for _, x := range cfg.Endpoints {
		out[config.KindEndpoint] = append(out[config.KindEndpoint], config.Ref(x.Site, x.Key))
	}
	for _, x := range cfg.Maintenance {
		out[config.KindMaintenance] = append(out[config.KindMaintenance], config.Ref(x.Site, x.Key))
	}
	for _, x := range cfg.AlertTargets {
		out[config.KindAlertTarget] = append(out[config.KindAlertTarget], config.Ref(x.Site, x.Key))
	}
	return out
}

func (r *Repo) Config() config.GitOps { return r.cfg }

// Key returns the source key its definitions' rows record as their origin.
func (r *Repo) Key() string { return r.key }

// Site returns the site whose repository it is, or "" for the deployment's.
func (r *Repo) Site() string { return r.site }

func (r *Repo) decode(data []byte) (*Doc, error) { return DecodeSite(data, r.site) }

func (r *Repo) row(ctx context.Context) (*ent.GitSource, error) {
	row, err := r.rs.db.Ent.GitSource.Query().Where(gitsource.Key(r.key)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	return row, err
}

// InvalidError is a change that would leave the config invalid.
type InvalidError struct{ Err error }

func (e *InvalidError) Error() string { return e.Err.Error() }
func (e *InvalidError) Unwrap() error { return e.Err }

// Error returns why the file at the branch's head isn't applied, or "".
func (r *Repo) Error(ctx context.Context) (string, error) {
	row, err := r.row(ctx)
	if err != nil || row == nil || !sameSource(row, &r.cfg) {
		return "", err
	}
	return row.Error, nil
}

// Pending returns the open pull request and argus's file as the pull request
// has it. Without a pull request, it's the file argus last applied, which
// Postgres holds. Either way the definitions are as written, without the
// defaults config sync stores.
func (r *Repo) Pending(ctx context.Context) (*PR, *Doc, error) {
	r.pendingMu.Lock()
	defer r.pendingMu.Unlock()
	if p := r.pending; p != nil && time.Since(p.at) < pendingTTL {
		return p.pr, p.doc, nil
	}
	pr, err := r.PR(ctx)
	if err != nil {
		return nil, nil, err
	}
	var data []byte
	if pr != nil {
		if data, _, _, err = r.gh.file(ctx, r.cfg.PRBranch, r.cfg.Path); err != nil {
			return nil, nil, err
		}
	} else {
		row, err := r.row(ctx)
		if err != nil {
			return nil, nil, err
		}
		if row != nil && sameSource(row, &r.cfg) {
			data = row.Content
		}
	}
	doc, err := r.decode(data)
	if err != nil {
		return nil, nil, err
	}
	r.pending = &pendingState{pr: pr, doc: doc, at: time.Now()}
	return pr, doc, nil
}

func (r *Repo) forgetPending() {
	r.pendingMu.Lock()
	r.pending = nil
	r.pendingMu.Unlock()
}

// PR returns the open pull request, or nil.
func (r *Repo) PR(ctx context.Context) (*PR, error) {
	return r.gh.openPR(ctx, r.cfg.PRBranch, r.cfg.Branch)
}

// Pull fetches the file at the branch's head. A valid one becomes the
// source's content. It reports whether the content changed.
func (r *Repo) Pull(ctx context.Context) (bool, error) {
	head, ok, err := r.gh.branch(ctx, r.cfg.Branch)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, fmt.Errorf("branch %s not found in %s", r.cfg.Branch, r.cfg.Repo)
	}
	row, err := r.row(ctx)
	if err != nil {
		return false, err
	}
	now := time.Now()
	moved := row != nil && !sameSource(row, &r.cfg)
	// A head with an error is checked again, since a change to the config
	// files may have fixed it.
	if row != nil && !moved && row.Commit == head && row.Error == "" {
		return false, r.rs.db.Ent.GitSource.UpdateOne(row).SetCheckedAt(now).Exec(ctx)
	}
	data, _, found, err := r.gh.file(ctx, head, r.cfg.Path)
	if err != nil {
		return false, err
	}
	var invalid string
	if !found && row != nil && !moved && len(row.Content) > 0 {
		// Applying a missing file would remove everything it defined, so a
		// moved or deleted file keeps the last one until the path is fixed.
		invalid = fmt.Sprintf("%s isn't on %s. Argus keeps the last version it applied. To remove what it defines, empty the file instead", r.cfg.Path, r.cfg.Branch)
	} else if err := r.Validate(ctx, data); err != nil {
		invalid = err.Error()
		log.Warn().Err(err).Str("commit", head).Msg("gitops file at the branch's head is invalid, keeping the last valid one")
	}
	up := r.rs.db.Ent.GitSource.Create().
		SetKey(r.key).SetRepo(r.cfg.Repo).SetPath(r.cfg.Path).SetBranch(r.cfg.Branch).
		SetCommit(head).SetError(invalid).SetCheckedAt(now)
	changed := false
	if invalid == "" {
		var prev []byte
		if row != nil && !moved {
			prev = row.Content
		}
		changed = !bytes.Equal(prev, data)
		up.SetContent(data).SetContentCommit(head)
	} else if moved {
		// The last valid content is from another file.
		up.SetContent(nil).SetContentCommit("")
		changed = true
	}
	if err := up.OnConflictColumns(gitsource.FieldKey).UpdateNewValues().Exec(ctx); err != nil {
		return false, err
	}
	if changed {
		// Usually the pull request was merged.
		r.forgetPending()
	}
	return changed, nil
}

// Propose commits change to the pull request branch, opening the pull
// request if none is open, and returns it.
func (r *Repo) Propose(ctx context.Context, message string, change Change) (*PR, error) {
	var pr *PR
	defer r.forgetPending()
	err := r.rs.db.WithLock(ctx, db.LockGitOps, func(ctx context.Context) error {
		var err error
		for range 3 {
			if pr, err = r.propose(ctx, message, change); !errors.Is(err, errConflict) {
				return err
			}
		}
		return err
	})
	return pr, err
}

func (r *Repo) propose(ctx context.Context, message string, change Change) (*PR, error) {
	pr, err := r.PR(ctx)
	if err != nil {
		return nil, err
	}
	if pr == nil {
		// Config validation can't see the admin API's sites, so a clash
		// between those and the config's repositories is only caught here,
		// before the reset below rewrites the branch.
		if err := r.rs.Clash(ctx, r.site, r.cfg); err != nil {
			return nil, err
		}
		// A branch left by a merged or closed pull request starts over.
		base, ok, err := r.gh.branch(ctx, r.cfg.Branch)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("branch %s not found in %s", r.cfg.Branch, r.cfg.Repo)
		}
		if _, ok, err = r.gh.branch(ctx, r.cfg.PRBranch); err != nil {
			return nil, err
		} else if ok {
			err = r.gh.resetBranch(ctx, r.cfg.PRBranch, base)
		} else {
			err = r.gh.createBranch(ctx, r.cfg.PRBranch, base)
		}
		if err != nil {
			return nil, err
		}
	}
	data, sha, _, err := r.gh.file(ctx, r.cfg.PRBranch, r.cfg.Path)
	if err != nil {
		return nil, err
	}
	doc, err := r.decode(data)
	if err != nil {
		return nil, err
	}
	if err := change(doc); err != nil {
		return nil, err
	}
	out, err := doc.Encode(data)
	if err != nil {
		return nil, err
	}
	if bytes.Equal(out, data) {
		return pr, nil
	}
	if err := r.Validate(ctx, out); err != nil {
		return nil, err
	}
	if err := r.gh.putFile(ctx, r.cfg.PRBranch, r.cfg.Path, message, out, sha); err != nil {
		return nil, err
	}
	if pr != nil {
		return pr, nil
	}
	return r.gh.createPR(ctx, r.cfg.PRBranch, r.cfg.Branch, "Config changes from the argus editor",
		"Changes made in argus's config editor. Edits made there before this is merged are added to this pull request.")
}

// Read returns argus's file as the open pull request has it, or else as the
// branch has it.
func (r *Repo) Read(ctx context.Context) (*Doc, error) {
	pr, err := r.PR(ctx)
	if err != nil {
		return nil, err
	}
	ref := r.cfg.Branch
	if pr != nil {
		ref = r.cfg.PRBranch
	}
	data, _, _, err := r.gh.file(ctx, ref, r.cfg.Path)
	if err != nil {
		return nil, err
	}
	return r.decode(data)
}

// Validate checks that the file holds only definitions, that it parses
// with argus's config files, and that the secrets it references exist: the
// deployment's for the deployment's repository, the site's for a site's. A
// site's file is checked with the applied files of the deployment's
// repository, which may define the site, and of the other sites. A key one
// of those already defines would otherwise pass here and make config sync
// leave out whichever of the two files comes later. ${VAR} isn't expanded in a repository's file,
// since anyone who can write to it could send argus's environment out in a
// URL.
func (r *Repo) Validate(ctx context.Context, data []byte) error {
	var errs []error
	if names := envRefs(string(data)); len(names) > 0 {
		errs = append(errs, fmt.Errorf("%s: the repository can't read argus's environment. Store the value as a secret in argus and reference it as ${secret:NAME}", strings.Join(names, ", ")))
	}
	apiKeys, _, err := apiSites(ctx, r.rs.db)
	if err != nil {
		return err
	}
	var sources []Content
	if r.site != "" {
		if sources, err = r.rs.applied(ctx, apiKeys, r.key); err != nil {
			return err
		}
	}
	if _, err := Effective(r.rs.local, apiKeys, append(sources, Content{r.key, data})...); err != nil {
		errs = append(errs, err)
	}
	if err := r.rs.secrets.Missing(ctx, r.site, string(data)); err != nil {
		errs = append(errs, err)
	}
	if len(errs) > 0 {
		return &InvalidError{errors.Join(errs...)}
	}
	return nil
}

// applied returns the content of every repository but the one with source
// key except, in the order Build applies them, without those that don't fit.
func (rs *Repos) applied(ctx context.Context, apiKeys []string, except string) ([]Content, error) {
	repos, err := rs.All(ctx)
	if err != nil {
		return nil, err
	}
	var out []Content
	for _, o := range repos {
		if o.key == except {
			continue
		}
		row, err := o.row(ctx)
		if err != nil {
			return nil, err
		}
		if row == nil || !sameSource(row, &o.cfg) || len(row.Content) == 0 {
			continue
		}
		next := append(slices.Clone(out), Content{o.key, row.Content})
		if _, err := Effective(rs.local, apiKeys, next...); err != nil {
			continue
		}
		out = next
	}
	return out, nil
}

var envRef = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z0-9_]*\}`)

// envRefs returns the ${VAR} references in s, without repeats.
func envRefs(s string) []string {
	return slices.Compact(slices.Sorted(slices.Values(envRef.FindAllString(s, -1))))
}

// SiteUsed returns the items of the deployment repository's applied file
// that are on site or name one of its items. Deleting a site from the admin
// API while the file has those would make config sync leave out the whole
// file.
func (rs *Repos) SiteUsed(ctx context.Context, site string) ([]string, error) {
	r := rs.Deployment()
	if r == nil {
		return nil, nil
	}
	row, err := r.row(ctx)
	if err != nil || row == nil || !sameSource(row, &r.cfg) || len(row.Content) == 0 {
		return nil, err
	}
	doc, err := Decode(row.Content)
	if err != nil {
		return nil, err
	}
	var out []string
	add := func(kind config.Kind, on, key string, refs ...string) {
		named := slices.ContainsFunc(refs, func(r string) bool { s, _ := config.ParseRef(r); return s == site })
		if on == site || named {
			out = append(out, fmt.Sprintf("%s %s", kind, config.Ref(on, key)))
		}
	}
	for _, x := range doc.Dashboards {
		var refs []string
		for _, sec := range x.Sections {
			refs = append(refs, sec.Endpoints...)
		}
		add(config.KindDashboard, x.Site, x.Key, refs...)
	}
	for _, x := range doc.Endpoints {
		var refs []string
		for _, a := range x.Alerts {
			refs = append(refs, a.Target)
		}
		add(config.KindEndpoint, x.Site, x.Key, refs...)
	}
	for _, x := range doc.Maintenance {
		add(config.KindMaintenance, x.Site, x.Key, x.Endpoints...)
	}
	for _, x := range doc.AlertTargets {
		add(config.KindAlertTarget, x.Site, x.Key)
	}
	for _, s := range doc.Sites {
		var refs []string
		for _, e := range s.DashboardEntries {
			if e.Def == nil {
				refs = append(refs, e.Key)
			}
		}
		add(config.KindSite, "", s.Key, refs...)
	}
	return out, nil
}

// Clash reports a repository other than site's that has g's file or pull
// request branch, that reads g's pull request branch, or whose pull request
// branch g reads. Config validation checks this for the config's
// repositories, but not for those of the admin API's sites.
func (rs *Repos) Clash(ctx context.Context, site string, g config.GitOps) error {
	repos, err := rs.All(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, r := range repos {
		if r.site == site {
			continue
		}
		o := r.cfg
		if o.APIURL != g.APIURL || o.Repo != g.Repo {
			continue
		}
		if o.Branch == g.Branch && o.Path == g.Path {
			errs = append(errs, fmt.Errorf("gitops.path: %s in %s is also the file of %s", g.Path, g.Repo, r.name()))
		}
		if o.PRBranch == g.PRBranch {
			errs = append(errs, fmt.Errorf("gitops.prBranch: %s in %s is also the pull request branch of %s", g.PRBranch, g.Repo, r.name()))
		}
		// Argus force-resets a pull request branch, which would discard the
		// other repository's commits.
		if g.PRBranch == o.Branch {
			errs = append(errs, fmt.Errorf("gitops.prBranch: %s in %s is the branch %s reads", g.PRBranch, g.Repo, r.name()))
		}
		if g.Branch == o.PRBranch {
			errs = append(errs, fmt.Errorf("gitops.branch: %s in %s is the pull request branch of %s", g.Branch, g.Repo, r.name()))
		}
	}
	return errors.Join(errs...)
}

func (r *Repo) name() string {
	if r.site == "" {
		return "the deployment's repository"
	}
	return "site " + r.site + "'s repository"
}
