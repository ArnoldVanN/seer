package admin_test

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/ArnoldVanN/argus/apps/server/internal/api/admin"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/testdb"
	adminv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1"
)

// In restricted network mode, endpoints and templates can't set the client
// options that reach past the guard.
func TestRestrictedClient(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	for _, c := range []*adminv1.ClientOptions{
		{Proxy: "http://proxy.internal:3128"},
		{DnsResolver: "10.0.0.10"},
		{Tls: &adminv1.ClientTLS{CaFile: "/etc/ssl/private/ca.pem"}},
	} {
		ep := &adminv1.Endpoint{Key: "api", Url: "https://api.test", Conditions: []string{"[STATUS] == 200"}, Client: c}
		restricted := &admin.Service{DB: d, Restricted: true}
		for _, propose := range []bool{false, true} {
			_, err := restricted.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Endpoint: ep, Propose: propose}))
			if connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "restricted network mode") {
				t.Errorf("%v, propose %v: %v", c, propose, err)
			}
		}
		tmpl := &adminv1.CheckTemplate{Key: "tmpl", Endpoint: &adminv1.Endpoint{Type: "http", Client: c}}
		if _, err := restricted.PutCheckTemplate(ctx, connect.NewRequest(&adminv1.PutCheckTemplateRequest{Template: tmpl})); !strings.Contains(err.Error(), "restricted network mode") {
			t.Errorf("%v template: %v", c, err)
		}
		open := &admin.Service{DB: d}
		if _, err := open.PutEndpoint(ctx, connect.NewRequest(&adminv1.PutEndpointRequest{Endpoint: ep})); err != nil && strings.Contains(err.Error(), "restricted") {
			t.Errorf("%v without restricted mode: %v", c, err)
		}
	}
}
