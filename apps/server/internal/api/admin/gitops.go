package admin

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"connectrpc.com/connect"
	"github.com/rs/zerolog/log"

	"github.com/ArnoldVanN/seer/apps/server/ent"
	"github.com/ArnoldVanN/seer/apps/server/ent/alerttarget"
	"github.com/ArnoldVanN/seer/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/seer/apps/server/internal/config"
	"github.com/ArnoldVanN/seer/apps/server/internal/gitops"
	adminv1 "github.com/ArnoldVanN/seer/packages/protos/gen/go/seer/admin/v1"
	"github.com/ArnoldVanN/seer/packages/protos/gen/go/seer/admin/v1/adminv1connect"
)

type GitOpsService struct{ *Service }

var _ adminv1connect.GitOpsServiceHandler = GitOpsService{}

func (s GitOpsService) GetGitOps(ctx context.Context, _ *connect.Request[adminv1.GetGitOpsRequest]) (*connect.Response[adminv1.GetGitOpsResponse], error) {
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
// holds what the editor set. A pasted or generated token, and a credential
// header, is stored in the deployment's secrets, and the file references it.
func (s *Service) proposeEndpoint(ctx context.Context, e config.Endpoint, createOnly bool) (*connect.Response[adminv1.PutEndpointResponse], error) {
	if s.GitOps == nil {
		return nil, errNoGitOps()
	}
	if e.Type == "" && e.URL == "" {
		e.Type = "push"
	}
	var stored *config.Endpoint
	if e.Type == "push" || slices.ContainsFunc(slices.Collect(maps.Keys(e.Headers)), sensitiveHeader) {
		doc, err := s.GitOps.Read(ctx)
		if err != nil {
			return nil, gitHostError(err)
		}
		stored = doc.Endpoint(e.Key)
	}
	if e.Type == "push" && e.Token == "" && (stored == nil || stored.Token == "") {
		var err error
		if e.Token, err = newToken(); err != nil {
			return nil, err
		}
	}
	check, writes, errs := s.endpointSecrets(ctx, &e, stored, "", "", true)
	check.ApplyDefaults()
	if errs = append(errs, check.Validate("endpoint")...); len(errs) > 0 {
		return nil, invalid(errs)
	}
	undo, err := s.writeSecrets(ctx, writes)
	if err != nil {
		return nil, err
	}
	pr, err := s.propose(ctx, config.KindEndpoint, e.Key,
		row(s.DB.Ent.Endpoint.Query().Where(endpoint.Key(e.Key)).Only, func(r *ent.Endpoint) bool { return r.Source == endpoint.SourceAPI }),
		createOnly, gitops.PutEndpoint(e))
	if err != nil {
		undo()
		return nil, err
	}
	// The token resolved, as in the editor, so a generated one can be copied.
	out := e
	s.showToken(ctx, "", &out)
	return connect.NewResponse(&adminv1.PutEndpointResponse{Endpoint: endpointToProto(out), ProposedIn: pr}), nil
}

// proposeTarget proposes t. A pasted URL or header value is stored in the
// deployment's secrets, and the file references it. Empty ones keep the
// values seer's file has.
func (s *Service) proposeTarget(ctx context.Context, t config.AlertTarget, createOnly bool) (*connect.Response[adminv1.PutAlertTargetResponse], error) {
	if s.GitOps == nil {
		return nil, errNoGitOps()
	}
	var stored *config.AlertTarget
	if t.Type != "email" {
		doc, err := s.GitOps.Read(ctx)
		if err != nil {
			return nil, gitHostError(err)
		}
		stored = doc.AlertTarget(t.Key)
	}
	check, writes, errs := s.targetSecrets(ctx, &t, stored, "", "", true)
	if errs = append(errs, check.Validate("target", s.SMTP)...); len(errs) > 0 {
		return nil, invalid(errs)
	}
	if t.Site != "" {
		if err := s.checkNoOtherSites(ctx, t); err != nil {
			return nil, err
		}
	}
	undo, err := s.writeSecrets(ctx, writes)
	if err != nil {
		return nil, err
	}
	pr, err := s.propose(ctx, config.KindAlertTarget, t.Key,
		row(s.DB.Ent.AlertTarget.Query().Where(alerttarget.Key(t.Key)).Only, func(r *ent.AlertTarget) bool { return r.Source == alerttarget.SourceAPI }),
		createOnly, gitops.PutAlertTarget(t))
	if err != nil {
		undo()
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
// file holds only what the editor set, without the defaults the stored
// definitions have, so saving the form commits only the change.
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
