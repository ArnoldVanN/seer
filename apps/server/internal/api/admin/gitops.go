package admin

import (
	"context"
	"errors"
	"fmt"
	"os"

	"connectrpc.com/connect"
	"github.com/rs/zerolog/log"

	"github.com/ArnoldVanN/seer/apps/server/ent"
	"github.com/ArnoldVanN/seer/apps/server/ent/alerttarget"
	"github.com/ArnoldVanN/seer/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/seer/apps/server/internal/config"
	"github.com/ArnoldVanN/seer/apps/server/internal/gitops"
	adminv1 "github.com/ArnoldVanN/seer/packages/protos/gen/go/seer/admin/v1"
)

func (s *Service) GetGitOps(ctx context.Context, _ *connect.Request[adminv1.GetGitOpsRequest]) (*connect.Response[adminv1.GetGitOpsResponse], error) {
	if s.GitOps == nil {
		return connect.NewResponse(&adminv1.GetGitOpsResponse{}), nil
	}
	g := s.GitOps.Config()
	// The editor still loads while the git host is unreachable. Proposing
	// reports the error.
	pr, err := s.GitOps.PR(ctx)
	if err != nil {
		log.Warn().Err(err).Str("repo", g.Repo).Msg("gitops: looking up the pull request failed")
	}
	pullErr, err := s.GitOps.Error(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.GetGitOpsResponse{
		Enabled:     true,
		Repo:        g.Repo,
		Path:        g.Path,
		Branch:      g.Branch,
		PullRequest: prToProto(pr),
		Error:       pullErr,
	}), nil
}

func errNoGitOps() error {
	return connect.NewError(connect.CodeFailedPrecondition, errors.New("the config has no gitops section to propose changes to"))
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

// rowFunc reports whether the database has a row with the key, and whether
// the API created it.
type rowFunc func(context.Context) (exists, api bool, err error)

func row[R any](only func(context.Context) (R, error), api func(R) bool) rowFunc {
	return func(ctx context.Context) (bool, bool, error) {
		r, err := only(ctx)
		if ent.IsNotFound(err) {
			return false, false, nil
		}
		if err != nil {
			return false, false, err
		}
		return true, api(r), nil
	}
}

var errTaken = errors.New("key taken")

// propose commits change to seer's pull request. A key that one of seer's
// other config files defines, or that an API row has, can't move there
// with a put. With createOnly, a key anything already uses is an error,
// as in the database.
func (s *Service) propose(ctx context.Context, kind config.Kind, key string, row rowFunc, createOnly bool, change gitops.Change) (*adminv1.PullRequest, error) {
	if s.GitOps == nil {
		return nil, errNoGitOps()
	}
	exists, api, err := row(ctx)
	if err != nil {
		return nil, err
	}
	taken := func() error {
		return connect.NewError(connect.CodeAlreadyExists, fmt.Errorf("%s with key %q already exists", kind, key))
	}
	switch {
	case createOnly && (exists || s.GitOps.Elsewhere(kind, key)):
		return nil, taken()
	case s.GitOps.Elsewhere(kind, key):
		return nil, configOwned(string(kind), key)
	case api:
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("%s %q is stored in the database, not in %s", kind, key, s.GitOps.Config().Repo))
	}
	if createOnly {
		next := change
		change = func(d *gitops.Doc) error {
			if d.Has(kind, key) {
				return errTaken
			}
			return next(d)
		}
	}
	pr, err := s.GitOps.Propose(ctx, fmt.Sprintf("seer: update %s %s", kind, key), change)
	if errors.Is(err, errTaken) {
		return nil, taken()
	}
	if err != nil {
		return nil, gitHostError(err)
	}
	return prToProto(pr), nil
}

// proposeDelete removes the definition from seer's pull request. handled is
// false when seer's file doesn't define it, so the caller deletes the API
// row instead.
func (s *Service) proposeDelete(ctx context.Context, kind config.Kind, key string) (pr *adminv1.PullRequest, handled bool, err error) {
	if s.GitOps == nil {
		return nil, false, errNoGitOps()
	}
	doc, err := s.GitOps.Read(ctx)
	if err != nil {
		return nil, false, gitHostError(err)
	}
	if !doc.Has(kind, key) {
		return nil, false, nil
	}
	got, err := s.GitOps.Propose(ctx, fmt.Sprintf("seer: delete %s %s", kind, key), gitops.Delete(kind, key))
	if err != nil {
		return nil, true, gitHostError(err)
	}
	return prToProto(got), true, nil
}

