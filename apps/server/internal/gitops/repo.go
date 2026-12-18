// Package gitops pulls definitions from a git repository and proposes config
// editor changes to it, as commits to one pull request that stays open until
// it's merged or closed. Seer owns one file in the repository.
package gitops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/ArnoldVanN/seer/apps/server/ent"
	"github.com/ArnoldVanN/seer/apps/server/ent/gitsource"
	"github.com/ArnoldVanN/seer/apps/server/internal/config"
	"github.com/ArnoldVanN/seer/apps/server/internal/store/db"
)

// Deployment is the source key of the repository under gitops in the config
// file.
const Deployment = "deployment"

// Content is a source's file.
type Content struct {
	Key  string
	Data []byte
}

// Effective parses seer's config files together with the sources' files,
// marking each definition from a source with its key.
func Effective(local []config.File, sources ...Content) (*config.Config, error) {
	files := append([]config.File(nil), local...)
	origin := map[string]string{}
	own, err := config.ParseFiles(local...)
	if err != nil {
		return nil, err
	}
	for _, s := range sources {
		doc, err := Decode(s.Data)
		if err != nil {
			return nil, fmt.Errorf("gitops %s: %w", s.Key, err)
		}
		if err := fitsImplicit(own, doc); err != nil {
			return nil, fmt.Errorf("gitops %s: %w", s.Key, err)
		}
		for kind, keys := range doc.keys() {
			for _, k := range keys {
				origin[config.OriginKey(kind, k)] = s.Key
			}
		}
		files = append(files, config.File{Name: "gitops " + s.Key, Data: s.Data})
	}
	cfg, err := config.ParseFiles(files...)
	if err != nil {
		return nil, err
	}
	if err := cfg.SetOrigin(origin); err != nil {
		return nil, err
	}
	return cfg, nil
}

// fitsImplicit rejects a file that would replace what the config files get
// implicitly. Without sites, the config files' dashboards are on one implicit
// site answering every hostname, which a site from the repository would
// replace. Without dashboards, their endpoints are on one implicit
// dashboard, which a dashboard from the repository would replace.
func fitsImplicit(own *config.Config, doc *Doc) error {
	if len(doc.Sites) > 0 && len(own.Sites) == 1 && own.Sites[0].TopLevelDashboards {
		return errors.New("the config files define no sites, so the repository can't add one. Define the sites in the config files first")
	}
	if len(doc.Dashboards) > 0 && len(own.Dashboards) == 1 && own.Dashboards[0].TopLevelEndpoints {
		return errors.New("the config files define no dashboards, so the repository can't add one. Define a dashboard in the config files first")
	}
	return nil
}

// Build returns the config to sync: cfg with the last valid content of each
// configured source. If the sources no longer fit cfg, which a change to
// cfg can cause, it's cfg alone, and the sources record why.
func Build(ctx context.Context, d *db.DB, cfg *config.Config) (*config.Config, error) {
	if cfg.GitOps == nil {
		return cfg, nil
	}
	row, err := d.Ent.GitSource.Query().Where(gitsource.Key(Deployment)).Only(ctx)
	if ent.IsNotFound(err) {
		return cfg, nil
	}
	if err != nil {
		return nil, err
	}
	if !sameSource(row, cfg.GitOps) || len(row.Content) == 0 {
		return cfg, nil
	}
	eff, err := Effective(cfg.Files, Content{Deployment, row.Content})
	if err != nil {
		log.Error().Err(err).Str("source", Deployment).Msg("gitops file doesn't fit the config files, syncing without it")
		if uerr := d.Ent.GitSource.UpdateOne(row).SetError(err.Error()).Exec(ctx); uerr != nil {
			return nil, uerr
		}
		return cfg, nil
	}
	// An error from a config files change that has been undone since. While
	// the head isn't the applied content, the error is the head's.
	if row.Error != "" && row.Commit == row.ContentCommit {
		if err := d.Ent.GitSource.UpdateOne(row).SetError("").Exec(ctx); err != nil {
			return nil, err
		}
	}
	return eff, nil
}

func sameSource(row *ent.GitSource, g *config.GitOps) bool {
	return row.Repo == g.Repo && row.Path == g.Path && row.Branch == g.Branch
}

type Repo struct {
	cfg config.GitOps
	gh  *github
	db  *db.DB
	// Seer's config files, which the repository's file must parse with.
	local []config.File
	// Keys the config files define, which only change there.
	elsewhere map[string]bool

	pendingMu sync.Mutex
	pending   *pendingState
}

type pendingState struct {
	pr  *PR
	doc *Doc
	at  time.Time
}

// pendingTTL bounds how stale Pending's answer is when the pull request
// changes outside seer, such as a merge or a commit pushed to its branch.
const pendingTTL = 5 * time.Second

// New returns nil when cfg has no gitops section. cfg is the config as
// loaded from the config files.
func New(d *db.DB, cfg *config.Config) *Repo {
	g := cfg.GitOps
	if g == nil {
		return nil
	}
	r := &Repo{cfg: *g, gh: newGitHub(g.APIURL, g.Repo, g.Token), db: d, local: cfg.Files, elsewhere: map[string]bool{}}
	for kind, keys := range configKeys(cfg) {
		for _, k := range keys {
			r.elsewhere[config.OriginKey(kind, k)] = true
		}
	}
	return r
}

