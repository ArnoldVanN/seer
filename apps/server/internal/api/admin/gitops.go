package admin

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"connectrpc.com/connect"
	"github.com/rs/zerolog/log"
	"golang.org/x/sync/errgroup"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/alerttarget"
	"github.com/ArnoldVanN/argus/apps/server/ent/dashboard"
	"github.com/ArnoldVanN/argus/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/argus/apps/server/ent/maintenancewindow"
	"github.com/ArnoldVanN/argus/apps/server/ent/site"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/gitops"
	adminv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1/adminv1connect"
)

type GitOpsService struct{ *Service }

var _ adminv1connect.GitOpsServiceHandler = GitOpsService{}

func (s GitOpsService) GetGitOps(ctx context.Context, _ *connect.Request[adminv1.GetGitOpsRequest]) (*connect.Response[adminv1.GetGitOpsResponse], error) {
	repos, err := s.GitOps.All(ctx)
	if err != nil {
		return nil, err
	}
	type state struct {
		pr      *adminv1.PullRequest
		pullErr string
	}
	states := make([]state, len(repos))
	var g errgroup.Group
	for i, r := range repos {
		g.Go(func() (err error) {
			states[i].pr, states[i].pullErr, err = repoState(ctx, r)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	resp := &adminv1.GetGitOpsResponse{}
	for i, r := range repos {
		c, st := r.Config(), states[i]
		if r.Site() == "" {
			resp.Enabled, resp.Repo, resp.Path, resp.Branch, resp.PullRequest, resp.Error = true, c.Repo, c.Path, c.Branch, st.pr, st.pullErr
			continue
		}
		resp.Sites = append(resp.Sites, &adminv1.SiteRepository{
			Site: r.Site(), Repo: c.Repo, Path: c.Path, Branch: c.Branch, PullRequest: st.pr, Error: st.pullErr,
		})
	}
	return connect.NewResponse(resp), nil
}

// prTimeout bounds the pull request lookup of each repository, so an
// unreachable git host doesn't hold up every editor page.
const prTimeout = 3 * time.Second

// repoState returns r's open pull request and why its file isn't applied.
// The editor still loads while the git host is unreachable. Proposing
// reports the error.
func repoState(ctx context.Context, r *gitops.Repo) (*adminv1.PullRequest, string, error) {
	pctx, cancel := context.WithTimeout(ctx, prTimeout)
	pr, err := r.PR(pctx)
	cancel()
	if err != nil {
		log.Warn().Err(err).Str("repo", r.Config().Repo).Msg("gitops: looking up the pull request failed")
	}
	pullErr, err := r.Error(ctx)
	return prToProto(pr), pullErr, err
}

func errNoGitOps() error {
	return connect.NewError(connect.CodeFailedPrecondition, errors.New("the config has no gitops section, and the site has no repository, to propose changes to"))
}

func prToProto(pr *gitops.PR) *adminv1.PullRequest {
	if pr == nil {
		return nil
	}
	return &adminv1.PullRequest{Number: int32(pr.Number), Url: pr.URL}
}

func gitHostError(err error) error {
	if inv := (*gitops.InvalidError)(nil); errors.As(err, &inv) {
		return invalid([]error{inv.Err})
	}
	return connect.NewError(connect.CodeUnavailable, fmt.Errorf("gitops: %w", err))
}

// rowFunc reports whether the database has a row with the ref, whether the
// API created it, and the git source a config row comes from.
type rowFunc func(context.Context) (exists, api bool, origin string, err error)

func row[R any](only func(context.Context) (R, error), api func(R) bool, origin func(R) string) rowFunc {
	return func(ctx context.Context) (bool, bool, string, error) {
		r, err := only(ctx)
		if ent.IsNotFound(err) {
			return false, false, "", nil
		}
		if err != nil {
			return false, false, "", err
		}
		return true, api(r), origin(r), nil
	}
}

func siteRow(s *Service, key string) rowFunc {
	return row(s.DB.Ent.Site.Query().Where(site.Key(key)).Only,
		func(r *ent.Site) bool { return r.Source == site.SourceAPI }, func(r *ent.Site) string { return r.Origin })
}

func dashboardRow(s *Service, ref string) rowFunc {
	on, key := config.ParseRef(ref)
	return row(s.DB.Ent.Dashboard.Query().Where(dashboard.Site(on), dashboard.Key(key)).Only,
		func(r *ent.Dashboard) bool { return r.Source == dashboard.SourceAPI }, func(r *ent.Dashboard) string { return r.Origin })
}

func endpointRow(s *Service, ref string) rowFunc {
	on, key := config.ParseRef(ref)
	return row(s.DB.Ent.Endpoint.Query().Where(endpoint.Site(on), endpoint.Key(key)).Only,
		func(r *ent.Endpoint) bool { return r.Source == endpoint.SourceAPI }, func(r *ent.Endpoint) string { return r.Origin })
}

func maintenanceRow(s *Service, ref string) rowFunc {
	on, key := config.ParseRef(ref)
	return row(s.DB.Ent.MaintenanceWindow.Query().Where(maintenancewindow.Site(on), maintenancewindow.Key(key)).Only,
		func(r *ent.MaintenanceWindow) bool { return r.Source == maintenancewindow.SourceAPI },
		func(r *ent.MaintenanceWindow) string { return r.Origin })
}

func targetRow(s *Service, ref string) rowFunc {
	on, key := config.ParseRef(ref)
	return row(s.DB.Ent.AlertTarget.Query().Where(alerttarget.Site(on), alerttarget.Key(key)).Only,
		func(r *ent.AlertTarget) bool { return r.Source == alerttarget.SourceAPI }, func(r *ent.AlertTarget) string { return r.Origin })
}

// rowOf returns the row of kind with ref. A site's ref is its key.
func (s *Service) rowOf(kind config.Kind, ref string) rowFunc {
	switch kind {
	case config.KindSite:
		return siteRow(s, ref)
	case config.KindDashboard:
		return dashboardRow(s, ref)
	case config.KindEndpoint:
		return endpointRow(s, ref)
	case config.KindMaintenance:
		return maintenanceRow(s, ref)
	default:
		return targetRow(s, ref)
	}
}

var errTaken = errors.New("key taken")

// repoFor returns the repository a put of kind with ref on site goes to:
// the one that defines it, also only in its pull request so far, or for a
// new item the site's, or else the deployment's.
func (s *Service) repoFor(ctx context.Context, kind config.Kind, ref, site string) (*gitops.Repo, error) {
	exists, _, origin, err := s.rowOf(kind, ref)(ctx)
	if err != nil {
		return nil, err
	}
	var r *gitops.Repo
	if exists && origin != "" {
		if r, err = s.GitOps.Source(ctx, origin); err != nil {
			return nil, err
		}
	}
	if !exists {
		r, _, _ = s.pending(ctx, false, "", func(d *gitops.Doc) bool { return d.Has(kind, ref) })
	}
	if r == nil {
		if r, err = s.GitOps.For(ctx, site); err != nil {
			return nil, err
		}
	}
	if r == nil {
		return nil, errNoGitOps()
	}
	return r, nil
}

// propose commits change to argus's pull request in repo. A ref that one of
// argus's config files defines, or that an API row has, can't move there
// with a put. With createOnly, a ref anything already uses is an error, as
// in the database.
func (s *Service) propose(ctx context.Context, repo *gitops.Repo, kind config.Kind, ref string, createOnly bool, change gitops.Change) (*adminv1.PullRequest, error) {
	exists, api, origin, err := s.rowOf(kind, ref)(ctx)
	if err != nil {
		return nil, err
	}
	taken := func() error {
		return connect.NewError(connect.CodeAlreadyExists, fmt.Errorf("%s %q already exists", kind, ref))
	}
	switch {
	case createOnly && (exists || s.GitOps.Elsewhere(kind, ref)):
		return nil, taken()
	case s.GitOps.Elsewhere(kind, ref):
		return nil, configOwned(string(kind), ref)
	case api:
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("%s %q is stored in the database, not in %s", kind, ref, repo.Config().Repo))
	case exists && origin != repo.Key():
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("%s %q is defined in another repository than %s", kind, ref, repo.Config().Repo))
	}
	if createOnly {
		next := change
		change = func(d *gitops.Doc) error {
			if d.Has(kind, ref) {
				return errTaken
			}
			return next(d)
		}
	}
	pr, err := repo.Propose(ctx, fmt.Sprintf("argus: update %s %s", kind, ref), change)
	if errors.Is(err, errTaken) {
		return nil, taken()
	}
	if err != nil {
		return nil, gitHostError(err)
	}
	return prToProto(pr), nil
}

// proposeDelete removes the definition from argus's pull request in the
// repository that defines it. handled is false when no repository's file
// defines it, so the caller deletes the API row instead.
func (s *Service) proposeDelete(ctx context.Context, kind config.Kind, ref string) (pr *adminv1.PullRequest, handled bool, err error) {
	exists, _, origin, err := s.rowOf(kind, ref)(ctx)
	if err != nil {
		return nil, false, err
	}
	var repos []*gitops.Repo
	if exists && origin != "" {
		r, err := s.GitOps.Source(ctx, origin)
		if err != nil {
			return nil, false, err
		}
		if r != nil {
			repos = []*gitops.Repo{r}
		}
	} else if repos, err = s.GitOps.All(ctx); err != nil {
		// A definition only a pull request has so far has no row.
		return nil, false, err
	}
	if len(repos) == 0 {
		return nil, false, errNoGitOps()
	}
	for _, r := range repos {
		doc, err := r.Read(ctx)
		if err != nil {
			return nil, false, gitHostError(err)
		}
		if !doc.Has(kind, ref) {
			continue
		}
		got, err := r.Propose(ctx, fmt.Sprintf("argus: delete %s %s", kind, ref), gitops.Delete(kind, ref))
		if err != nil {
			return nil, true, gitHostError(err)
		}
		return prToProto(got), true, nil
	}
	return nil, false, nil
}

// proposeEndpoint proposes e as given, before defaults, so argus's file only
// holds what the editor set. A pasted or generated token, and a credential
// header, is stored in the deployment's secrets, and the file references it.
func (s *Service) proposeEndpoint(ctx context.Context, e config.Endpoint, createOnly bool) (*connect.Response[adminv1.PutEndpointResponse], error) {
	ref := config.Ref(e.Site, e.Key)
	repo, err := s.repoFor(ctx, config.KindEndpoint, ref, e.Site)
	if err != nil {
		return nil, err
	}
	scope := repo.Site()
	if e.Type == "" && e.URL == "" {
		e.Type = "push"
	}
	var stored *config.Endpoint
	if e.Type == "push" || slices.ContainsFunc(slices.Collect(maps.Keys(e.Headers)), sensitiveHeader) {
		doc, err := repo.Read(ctx)
		if err != nil {
			return nil, gitHostError(err)
		}
		stored = doc.Endpoint(ref)
	}
	if e.Type == "push" && e.Token == "" && (stored == nil || stored.Token == "") {
		if e.Token, err = newToken(); err != nil {
			return nil, err
		}
	}
	check, writes, errs := s.endpointSecrets(ctx, &e, stored, scope, scope, true)
	check.ApplyDefaults()
	if errs = append(errs, check.Validate("endpoint")...); len(errs) > 0 {
		return nil, invalid(errs)
	}
	undo, err := s.writeSecrets(ctx, writes)
	if err != nil {
		return nil, err
	}
	pr, err := s.propose(ctx, repo, config.KindEndpoint, ref, createOnly, gitops.PutEndpoint(e))
	if err != nil {
		undo()
		return nil, err
	}
	// The token resolved, as in the editor, so a generated one can be copied.
	out := e
	s.showToken(ctx, scope, &out)
	return connect.NewResponse(&adminv1.PutEndpointResponse{Endpoint: endpointToProto(out), ProposedIn: pr}), nil
}

// proposeTarget proposes t. A pasted URL or header value is stored in the
// deployment's secrets, and the file references it. Empty ones keep the
// values argus's file has.
func (s *Service) proposeTarget(ctx context.Context, t config.AlertTarget, createOnly bool) (*connect.Response[adminv1.PutAlertTargetResponse], error) {
	ref := config.Ref(t.Site, t.Key)
	repo, err := s.repoFor(ctx, config.KindAlertTarget, ref, t.Site)
	if err != nil {
		return nil, err
	}
	scope := repo.Site()
	var stored *config.AlertTarget
	if t.Type != "email" {
		doc, err := repo.Read(ctx)
		if err != nil {
			return nil, gitHostError(err)
		}
		stored = doc.AlertTarget(ref)
	}
	check, writes, errs := s.targetSecrets(ctx, &t, stored, scope, scope, true)
	if errs = append(errs, check.Validate("target", s.SMTP)...); len(errs) > 0 {
		return nil, invalid(errs)
	}
	undo, err := s.writeSecrets(ctx, writes)
	if err != nil {
		return nil, err
	}
	pr, err := s.propose(ctx, repo, config.KindAlertTarget, ref, createOnly, gitops.PutAlertTarget(t))
	if err != nil {
		undo()
		return nil, err
	}
	return connect.NewResponse(&adminv1.PutAlertTargetResponse{Target: targetToProto(withoutSecrets(t)), ProposedIn: pr}), nil
}

// repoNames returns a function that names the repository a config row with
// origin is defined in, or "" for the config files and the database.
func (s *Service) repoNames(ctx context.Context) (func(origin string) string, error) {
	repos, err := s.GitOps.All(ctx)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, r := range repos {
		names[r.Key()] = r.Config().Repo
	}
	return func(origin string) string { return names[origin] }, nil
}

// repoOf names the repository a config row with origin is defined in, or
// "" for the config files and the database.
func (s *Service) repoOf(ctx context.Context, origin string) string {
	r, err := s.GitOps.Source(ctx, origin)
	if err != nil {
		log.Warn().Err(err).Str("origin", origin).Msg("gitops: looking up the repository failed")
	}
	if r == nil {
		return ""
	}
	return r.Config().Repo
}

// pending returns argus's file in the repository that defines an item, and
// its open pull request if any. found and origin describe the item's row:
// a row from elsewhere, the database or the config files, has a nil file.
// Without a row, the item may be in any repository's pull request, and has
// returns whether a file defines it. The file holds only what the editor
// set, without the defaults the stored definitions have, so saving the form
// commits only the change.
func (s *Service) pending(ctx context.Context, found bool, origin string, has func(*gitops.Doc) bool) (*gitops.Repo, *adminv1.PullRequest, *gitops.Doc) {
	var repos []*gitops.Repo
	var err error
	if found {
		var r *gitops.Repo
		if origin != "" {
			r, err = s.GitOps.Source(ctx, origin)
		}
		if r != nil {
			repos = []*gitops.Repo{r}
		}
	} else {
		repos, err = s.GitOps.All(ctx)
	}
	if err != nil {
		log.Warn().Err(err).Msg("gitops: listing the repositories failed, showing the applied definition")
		return nil, nil, nil
	}
	for _, r := range repos {
		pr, doc, err := r.Pending(ctx)
		if err != nil {
			log.Warn().Err(err).Str("repo", r.Config().Repo).Msg("gitops: reading argus's file failed, showing the applied definition")
			continue
		}
		if has(doc) {
			return r, prToProto(pr), doc
		}
	}
	return nil, nil, nil
}
