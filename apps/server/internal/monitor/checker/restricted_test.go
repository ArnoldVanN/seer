package checker

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/netguard"
)

func guarded(t *testing.T, e config.Endpoint, g *netguard.Guard, conds ...string) Outcome {
	t.Helper()
	e.Conditions = conds
	e.Timeout = config.Duration(3 * time.Second)
	e.ApplyDefaults()
	return Run(context.Background(), &e, g)
}

// Every probe type refuses loopback with the guard, and names no address.
func TestRestricted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")
	g, err := netguard.New(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []config.Endpoint{
		{URL: srv.URL},
		{URL: "ws://" + addr},
		{URL: "tcp://" + addr},
		{URL: "tls://" + addr},
		{URL: "starttls://" + addr},
		{URL: "ssh://" + addr},
		{URL: "grpc://" + addr},
		{URL: "dns://" + addr, DNS: &config.DNSQuery{Name: "example.com", Type: "A"}},
		{URL: "icmp://127.0.0.1"},
		{URL: "icmp://localhost"},
		{URL: "http://[::ffff:127.0.0.1]:" + addr[strings.LastIndex(addr, ":")+1:]},
	} {
		if out := guarded(t, e, g, "[CONNECTED] == true"); out.Error != errHostRefused.Error() {
			t.Errorf("%s: error %q", e.URL, out.Error)
		}
	}
	// Without the guard, as for the config files' endpoints.
	for _, url := range []string{srv.URL, "tcp://" + addr} {
		wantUp(t, guarded(t, config.Endpoint{URL: url}, nil, "[CONNECTED] == true"))
	}
}

// A redirect to a denied address is refused, though the first address is
// allowed.
func TestRestrictedRedirect(t *testing.T) {
	target := listen(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, port, _ := net.SplitHostPort(target.Addr().String())
		http.Redirect(w, r, "http://127.0.0.2:"+port+"/", http.StatusFound)
	}))
	defer srv.Close()
	g, _ := netguard.New([]string{"127.0.0.1/32"}, nil)
	if out := guarded(t, config.Endpoint{URL: srv.URL}, g, "[STATUS] == 200"); out.Error != errHostRefused.Error() {
		t.Errorf("redirect: error %q", out.Error)
	}
}

// A nameserver that answers with a denied address doesn't get the check
// there.
func TestRestrictedRebinding(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ns := &dns.Server{PacketConn: pc, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		if q := r.Question[0]; q.Qtype == dns.TypeA {
			rr, _ := dns.NewRR(q.Name + " 60 IN A 127.0.0.2")
			m.Answer = append(m.Answer, rr)
		}
		w.WriteMsg(m)
	})}
	go ns.ActivateAndServe()
	defer ns.Shutdown()
	g, _ := netguard.New([]string{"127.0.0.1/32"}, nil)
	e := config.Endpoint{URL: "http://public.example:8080", Client: &config.ClientOptions{DNSResolver: "udp://" + pc.LocalAddr().String()}}
	if out := guarded(t, e, g, "[STATUS] == 200"); out.Error != errHostRefused.Error() {
		t.Errorf("rebinding: error %q", out.Error)
	}
}

// A lookup error names neither the nameserver nor whether the name exists.
func TestRestrictedLookupError(t *testing.T) {
	g, _ := netguard.New(nil, nil)
	for _, url := range []string{"http://nope.invalid", "tcp://nope.invalid:80", "icmp://nope.invalid"} {
		if out := guarded(t, config.Endpoint{URL: url}, g, "[CONNECTED] == true"); out.Error != errHostRefused.Error() {
			t.Errorf("%s: error %q", url, out.Error)
		}
	}
}
