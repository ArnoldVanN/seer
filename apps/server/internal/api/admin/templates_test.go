package admin_test

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/ArnoldVanN/argus/apps/server/internal/api/admin"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/testdb"
	adminv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1"
)

func TestCheckTemplates(t *testing.T) {
	ctx := context.Background()
	s := &admin.Service{DB: testdb.New(t)}

	// Every seeded template is valid, so saving it unchanged succeeds.
	list, err := s.ListCheckTemplates(ctx, connect.NewRequest(&adminv1.ListCheckTemplatesRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Msg.Templates) < 10 {
		t.Fatalf("seeded templates = %d, want at least 10", len(list.Msg.Templates))
	}
	for _, tpl := range list.Msg.Templates {
		if _, err := s.PutCheckTemplate(ctx, connect.NewRequest(&adminv1.PutCheckTemplateRequest{Template: tpl})); err != nil {
			t.Errorf("seeded %s: %v", tpl.Key, err)
		}
	}

	put := func(tpl *adminv1.CheckTemplate, createOnly bool) (*adminv1.CheckTemplate, error) {
		res, err := s.PutCheckTemplate(ctx, connect.NewRequest(&adminv1.PutCheckTemplateRequest{Template: tpl, CreateOnly: createOnly}))
		if err != nil {
			return nil, err
		}
		return res.Msg.Template, nil
	}

	got, err := put(&adminv1.CheckTemplate{
		Key:  "api",
		Name: "API",
		Endpoint: &adminv1.Endpoint{
			Key:        "ignored",
			Url:        "https://ignored.example.com",
			Site:       "ignored",
			Type:       "http",
			Interval:   durationpb.New(30e9),
			Conditions: []string{"[STATUS] == 200"},
		},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	e := got.Endpoint
	if e.Key != "" || e.Url != "" || e.Site != "" || e.Name != "" {
		t.Errorf("endpoint fields each endpoint sets were kept: %+v", e)
	}
	if e.Method != "GET" || e.Timeout.AsDuration().Seconds() != 10 {
		t.Errorf("defaults not applied: method %q, timeout %v", e.Method, e.Timeout.AsDuration())
	}

	if _, err := put(&adminv1.CheckTemplate{Key: "api", Endpoint: &adminv1.Endpoint{Type: "tcp", Conditions: []string{"[CONNECTED] == true"}}}, true); code(err) != connect.CodeAlreadyExists {
		t.Errorf("create-only on a taken key: %v, want ALREADY_EXISTS", err)
	}

	for name, ep := range map[string]*adminv1.Endpoint{
		"no type":             {Conditions: []string{"[STATUS] == 200"}},
		"no conditions":       {Type: "http"},
		"push with condition": {Type: "push", Conditions: []string{"[STATUS] == 200"}},
		"unknown target":      {Type: "http", Conditions: []string{"[STATUS] == 200"}, Alerts: []*adminv1.Alert{{Target: "nope"}}},
	} {
		if _, err := put(&adminv1.CheckTemplate{Key: "bad", Endpoint: ep}, false); code(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: %v, want INVALID_ARGUMENT", name, err)
		}
	}

	if _, err := put(&adminv1.CheckTemplate{Key: "nil-endpoint"}, false); code(err) != connect.CodeInvalidArgument {
		t.Errorf("no endpoint: %v, want INVALID_ARGUMENT", err)
	}

	push, err := put(&adminv1.CheckTemplate{Key: "push", Endpoint: &adminv1.Endpoint{Type: "push", Interval: durationpb.New(60e9)}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if push.Endpoint.Grace != nil {
		t.Errorf("unset grace stored as %v, want unset so each endpoint derives it from its interval", push.Endpoint.Grace.AsDuration())
	}

	if _, err := s.DeleteCheckTemplate(ctx, connect.NewRequest(&adminv1.DeleteCheckTemplateRequest{Key: "api"})); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetCheckTemplate(ctx, connect.NewRequest(&adminv1.GetCheckTemplateRequest{Key: "api"})); code(err) != connect.CodeNotFound {
		t.Errorf("get deleted: %v, want NOT_FOUND", err)
	}
}
