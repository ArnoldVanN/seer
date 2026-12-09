package config

import (
	"strings"
	"testing"
)

func TestCheckTypesFromURL(t *testing.T) {
	c, err := Parse([]byte(`
endpoints:
  - { key: s, url: "ssh://h", conditions: ["[CONNECTED] == true"] }
  - { key: t, url: "tls://h:465", conditions: ["[CONNECTED] == true"] }
  - { key: st, url: "starttls://h:587", conditions: ["[CONNECTED] == true"] }
  - { key: w, url: "wss://h/ws", conditions: ["[CONNECTED] == true"] }
  - { key: g, url: "grpcs://h:443/my.Svc", conditions: ["[BODY].status == SERVING"] }
`))
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"ssh", "tls", "starttls", "websocket", "grpc"} {
		if got := c.Endpoints[i].Type; got != want {
			t.Errorf("%s: type %q, want %q", c.Endpoints[i].Key, got, want)
		}
	}
}

func TestClientOptions(t *testing.T) {
	_, err := Parse([]byte(`
endpoints:
  - key: a
    url: https://a
    conditions: ["[STATUS] == 200"]
    client:
      proxy: socks5://proxy:1080
      dnsResolver: tcp://[2606:4700::1111]:53
      tls: { certFile: /c.pem, keyFile: /k.pem, caFile: /ca.pem }
  - key: b
    url: grpc://b:50051
    conditions: ["[CONNECTED] == true"]
    client: { dnsResolver: 1.1.1.1, tls: { caFile: /ca.pem } }
  - key: c
    url: ssh://c
    conditions: ["[CONNECTED] == true"]
    client:
      ssh:
        hostKeys:
          - ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl
          - ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl root@host
`))
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct{ yaml, want string }{
		{`{ key: a, url: "grpc://a:1", conditions: ["[CONNECTED] == true"], client: { proxy: "http://p:3128" } }`, "client.proxy is for http, websocket"},
		{`{ key: a, url: "tcp://a:1", conditions: ["[CONNECTED] == true"], client: { tls: { caFile: /x } } }`, "client.tls is for"},
		{`{ key: a, url: "icmp://a", conditions: ["[CONNECTED] == true"], client: { dnsResolver: 1.1.1.1 } }`, "client.dnsResolver is for"},
		{`{ key: a, url: "https://a", conditions: ["[STATUS] == 200"], client: { proxy: "ftp://p" } }`, "must be an http, https or socks5 URL"},
		{`{ key: a, url: "https://a", conditions: ["[STATUS] == 200"], client: { dnsResolver: "dns.google" } }`, "must be an IP address"},
		{`{ key: a, url: "https://a", conditions: ["[STATUS] == 200"], client: { dnsResolver: "quic://1.1.1.1" } }`, "scheme must be udp or tcp"},
		{`{ key: a, url: "https://a", conditions: ["[STATUS] == 200"], client: { tls: { certFile: /c } } }`, "both certFile and keyFile"},
		{`{ key: a, url: "tls://a:1", conditions: ["[CONNECTED] == true"], client: { ssh: { hostKeys: ["ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"] } } }`, "client.ssh is for ssh"},
		{`{ key: a, url: "ssh://a", conditions: ["[CONNECTED] == true"], client: { ssh: { hostKeys: [] } } }`, "at least one hostKeys entry"},
		{`{ key: a, url: "ssh://a", conditions: ["[CONNECTED] == true"], client: { ssh: { hostKeys: ["SHA256:abc"] } } }`, "not a public key in authorized_keys format"},
		{`{ key: a, url: "tls://a", conditions: ["[CONNECTED] == true"] }`, "need a url with a port"},
		{`{ key: a, url: "grpc://a", conditions: ["[CONNECTED] == true"] }`, "grpc:// or grpcs:// url with a port"},
		{`{ key: a, type: websocket, url: "https://a", conditions: ["[CONNECTED] == true"] }`, "need a ws:// or wss:// url"},
	} {
		_, err := Parse([]byte("endpoints:\n  - " + tc.yaml))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want error containing %q", tc.yaml, err, tc.want)
		}
	}
}

func TestResolver(t *testing.T) {
	for in, want := range map[string][2]string{
		"1.1.1.1":                 {"udp", "1.1.1.1:53"},
		"udp://8.8.8.8:5353":      {"udp", "8.8.8.8:5353"},
		"tcp://[2606:4700::1111]": {"tcp", "[2606:4700::1111]:53"},
		"::1":                     {"udp", "[::1]:53"},
	} {
		n, a, err := (&ClientOptions{DNSResolver: in}).Resolver()
		if err != nil || n != want[0] || a != want[1] {
			t.Errorf("Resolver(%q) = %q, %q, %v; want %v", in, n, a, err, want)
		}
	}
}
