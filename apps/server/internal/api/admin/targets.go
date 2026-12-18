package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"

	"connectrpc.com/connect"
	"entgo.io/ent/dialect/sql"

	"github.com/ArnoldVanN/seer/apps/server/ent"
	"github.com/ArnoldVanN/seer/apps/server/ent/alerttarget"
	"github.com/ArnoldVanN/seer/apps/server/internal/config"
	adminv1 "github.com/ArnoldVanN/seer/packages/protos/gen/go/seer/admin/v1"
)

func (s *Service) PutAlertTarget(ctx context.Context, req *connect.Request[adminv1.PutAlertTargetRequest]) (*connect.Response[adminv1.PutAlertTargetResponse], error) {
	in := req.Msg.GetTarget()
	if in == nil {
		return nil, invalid([]error{errors.New("target is required")})
	}
	var errs []error
	if !config.ValidKey(in.Key) {
		errs = append(errs, fmt.Errorf("target key %q must be lowercase letters, digits, - and _", in.Key))
	}
	t := targetFromProto(in)
	if err := s.keepSecrets(ctx, in.Key, &t); err != nil {
		return nil, err
	}
	errs = append(errs, t.Validate(s.Alerting)...)
	if len(errs) > 0 {
		return nil, invalid(errs)
	}
	spec, err := json.Marshal(t)
	if err != nil {
		return nil, err
	}
	create := s.DB.Ent.AlertTarget.Create().
		SetKey(in.Key).
		SetSpec(spec)
	if req.Msg.CreateOnly {
		err = created(create.Exec(ctx), "an alert target", in.Key)
	} else {
		err = create.OnConflict(sql.ConflictColumns(alerttarget.FieldKey), sql.ResolveWithNewValues()).Exec(ctx)
	}
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.PutAlertTargetResponse{Target: targetToProto(in.Key, withoutSecrets(t))}), nil
}

func (s *Service) DeleteAlertTarget(ctx context.Context, req *connect.Request[adminv1.DeleteAlertTargetRequest]) (*connect.Response[adminv1.DeleteAlertTargetResponse], error) {
	if _, err := s.DB.Ent.AlertTarget.Delete().Where(alerttarget.Key(req.Msg.Key)).Exec(ctx); err != nil {
		return nil, err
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
		var t config.AlertTarget
		if err := json.Unmarshal(r.Spec, &t); err != nil {
			return nil, fmt.Errorf("alert target %s: decode spec: %w", r.Key, err)
		}
		resp.Targets = append(resp.Targets, &adminv1.Item{Key: r.Key, Source: adminv1.Source_SOURCE_API, Type: t.Type})
	}
	return connect.NewResponse(resp), nil
}

func (s *Service) GetAlertTarget(ctx context.Context, req *connect.Request[adminv1.GetAlertTargetRequest]) (*connect.Response[adminv1.GetAlertTargetResponse], error) {
	r, err := s.DB.Ent.AlertTarget.Query().Where(alerttarget.Key(req.Msg.Key)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no alert target %q", req.Msg.Key))
	}
	if err != nil {
		return nil, err
	}
	var t config.AlertTarget
	if err := json.Unmarshal(r.Spec, &t); err != nil {
		return nil, fmt.Errorf("alert target %s: decode spec: %w", r.Key, err)
	}
	resp := &adminv1.GetAlertTargetResponse{Target: targetToProto(r.Key, withoutSecrets(t))}
	if u, err := url.Parse(t.URL); err == nil {
		resp.UrlHost = u.Host
	}
	return connect.NewResponse(resp), nil
}

// withoutSecrets empties the URL and header values. Editors may change a
// target but not read back credentials that an admin or a service set.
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
func (s *Service) keepSecrets(ctx context.Context, key string, t *config.AlertTarget) error {
	blankHeader := false
	for _, v := range t.Headers {
		blankHeader = blankHeader || v == ""
	}
	if t.Type == "email" || (t.URL != "" && !blankHeader) {
		return nil
	}
	r, err := s.DB.Ent.AlertTarget.Query().Where(alerttarget.Key(key)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var stored config.AlertTarget
	if err := json.Unmarshal(r.Spec, &stored); err != nil {
		return fmt.Errorf("alert target %s: decode spec: %w", key, err)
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

// missingTargets returns the alert targets e names that don't exist.
func (s *Service) missingTargets(ctx context.Context, e config.Endpoint) ([]error, error) {
	var want []string
	for _, a := range e.Alerts {
		if a.Target != "" && !slices.Contains(want, a.Target) {
			want = append(want, a.Target)
		}
	}
	if len(want) == 0 {
		return nil, nil
	}
	have, err := s.DB.Ent.AlertTarget.Query().Where(alerttarget.KeyIn(want...)).Select(alerttarget.FieldKey).Strings(ctx)
	if err != nil {
		return nil, err
	}
	var errs []error
	for _, k := range want {
		if !slices.Contains(have, k) {
			errs = append(errs, fmt.Errorf("endpoint: unknown alert target %q", k))
		}
	}
	return errs, nil
}

func targetFromProto(in *adminv1.AlertTarget) config.AlertTarget {
	switch k := in.Kind.(type) {
	case *adminv1.AlertTarget_Webhook:
		return config.AlertTarget{Type: "webhook", URL: k.Webhook.GetUrl(), Method: k.Webhook.GetMethod(), Headers: k.Webhook.GetHeaders()}
	case *adminv1.AlertTarget_Slack:
		return config.AlertTarget{Type: "slack", URL: k.Slack.GetWebhookUrl()}
	case *adminv1.AlertTarget_Discord:
		return config.AlertTarget{Type: "discord", URL: k.Discord.GetWebhookUrl()}
	case *adminv1.AlertTarget_Email:
		return config.AlertTarget{Type: "email", To: k.Email.GetTo()}
	}
	return config.AlertTarget{}
}

func targetToProto(key string, t config.AlertTarget) *adminv1.AlertTarget {
	out := &adminv1.AlertTarget{Key: key}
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