// proposeEndpoint proposes e as given, before defaults, so seer's file only
// holds what the editor set. A push endpoint's token must be a ${VAR}
// reference, which keeps the secret out of the repository.
func (s *Service) proposeEndpoint(ctx context.Context, e config.Endpoint, createOnly bool) (*connect.Response[adminv1.PutEndpointResponse], error) {
	if s.GitOps == nil {
		return nil, errNoGitOps()
	}
	if e.Type == "" && e.URL == "" {
		e.Type = "push"
	}
	if e.Type == "push" && e.Token == "" {
		doc, err := s.GitOps.Read(ctx)
		if err != nil {
			return nil, gitHostError(err)
		}
		if d := doc.Endpoint(e.Key); d != nil {
			e.Token = d.Token
		}
	}
	var errs []error
	if e.Type == "push" && !gitops.HasEnvRef(e.Token) {
		errs = append(errs, errors.New("token: a push endpoint in the repository needs its token as a ${VAR} reference to a secret in seer's environment"))
	}
	if unset := gitops.Unset(e.Token); len(unset) > 0 {
		return nil, invalid(append(errs, unset...))
	}
	check := e
	check.Token = os.ExpandEnv(e.Token)
	check.ApplyDefaults()
	if errs = append(errs, check.Validate("endpoint")...); len(errs) > 0 {
		return nil, invalid(errs)
	}
	pr, err := s.propose(ctx, config.KindEndpoint, e.Key,
		row(s.DB.Ent.Endpoint.Query().Where(endpoint.Key(e.Key)).Only, func(r *ent.Endpoint) bool { return r.Source == endpoint.SourceAPI }),
		createOnly, gitops.PutEndpoint(e))
	if err != nil {
		return nil, err
	}
	out := endpointToProto(check)
	out.Token = e.Token
	return connect.NewResponse(&adminv1.PutEndpointResponse{Endpoint: out, ProposedIn: pr}), nil
}

// proposeTarget proposes t. Its URL and header values must be ${VAR}
// references, which keeps credentials out of the repository. Empty ones keep
// the values seer's file has.
func (s *Service) proposeTarget(ctx context.Context, t config.AlertTarget, createOnly bool) (*connect.Response[adminv1.PutAlertTargetResponse], error) {
	if s.GitOps == nil {
		return nil, errNoGitOps()
	}
	blank := t.URL == ""
	for _, v := range t.Headers {
		blank = blank || v == ""
	}
	if blank && t.Type != "email" {
		doc, err := s.GitOps.Read(ctx)
		if err != nil {
			return nil, gitHostError(err)
		}
		if stored := doc.AlertTarget(t.Key); stored != nil && stored.Type == t.Type {
			if t.URL == "" {
				t.URL = stored.URL
			}
			for k, v := range t.Headers {
				if v == "" {
					t.Headers[k] = stored.Headers[k]
				}
			}
		}
	}
	var errs []error
	refs := []string{t.URL}
	if t.Type != "email" && t.URL != "" && !gitops.HasEnvRef(t.URL) {
		errs = append(errs, errors.New("url: in the repository, the URL must reference a secret in seer's environment as ${VAR}"))
	}
	check := t
	check.URL = os.ExpandEnv(t.URL)
	if len(t.Headers) > 0 {
		check.Headers = map[string]string{}
	}
	for k, v := range t.Headers {
		if v != "" && !gitops.HasEnvRef(v) {
			errs = append(errs, fmt.Errorf("header %s: in the repository, header values must be ${VAR} references to secrets in seer's environment", k))
		}
		refs = append(refs, v)
		check.Headers[k] = os.ExpandEnv(v)
	}
	if unset := gitops.Unset(refs...); len(unset) > 0 {
		return nil, invalid(append(errs, unset...))
	}
	if errs = append(errs, check.Validate("target", s.SMTP)...); len(errs) > 0 {
		return nil, invalid(errs)
	}
	if t.Site != "" {
		if err := s.checkNoOtherSites(ctx, t); err != nil {
			return nil, err
		}
	}
	pr, err := s.propose(ctx, config.KindAlertTarget, t.Key,
		row(s.DB.Ent.AlertTarget.Query().Where(alerttarget.Key(t.Key)).Only, func(r *ent.AlertTarget) bool { return r.Source == alerttarget.SourceAPI }),
		createOnly, gitops.PutAlertTarget(t))
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.PutAlertTargetResponse{Target: targetToProto(withoutSecrets(t)), ProposedIn: pr}), nil
}

// repoOf names the repository a config row with origin is defined in.
func (s *Service) repoOf(origin string) string {
	if origin == gitops.Deployment && s.GitOps != nil {
		return s.GitOps.Config().Repo
	}
	return ""
}

// pending returns seer's file for a row from the repository, or one that
// only the pull request adds so far, and the open pull request if any. A row
// from elsewhere, the database or the config files, has a nil file. The
// file keeps its ${VAR} references, which the stored definitions have
// replaced with their values, so saving the form never commits them.
func (s *Service) pending(ctx context.Context, elsewhere bool) (*adminv1.PullRequest, *gitops.Doc) {
	if s.GitOps == nil || elsewhere {
		return nil, nil
	}
	pr, doc, err := s.GitOps.Pending(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("gitops: reading seer's file failed, showing the applied definition")
		return nil, nil
	}
	return prToProto(pr), doc
}
