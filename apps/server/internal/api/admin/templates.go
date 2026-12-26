package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"entgo.io/ent/dialect/sql"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/checktemplate"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	adminv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1"
)

// URLs that pass each type's URL validation, standing in for the URL each
// endpoint sets when a template is validated.
var exampleURLs = map[string]string{
	"http":      "https://example.com",
	"tcp":       "tcp://example.com:443",
	"dns":       "dns://1.1.1.1",
	"icmp":      "icmp://example.com",
	"ssh":       "ssh://example.com",
	"tls":       "tls://example.com:443",
	"starttls":  "starttls://example.com:587",
	"websocket": "wss://example.com",
	"grpc":      "grpc://example.com:443",
}

func (s *Service) PutCheckTemplate(ctx context.Context, req *connect.Request[adminv1.PutCheckTemplateRequest]) (*connect.Response[adminv1.PutCheckTemplateResponse], error) {
	in := req.Msg.GetTemplate()
	if in == nil {
		return nil, invalid([]error{errors.New("template is required")})
	}
	var errs []error
	if !config.ValidKey(in.Key) {
		errs = append(errs, fmt.Errorf("template key %q must be lowercase letters, digits, - and _", in.Key))
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = in.Key
	}
	if in.GetEndpoint() == nil {
		return nil, invalid([]error{errors.New("template: endpoint with a type is required")})
	}
	e := templateSettings(endpointFromProto(in.GetEndpoint()))
	errs = append(errs, s.restrictedClient(e)...)
	if e.Type != "push" && exampleURLs[e.Type] == "" {
		errs = append(errs, fmt.Errorf("template: type must be one of push, %s", strings.Join(templateTypes, ", ")))
	} else {
		// An unset grace follows each endpoint's own interval, so the
		// default isn't stored.
		grace := e.Grace
		e.ApplyDefaults()
		e.Name, e.Grace = "", grace
		// Validated as an endpoint, with stand-ins for the fields each
		// endpoint sets.
		check := e
		check.Key, check.Name, check.URL = in.Key, name, exampleURLs[e.Type]
		if e.Type == "push" {
			check.Token = strings.Repeat("x", config.MinPushToken)
		}
		if e.Type == "dns" {
			q := config.DNSQuery{Name: "example.com"}
			if e.DNS != nil {
				q.Type = e.DNS.Type
			}
			check.DNS = &q
		}
		errs = append(errs, check.Validate("template")...)
		missing, err := s.checkTargets(ctx, &e)
		if err != nil {
			return nil, err
		}
		errs = append(errs, missing...)
	}
	if len(errs) > 0 {
		return nil, invalid(errs)
	}

	spec, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	create := s.DB.Ent.CheckTemplate.Create().
		SetKey(in.Key).
		SetName(name).
		SetDescription(strings.TrimSpace(in.Description)).
		SetSpec(spec)
	if req.Msg.CreateOnly {
		err = created(create.Exec(ctx), "a template", in.Key)
	} else {
		err = create.OnConflict(sql.ConflictColumns(checktemplate.FieldKey), sql.ResolveWithNewValues()).Exec(ctx)
	}
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.PutCheckTemplateResponse{Template: &adminv1.CheckTemplate{
		Key:         in.Key,
		Name:        name,
		Description: strings.TrimSpace(in.Description),
		Endpoint:    endpointToProto(e),
	}}), nil
}

// templateSettings clears the fields each endpoint sets itself.
func templateSettings(e config.Endpoint) config.Endpoint {
	e.Key, e.Name, e.Description, e.Links, e.Site, e.URL, e.Token = "", "", "", nil, "", "", ""
	e.Paused, e.Enabled = false, nil
	if e.DNS != nil {
		e.DNS.Name = ""
	}
	return e
}

var templateTypes = []string{"http", "tcp", "dns", "icmp", "ssh", "tls", "starttls", "websocket", "grpc"}

func (s *Service) DeleteCheckTemplate(ctx context.Context, req *connect.Request[adminv1.DeleteCheckTemplateRequest]) (*connect.Response[adminv1.DeleteCheckTemplateResponse], error) {
	if _, err := s.DB.Ent.CheckTemplate.Delete().Where(checktemplate.Key(req.Msg.Key)).Exec(ctx); err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.DeleteCheckTemplateResponse{}), nil
}

func (s *Service) ListCheckTemplates(ctx context.Context, _ *connect.Request[adminv1.ListCheckTemplatesRequest]) (*connect.Response[adminv1.ListCheckTemplatesResponse], error) {
	rows, err := s.DB.Ent.CheckTemplate.Query().Order(ent.Asc(checktemplate.FieldName), ent.Asc(checktemplate.FieldKey)).All(ctx)
	if err != nil {
		return nil, err
	}
	resp := &adminv1.ListCheckTemplatesResponse{}
	for _, r := range rows {
		t, err := templateToProto(r)
		if err != nil {
			return nil, err
		}
		resp.Templates = append(resp.Templates, t)
	}
	return connect.NewResponse(resp), nil
}

func (s *Service) GetCheckTemplate(ctx context.Context, req *connect.Request[adminv1.GetCheckTemplateRequest]) (*connect.Response[adminv1.GetCheckTemplateResponse], error) {
	row, err := s.DB.Ent.CheckTemplate.Query().Where(checktemplate.Key(req.Msg.Key)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no template %q", req.Msg.Key))
	}
	if err != nil {
		return nil, err
	}
	t, err := templateToProto(row)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.GetCheckTemplateResponse{Template: t}), nil
}

func templateToProto(r *ent.CheckTemplate) (*adminv1.CheckTemplate, error) {
	var e config.Endpoint
	if err := json.Unmarshal(r.Spec, &e); err != nil {
		return nil, fmt.Errorf("template %s: decode spec: %w", r.Key, err)
	}
	return &adminv1.CheckTemplate{Key: r.Key, Name: r.Name, Description: r.Description, Endpoint: endpointToProto(e)}, nil
}
