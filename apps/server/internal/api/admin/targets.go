package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"

	"connectrpc.com/connect"
	"entgo.io/ent/dialect/sql"

	"github.com/ArnoldVanN/seer/apps/server/ent"
	"github.com/ArnoldVanN/seer/apps/server/ent/alerttarget"
	"github.com/ArnoldVanN/seer/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/seer/apps/server/internal/config"
	"github.com/ArnoldVanN/seer/apps/server/internal/gitops"
	adminv1 "github.com/ArnoldVanN/seer/packages/protos/gen/go/seer/admin/v1"
)

func (s *Service) PutAlertTarget(ctx context.Context, req *connect.Request[adminv1.PutAlertTargetRequest]) (*connect.Response[adminv1.PutAlertTargetResponse], error) {
	in := req.Msg.GetTarget()
	if in == nil {
		return nil, invalid([]error{errors.New("target is required")})
	}
	t := targetFromProto(in)
	var errs []error
	if t.Site != "" && !config.ValidKey(t.Site) {
		errs = append(errs, fmt.Errorf("site: invalid key %q", t.Site))
	}
	if req.Msg.Propose {
		if len(errs) > 0 {
			return nil, invalid(errs)
		}
		return s.proposeTarget(ctx, t, req.Msg.CreateOnly)
	}
	if err := s.keepSecrets(ctx, &t); err != nil {
		return nil, err
	}
	errs = append(errs, t.Validate("target", s.SMTP)...)
	if len(errs) > 0 {
		return nil, invalid(errs)
	}
	if !req.Msg.CreateOnly && t.Site != "" {
		if err := s.checkNoOtherSites(ctx, t); err != nil {
			return nil, err
		}
	}
	spec, err := json.Marshal(t)
	if err != nil {
		return nil, err
	}
	create := s.DB.Ent.AlertTarget.Create().
		SetKey(t.Key).
		SetSpec(spec).
		SetSite(t.Site).
		SetSource(alerttarget.SourceAPI)
	if req.Msg.CreateOnly {
		err = created(create.Exec(ctx), "an alert target", t.Key)
	} else {
		err = guarded(create.OnConflict(sql.ConflictColumns(alerttarget.FieldKey), sql.ResolveWithNewValues(), onlyAPI(alerttarget.FieldSource)).Exec(ctx), "alert target", t.Key)
	}
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.PutAlertTargetResponse{Target: targetToProto(withoutSecrets(t))}), nil
}

// checkNoOtherSites fails when an enabled endpoint outside t's site, or a
// check template, sends to t, since t's site would no longer allow it.
// Enabling an endpoint checks its targets again.
func (s *Service) checkNoOtherSites(ctx context.Context, t config.AlertTarget) error {
	sendsTo := func(spec []byte) (bool, error) {
		var e config.Endpoint
		if err := json.Unmarshal(spec, &e); err != nil {
			return false, err
		}
		return slices.ContainsFunc(e.Alerts, func(a config.Alert) bool { return a.Target == t.Key }), nil
	}
	eps, err := s.DB.Ent.Endpoint.Query().Where(endpoint.SiteNEQ(t.Site), endpoint.Enabled(true)).All(ctx)
	if err != nil {
		return err
	}
	for _, e := range eps {
		if ok, err := sendsTo(e.Spec); err != nil {
			return fmt.Errorf("endpoint %s: decode spec: %w", e.Key, err)
		} else if ok {
			return connect.NewError(connect.CodeFailedPrecondition,
				fmt.Errorf("endpoint %q sends alerts to %q and isn't on site %s", e.Key, t.Key, t.Site))
		}
	}
	tmpls, err := s.DB.Ent.CheckTemplate.Query().All(ctx)
	if err != nil {
		return err
	}
	for _, c := range tmpls {
		if ok, err := sendsTo(c.Spec); err != nil {
			return fmt.Errorf("check template %s: decode spec: %w", c.Key, err)
		} else if ok {
			return connect.NewError(connect.CodeFailedPrecondition,
				fmt.Errorf("check template %q sends alerts to %q, and templates can only use global targets", c.Key, t.Key))
		}
	}
	return nil
}