func configKeys(cfg *config.Config) map[config.Kind][]string {
	out := map[config.Kind][]string{}
	for _, x := range cfg.Sites {
		out[config.KindSite] = append(out[config.KindSite], x.Key)
	}
	for _, x := range cfg.Dashboards {
		if !x.TopLevelEndpoints {
			out[config.KindDashboard] = append(out[config.KindDashboard], x.Key)
		}
	}
	for _, x := range cfg.Endpoints {
		out[config.KindEndpoint] = append(out[config.KindEndpoint], x.Key)
	}
	for _, x := range cfg.Maintenance {
		out[config.KindMaintenance] = append(out[config.KindMaintenance], x.Key)
	}
	for _, x := range cfg.AlertTargets {
		out[config.KindAlertTarget] = append(out[config.KindAlertTarget], x.Key)
	}
	return out
}

func (r *Repo) Config() config.GitOps { return r.cfg }

// Elsewhere reports whether seer's config files define kind with key, so it
// can only change there.
func (r *Repo) Elsewhere(kind config.Kind, key string) bool {
	return r.elsewhere[config.OriginKey(kind, key)]
}

// InvalidError is a change that would leave the config invalid.
type InvalidError struct{ Err error }

func (e *InvalidError) Error() string { return e.Err.Error() }
func (e *InvalidError) Unwrap() error { return e.Err }

// Error returns why the file at the branch's head isn't applied, or "".
func (r *Repo) Error(ctx context.Context) (string, error) {
	row, err := r.db.Ent.GitSource.Query().Where(gitsource.Key(Deployment)).Only(ctx)
	if ent.IsNotFound(err) {
		return "", nil
	}
	if err != nil || !sameSource(row, &r.cfg) {
		return "", err
	}
	return row.Error, nil
}

// Pending returns the open pull request and seer's file as the pull request
// has it. Without a pull request, it's the file seer last applied, which
// Postgres holds. Either way the file is as written, with its ${VAR}
// references, unlike the definitions config sync stores.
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
		row, err := r.db.Ent.GitSource.Query().Where(gitsource.Key(Deployment)).Only(ctx)
		if err != nil && !ent.IsNotFound(err) {
			return nil, nil, err
		}
		if row != nil && sameSource(row, &r.cfg) {
			data = row.Content
		}
	}
	doc, err := Decode(data)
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
	row, err := r.db.Ent.GitSource.Query().Where(gitsource.Key(Deployment)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return false, err
	}
	now := time.Now()
	moved := row != nil && !sameSource(row, &r.cfg)
	// A head with an error is checked again, since a change to the config
	// files may have fixed it.
	if row != nil && !moved && row.Commit == head && row.Error == "" {
		return false, r.db.Ent.GitSource.UpdateOne(row).SetCheckedAt(now).Exec(ctx)
	}
	data, _, found, err := r.gh.file(ctx, head, r.cfg.Path)
	if err != nil {
		return false, err
	}
	var invalid string
	if !found && row != nil && !moved && len(row.Content) > 0 {
		// Applying a missing file would remove everything it defined, so a
		// moved or deleted file keeps the last one until the path is fixed.
		invalid = fmt.Sprintf("%s isn't on %s. Seer keeps the last version it applied. To remove what it defines, empty the file instead", r.cfg.Path, r.cfg.Branch)
	} else if err := r.Validate(data); err != nil {
		invalid = err.Error()
		log.Warn().Err(err).Str("commit", head).Msg("gitops file at the branch's head is invalid, keeping the last valid one")
	}
	up := r.db.Ent.GitSource.Create().
		SetKey(Deployment).SetRepo(r.cfg.Repo).SetPath(r.cfg.Path).SetBranch(r.cfg.Branch).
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
	err := r.db.WithLock(ctx, db.LockGitOps, func(ctx context.Context) error {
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
	doc, err := Decode(data)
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
	if err := r.Validate(out); err != nil {
		return nil, err
	}
	if err := r.gh.putFile(ctx, r.cfg.PRBranch, r.cfg.Path, message, out, sha); err != nil {
		return nil, err
	}
	if pr != nil {
		return pr, nil
	}
	return r.gh.createPR(ctx, r.cfg.PRBranch, r.cfg.Branch, "Config changes from the seer editor",
		"Changes made in seer's config editor. Edits made there before this is merged are added to this pull request.")
}

// Read returns seer's file as the open pull request has it, or else as the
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
	return Decode(data)
}

// Validate checks that the file holds only definitions, that it parses
// with seer's config files, and that the variables it references are set in
// seer's environment.
func (r *Repo) Validate(data []byte) error {
	errs := Unset(string(data))
	if _, err := Effective(r.local, Content{Deployment, data}); err != nil {
		errs = append(errs, err)
	}
	if len(errs) > 0 {
		return &InvalidError{errors.Join(errs...)}
	}
	return nil
}

var envRef = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// HasEnvRef reports whether s references a variable as ${NAME}.
func HasEnvRef(s string) bool { return envRef.MatchString(s) }

// Unset returns an error for each variable the values reference that isn't
// set in seer's environment.
func Unset(values ...string) []error {
	var errs []error
	seen := map[string]bool{}
	for _, v := range values {
		for _, m := range envRef.FindAllStringSubmatch(v, -1) {
			if _, ok := os.LookupEnv(m[1]); !ok && !seen[m[1]] {
				errs = append(errs, fmt.Errorf("${%s} isn't set in seer's environment", m[1]))
			}
			seen[m[1]] = true
		}
	}
	return errs
}
