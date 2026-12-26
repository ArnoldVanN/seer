package admin

import (
	"reflect"
	"testing"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
)

func TestEndpointClientOptionsRoundTrip(t *testing.T) {
	in := config.Endpoint{
		Key: "g", Type: "grpc", URL: "grpcs://api:443/my.Svc", Conditions: []string{"[BODY].status == SERVING"},
		Client: &config.ClientOptions{
			DNSResolver: "tcp://1.1.1.1:53",
			TLS:         &config.ClientTLS{CertFile: "/c.pem", KeyFile: "/k.pem", CAFile: "/ca.pem"},
		},
	}
	in.ApplyDefaults()
	out := endpointFromProto(endpointToProto(in))
	if !reflect.DeepEqual(out.Client, in.Client) {
		t.Errorf("client = %+v, want %+v", out.Client, in.Client)
	}
	if out.Client.TLS == nil || *out.Client.TLS != *in.Client.TLS {
		t.Errorf("tls = %+v", out.Client.TLS)
	}
}

func TestEndpointClientSSHRoundTrip(t *testing.T) {
	in := config.Endpoint{
		Key: "s", Type: "ssh", URL: "ssh://bastion", Conditions: []string{"[CONNECTED] == true"},
		Client: &config.ClientOptions{SSH: &config.ClientSSH{HostKeys: []string{"ssh-ed25519 AAAA", "ssh-rsa BBBB"}}},
	}
	in.ApplyDefaults()
	out := endpointFromProto(endpointToProto(in))
	if !reflect.DeepEqual(out.Client, in.Client) {
		t.Errorf("client = %+v, want %+v", out.Client, in.Client)
	}
}