func (s *Service) DeleteAlertTarget(ctx context.Context, req *connect.Request[adminv1.DeleteAlertTargetRequest]) (*connect.Response[adminv1.DeleteAlertTargetResponse], error) {
	key := req.Msg.Key
	if req.Msg.Propose {
		if pr, ok, err := s.proposeDelete(ctx, config.KindAlertTarget, key); err != nil || ok {
			return connect.NewResponse(&adminv1.DeleteAlertTargetResponse{ProposedIn: pr}), err
		}
	}
	n, err := s.DB.Ent.AlertTarget.Delete().
		Where(alerttarget.Key(key), alerttarget.SourceEQ(alerttarget.SourceAPI)).
		Exec(ctx)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		if err := s.checkNotConfig(ctx, s.DB.Ent.AlertTarget.Query().Where(alerttarget.Key(key)).Exist, "alert target", key); err != nil {
			return nil, err
		}
	}
	return connect.NewResponse(&adminv1.DeleteAlertTargetResponse{}), nil
}

func (s *Service) ListAlertTargets(ctx context.Context, _ *connect.Request[adminv1.ListAlertTargetsRequest]) (*connect.Response[adminv1.ListAlertTargetsResponse], error) {
	rows, err := s.DB.Ent.AlertTarget.Query().Order(ent.Asc(alerttarget.FieldKey)).All(ctx)
	if err != nil {
		return nil, err
	}
	resp := &adminv1.ListAlertTargetsResponse{}
	for _, r := range rows {
		t, err := decodeTarget(r)
		if err != nil {
			return nil, err
		}
		resp.Targets = append(resp.Targets, &adminv1.Item{Key: r.Key, Source: source(string(r.Source)),
			Repo: s.repoOf(r.Origin), Site: r.Site, Type: t.Type})
	}
	return connect.NewResponse(resp), nil
}

func (s *Service) GetAlertTarget(ctx context.Context, req *connect.Request[adminv1.GetAlertTargetRequest]) (*connect.Response[adminv1.GetAlertTargetResponse], error) {
	r, err := s.DB.Ent.AlertTarget.Query().Where(alerttarget.Key(req.Msg.Key)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	}
	if pr, doc := s.pending(ctx, r != nil && r.Origin != gitops.Deployment); doc != nil {
		if def := doc.AlertTarget(req.Msg.Key); def != nil {
			resp := &adminv1.GetAlertTargetResponse{
				Target: targetToProto(withoutSecrets(*def)), Source: source("config"), Repo: s.GitOps.Config().Repo, ProposedIn: pr,
			}
			if u, err := url.Parse(os.ExpandEnv(def.URL)); err == nil {
				resp.UrlHost = u.Host
			}
			return connect.NewResponse(resp), nil
		}
	}
	if r == nil {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no alert target %q", req.Msg.Key))
	}
	t, err := decodeTarget(r)
	if err != nil {
		return nil, err
	}
	resp := &adminv1.GetAlertTargetResponse{Target: targetToProto(withoutSecrets(t)), Source: source(string(r.Source)), Repo: s.repoOf(r.Origin)}
	if u, err := url.Parse(t.URL); err == nil {
		resp.UrlHost = u.Host
	}
	return connect.NewResponse(resp), nil
}

// decodeTarget reads a row's spec, with the key and site from its columns.
func decodeTarget(r *ent.AlertTarget) (config.AlertTarget, error) {
	var t config.AlertTarget
	if err := json.Unmarshal(r.Spec, &t); err != nil {
		return t, fmt.Errorf("alert target %s: decode spec: %w", r.Key, err)
	}
	t.Key, t.Site = r.Key, r.Site
	return t, nil
}

// withoutSecrets empties the URL and header values. Editors may change a
// target but not read back credentials that an admin, a service or the
// config file set.
func withoutSecrets(t config.AlertTarget) config.AlertTarget {
	t.URL = ""
	if len(t.Headers) > 0 {
		h := make(map[string]string, len(t.Headers))
		for k := range t.Headers {
			h[k] = ""
		}
		t.Headers = h
	}
	return t
}

// keepSecrets fills an empty URL or header value from the stored target of
// the same type, the counterpart of withoutSecrets.
func (s *Service) keepSecrets(ctx context.Context, t *config.AlertTarget) error {
	blankHeader := false
	for _, v := range t.Headers {
		blankHeader = blankHeader || v == ""
	}
	if t.Type == "email" || (t.URL != "" && !blankHeader) {
		return nil
	}
	r, err := s.DB.Ent.AlertTarget.Query().Where(alerttarget.Key(t.Key), alerttarget.SourceEQ(alerttarget.SourceAPI)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	stored, err := decodeTarget(r)
	if err != nil {
		return err
	}
	if stored.Type != t.Type {
		return nil
	}
	if t.URL == "" {
		t.URL = stored.URL
	}
	for k, v := range t.Headers {
		if v == "" {
			t.Headers[k] = stored.Headers[k]
		}
	}
	return nil
}

// checkTargets returns an error for each alert target e names that doesn't
// exist or that e's site may not use.
func (s *Service) checkTargets(ctx context.Context, e config.Endpoint) ([]error, error) {
	var want []string
	for _, a := range e.Alerts {
		if a.Target != "" && !slices.Contains(want, a.Target) {
			want = append(want, a.Target)
		}
	}
	if len(want) == 0 {
		return nil, nil
	}
	rows, err := s.DB.Ent.AlertTarget.Query().Where(alerttarget.KeyIn(want...)).All(ctx)
	if err != nil {
		return nil, err
	}
	var errs []error
	for _, k := range want {
		i := slices.IndexFunc(rows, func(r *ent.AlertTarget) bool { return r.Key == k })
		switch {
		case i < 0:
			errs = append(errs, fmt.Errorf("unknown alert target %q", k))
		case !(config.AlertTarget{Site: rows[i].Site}).UsableFrom(e.Site):
			errs = append(errs, fmt.Errorf("alert target %q belongs to site %s", k, rows[i].Site))
		}
	}
	return errs, nil
}

func targetFromProto(in *adminv1.AlertTarget) config.AlertTarget {
	t := config.AlertTarget{Key: in.Key, Site: in.Site}
	switch k := in.Kind.(type) {
	case *adminv1.AlertTarget_Webhook:
		t.Type, t.URL, t.Method, t.Headers = "webhook", k.Webhook.GetUrl(), k.Webhook.GetMethod(), k.Webhook.GetHeaders()
	case *adminv1.AlertTarget_Slack:
		t.Type, t.URL = "slack", k.Slack.GetWebhookUrl()
	case *adminv1.AlertTarget_Discord:
		t.Type, t.URL = "discord", k.Discord.GetWebhookUrl()
	case *adminv1.AlertTarget_Email:
		t.Type, t.To = "email", k.Email.GetTo()
	}
	return t
}

func targetToProto(t config.AlertTarget) *adminv1.AlertTarget {
	out := &adminv1.AlertTarget{Key: t.Key, Site: t.Site}
	switch t.Type {
	case "webhook":
		out.Kind = &adminv1.AlertTarget_Webhook{Webhook: &adminv1.WebhookTarget{Url: t.URL, Method: t.Method, Headers: t.Headers}}
	case "slack":
		out.Kind = &adminv1.AlertTarget_Slack{Slack: &adminv1.ChatTarget{WebhookUrl: t.URL}}
	case "discord":
		out.Kind = &adminv1.AlertTarget_Discord{Discord: &adminv1.ChatTarget{WebhookUrl: t.URL}}
	case "email":
		out.Kind = &adminv1.AlertTarget_Email{Email: &adminv1.EmailTarget{To: t.To}}
	}
	return out
}
