package checker

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/grpchealth"
	"github.com/coder/websocket"
	"github.com/miekg/dns"
	"golang.org/x/crypto/ssh"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
)

func TestSSH(t *testing.T) {
	signer, err := ssh.NewSignerFromKey(genKey(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{
		ServerVersion: "SSH-2.0-ArgusTest_1.0",
		PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
			return nil, fmt.Errorf("no")
		},
	}
	cfg.AddHostKey(signer)
	l := listen(t)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _, _, _ = ssh.NewServerConn(c, cfg)
			}()
		}
	}()

	o := run(config.Endpoint{URL: "ssh://" + l.Addr().String()},
		"[CONNECTED] == true", "[BODY] == pat(SSH-2.0-ArgusTest*)")
	wantUp(t, o)

	// Something that accepts connections but doesn't speak SSH.
	notSSH := listen(t)
	go func() {
		for {
			c, err := notSSH.Accept()
			if err != nil {
				return
			}
			c.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
			c.Close()
		}
	}()
	wantDown(t, run(config.Endpoint{URL: "ssh://" + notSSH.Addr().String()}, "[CONNECTED] == true"))
}

func TestTLS(t *testing.T) {
	p := newPKI(t)
	l := tls.NewListener(listen(t), &tls.Config{Certificates: []tls.Certificate{p.server}})
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				c.(*tls.Conn).Handshake()
				c.Close()
			}()
		}
	}()
	url := "tls://" + l.Addr().String()

	// Not trusted by the system roots.
	wantDown(t, run(config.Endpoint{URL: url}, "[CONNECTED] == true"))
	wantUp(t, run(config.Endpoint{URL: url, Insecure: true}, "[CONNECTED] == true"))
	o := run(config.Endpoint{URL: url, Client: &config.ClientOptions{TLS: &config.ClientTLS{CAFile: p.caFile}}},
		"[CONNECTED] == true", "[CERTIFICATE_EXPIRATION] > 89d", "[CERTIFICATE_EXPIRATION] < 91d")
	wantUp(t, o)
}

// fakeSMTP answers EHLO, STARTTLS and QUIT, enough for net/smtp. offer
// controls whether STARTTLS is advertised.
func fakeSMTP(t *testing.T, cfg *tls.Config, offer bool) string {
	l := listen(t)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				tp := textproto.NewConn(c)
				tp.PrintfLine("220 fake ESMTP")
				for {
					line, err := tp.ReadLine()
					if err != nil {
						return
					}
					switch cmd, _, _ := strings.Cut(strings.ToUpper(line), " "); cmd {
					case "EHLO":
						if offer {
							tp.PrintfLine("250-fake\r\n250 STARTTLS")
						} else {
							tp.PrintfLine("250 fake")
						}
					case "STARTTLS":
						tp.PrintfLine("220 go ahead")
						tc := tls.Server(c, cfg)
						if tc.Handshake() != nil {
							return
						}
						tp = textproto.NewConn(tc)
					case "QUIT":
						tp.PrintfLine("221 bye")
						return
					default:
						tp.PrintfLine("502 no")
					}
				}
			}(c)
		}
	}()
	return l.Addr().String()
}

func TestSTARTTLS(t *testing.T) {
	p := newPKI(t)
	cfg := &tls.Config{Certificates: []tls.Certificate{p.server}}
	trust := &config.ClientOptions{TLS: &config.ClientTLS{CAFile: p.caFile}}

	o := run(config.Endpoint{URL: "starttls://" + fakeSMTP(t, cfg, true), Client: trust},
		"[CONNECTED] == true", "[CERTIFICATE_EXPIRATION] > 89d")
	wantUp(t, o)

	o = run(config.Endpoint{URL: "starttls://" + fakeSMTP(t, cfg, false), Client: trust}, "[CONNECTED] == true")
	wantDown(t, o)
	if !strings.Contains(o.Error, "doesn't offer STARTTLS") {
		t.Errorf("error %q", o.Error)
	}
}

func TestWebSocket(t *testing.T) {
	p := newPKI(t)
	echo := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/plain" {
			w.Write([]byte("not a websocket"))
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		_, msg, err := c.Read(r.Context())
		if err != nil {
			return
		}
		c.Write(r.Context(), websocket.MessageText, []byte(r.Header.Get("X-Prefix")+string(msg)))
		c.Close(websocket.StatusNormalClosure, "")
	})
	srv := httptest.NewServer(echo)
	defer srv.Close()
	ws := "ws" + strings.TrimPrefix(srv.URL, "http")

	o := run(config.Endpoint{URL: ws + "/echo", Body: `{"ping":1}`, Headers: map[string]string{"X-Prefix": "echo:"}},
		"[CONNECTED] == true", "[STATUS] == 101", `[BODY] == echo:{"ping":1}`)
	wantUp(t, o)
	wantUp(t, run(config.Endpoint{URL: ws + "/echo"}, "[CONNECTED] == true"))
	wantDown(t, run(config.Endpoint{URL: ws + "/plain"}, "[STATUS] == 101"))

	tlsSrv := httptest.NewUnstartedServer(echo)
	tlsSrv.TLS = &tls.Config{Certificates: []tls.Certificate{p.server}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: p.pool}
	tlsSrv.StartTLS()
	defer tlsSrv.Close()
	wss := "wss" + strings.TrimPrefix(tlsSrv.URL, "https") + "/echo"
	wantUp(t, run(config.Endpoint{URL: wss, Body: "hi", Client: p.clientTLS()}, "[BODY] == hi"))
	wantDown(t, run(config.Endpoint{URL: wss, Body: "hi"}, "[CONNECTED] == true"))
}

func TestGRPC(t *testing.T) {
	hs := health.NewServer()
	hs.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	hs.SetServingStatus("my.Svc", healthpb.HealthCheckResponse_NOT_SERVING)
	var gotAuth atomic.Value
	intercept := grpc.UnaryInterceptor(func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		md, _ := metadata.FromIncomingContext(ctx)
		gotAuth.Store(strings.Join(md.Get("authorization"), ","))
		return h(ctx, req)
	})
	serve := func(opts ...grpc.ServerOption) string {
		s := grpc.NewServer(opts...)
		healthpb.RegisterHealthServer(s, hs)
		l := listen(t)
		go s.Serve(l)
		t.Cleanup(s.Stop)
		return l.Addr().String()
	}

	addr := serve(intercept)
	o := run(config.Endpoint{URL: "grpc://" + addr, Headers: map[string]string{"Authorization": "Bearer x"}},
		"[CONNECTED] == true", "[BODY].status == SERVING")
	wantUp(t, o)
	if gotAuth.Load() != "Bearer x" {
		t.Errorf("authorization metadata = %v", gotAuth.Load())
	}
	wantDown(t, run(config.Endpoint{URL: "grpc://" + addr + "/my.Svc"}, "[BODY].status == SERVING"))
	o = run(config.Endpoint{URL: "grpc://" + addr + "/nope"}, "[CONNECTED] == true")
	if !o.Success || !strings.Contains(o.Error, "NotFound") {
		t.Errorf("unknown service: want connected with a NotFound error, got %+v", o)
	}

	p := newPKI(t)
	creds := credentials.NewTLS(&tls.Config{Certificates: []tls.Certificate{p.server}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: p.pool})
	secure := serve(grpc.Creds(creds))
	wantUp(t, run(config.Endpoint{URL: "grpcs://" + secure, Client: p.clientTLS()}, "[BODY].status == SERVING"))
	wantDown(t, run(config.Endpoint{URL: "grpc://" + secure}, "[CONNECTED] == true"))

	l := listen(t)
	l.Close()
	wantDown(t, run(config.Endpoint{URL: "grpc://" + l.Addr().String(), Timeout: config.Duration(time.Second)}, "[CONNECTED] == true"))
}

// TestGRPCConnect checks against connect-go's gRPC health handler, a second
// server implementation, over plaintext HTTP/2.
func TestGRPCConnect(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle(grpchealth.NewHandler(grpchealth.NewStaticChecker("my.Svc")))
	srv := httptest.NewUnstartedServer(mux)
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")

	wantUp(t, run(config.Endpoint{URL: "grpc://" + addr}, "[BODY].status == SERVING"))
	wantUp(t, run(config.Endpoint{URL: "grpc://" + addr + "/my.Svc"}, "[BODY].status == SERVING"))
}

func TestHTTPMutualTLS(t *testing.T) {
	p := newPKI(t)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, r.TLS.PeerCertificates[0].Subject.CommonName)
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{p.server}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: p.pool}
	srv.StartTLS()
	defer srv.Close()

	trustOnly := &config.ClientOptions{TLS: &config.ClientTLS{CAFile: p.caFile}}
	wantDown(t, run(config.Endpoint{URL: srv.URL}, "[STATUS] == 200"))
	wantDown(t, run(config.Endpoint{URL: srv.URL, Client: trustOnly}, "[STATUS] == 200"))
	wantUp(t, run(config.Endpoint{URL: srv.URL, Client: p.clientTLS()}, "[STATUS] == 200", "[BODY] == client"))

	bad := &config.ClientOptions{TLS: &config.ClientTLS{CAFile: p.clientKey}}
	o := run(config.Endpoint{URL: srv.URL, Client: bad}, "[STATUS] == 200")
	if !strings.Contains(o.Error, "no PEM certificates") {
		t.Errorf("error %q", o.Error)
	}
}

// forwardProxy handles plain requests in absolute form and CONNECT tunnels.
func forwardProxy(t *testing.T, hits *atomic.Int32) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method == http.MethodConnect {
			dst, err := net.Dial("tcp", r.Host)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			c, _, _ := w.(http.Hijacker).Hijack()
			c.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))
			go func() { io.Copy(dst, c); dst.Close() }()
			io.Copy(c, dst)
			c.Close()
			return
		}
		r.RequestURI = ""
		resp, err := http.DefaultTransport.RoundTrip(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, resp.Body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestHTTPProxy(t *testing.T) {
	var hits atomic.Int32
	proxy := forwardProxy(t, &hits)
	via := &config.ClientOptions{Proxy: proxy.URL}

	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	defer plain.Close()
	wantUp(t, run(config.Endpoint{URL: plain.URL, Client: via}, "[STATUS] == 200", "[BODY] == ok"))
	if hits.Load() != 1 {
		t.Fatalf("proxy hits = %d, want 1", hits.Load())
	}

	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	defer tlsSrv.Close()
	wantUp(t, run(config.Endpoint{URL: tlsSrv.URL, Insecure: true, Client: via}, "[STATUS] == 200"))
	if hits.Load() != 2 {
		t.Fatalf("proxy hits = %d, want 2 (CONNECT)", hits.Load())
	}

	// WebSocket through the proxy.
	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err == nil {
			c.Close(websocket.StatusNormalClosure, "")
		}
	}))
	defer wsSrv.Close()
	wantUp(t, run(config.Endpoint{URL: "ws" + strings.TrimPrefix(wsSrv.URL, "http"), Client: via}, "[STATUS] == 101"))
	if hits.Load() != 3 {
		t.Fatalf("proxy hits = %d, want 3", hits.Load())
	}

	dead := listen(t)
	dead.Close()
	wantDown(t, run(config.Endpoint{URL: plain.URL, Client: &config.ClientOptions{Proxy: "http://" + dead.Addr().String()}}, "[STATUS] == 200"))
}

func TestDNSResolver(t *testing.T) {
	var queries atomic.Int32
	handler := dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		queries.Add(1)
		m := new(dns.Msg)
		m.SetReply(r)
		if q := r.Question[0]; q.Qtype == dns.TypeA && q.Name == "argus-test.example." {
			rr, _ := dns.NewRR("argus-test.example. 60 IN A 127.0.0.1")
			m.Answer = append(m.Answer, rr)
		}
		w.WriteMsg(m)
	})
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	udp := &dns.Server{PacketConn: pc, Handler: handler}
	go udp.ActivateAndServe()
	defer udp.Shutdown()
	tl := listen(t)
	tcp := &dns.Server{Listener: tl, Handler: handler}
	go tcp.ActivateAndServe()
	defer tcp.Shutdown()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(r.Host)) }))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	url := "http://argus-test.example:" + port

	viaUDP := &config.ClientOptions{DNSResolver: "udp://" + pc.LocalAddr().String()}
	wantUp(t, run(config.Endpoint{URL: url, Client: viaUDP}, "[STATUS] == 200", "[IP] == 127.0.0.1"))
	viaTCP := &config.ClientOptions{DNSResolver: "tcp://" + tl.Addr().String()}
	wantUp(t, run(config.Endpoint{URL: "tcp://argus-test.example:" + port, Client: viaTCP}, "[CONNECTED] == true"))
	if queries.Load() == 0 {
		t.Fatal("resolver never queried")
	}
	wantDown(t, run(config.Endpoint{URL: url, Timeout: config.Duration(2 * time.Second)}, "[STATUS] == 200"))
}

func TestWithPort(t *testing.T) {
	for in, want := range map[string]string{
		"host":          "host:22",
		"host:2222":     "host:2222",
		"10.0.0.1":      "10.0.0.1:22",
		"[2001:db8::1]": "[2001:db8::1]:22",
		"2001:db8::1":   "[2001:db8::1]:22",
		"[::1]:2222":    "[::1]:2222",
	} {
		if got := withPort(in, "22"); got != want {
			t.Errorf("withPort(%q) = %q, want %q", in, got, want)
		}
	}
	if got := withPort(hostPort("ssh://[2001:db8::1]"), "22"); got != "[2001:db8::1]:22" {
		t.Errorf("ssh://[2001:db8::1] dials %q", got)
	}
}

// prefixConn writes extra lines before the first thing the server sends.
type prefixConn struct {
	net.Conn
	prefix []byte
}

func (c *prefixConn) Write(p []byte) (int, error) {
	if c.prefix != nil {
		if _, err := c.Conn.Write(c.prefix); err != nil {
			return 0, err
		}
		c.prefix = nil
	}
	return c.Conn.Write(p)
}

func TestSSHLinesBeforeVersion(t *testing.T) {
	signer, err := ssh.NewSignerFromKey(genKey(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{
		ServerVersion: "SSH-2.0-ArgusTest_1.0",
		PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
			return nil, errors.New("no")
		},
	}
	cfg.AddHostKey(signer)
	l := listen(t)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _, _, _ = ssh.NewServerConn(&prefixConn{Conn: c, prefix: []byte("Authorized use only\r\nReally\r\n")}, cfg)
			}()
		}
	}()
	wantUp(t, run(config.Endpoint{URL: "ssh://" + l.Addr().String()},
		"[CONNECTED] == true", "[BODY] == SSH-2.0-ArgusTest_1.0"))
}

func TestWebSocketLargeReplyAndNoCloseAnswer(t *testing.T) {
	p := newPKI(t)
	big := strings.Repeat("x", 100<<10)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		if _, _, err := c.Read(r.Context()); err != nil {
			return
		}
		c.Write(r.Context(), websocket.MessageText, []byte(big))
		// Never answer the close frame.
		<-r.Context().Done()
	}))
	srv.TLS = p.serverTLS(false)
	srv.StartTLS()
	defer srv.Close()

	start := time.Now()
	o := run(config.Endpoint{
		URL: "wss" + strings.TrimPrefix(srv.URL, "https"), Body: "go", Timeout: config.Duration(2 * time.Second),
		Client: &config.ClientOptions{TLS: &config.ClientTLS{CAFile: p.caFile}},
	}, "len([BODY]) == "+strconv.Itoa(len(big)), "[CERTIFICATE_EXPIRATION] > 89d")
	wantUp(t, o)
	if took := time.Since(start); took > time.Second {
		t.Errorf("check took %s, want well under its 2s timeout", took)
	}
}

func TestGRPCCertificateExpiration(t *testing.T) {
	p := newPKI(t)
	s := grpc.NewServer(grpc.Creds(credentials.NewTLS(p.serverTLS(true))))
	healthpb.RegisterHealthServer(s, healthFunc{check: func() (*healthpb.HealthCheckResponse, error) {
		return &healthpb.HealthCheckResponse{Status: healthpb.HealthCheckResponse_SERVING}, nil
	}})
	l := listen(t)
	go s.Serve(l)
	defer s.Stop()
	wantUp(t, run(config.Endpoint{URL: "grpcs://" + l.Addr().String(), Client: p.clientTLS()},
		"[BODY].status == SERVING", "[CERTIFICATE_EXPIRATION] > 89d"))
}

func TestGRPCUnknownIsConnected(t *testing.T) {
	s := grpc.NewServer()
	healthpb.RegisterHealthServer(s, healthFunc{check: func() (*healthpb.HealthCheckResponse, error) {
		return nil, errors.New("database is down")
	}})
	l := listen(t)
	go s.Serve(l)
	defer s.Stop()
	o := run(config.Endpoint{URL: "grpc://" + l.Addr().String()}, "[CONNECTED] == true")
	if !o.Success || !strings.Contains(o.Error, "database is down") {
		t.Fatalf("want connected with the handler's error, got %+v", o)
	}
}

// TestDNSResolverTruncated makes the udp answer truncated, so Go must retry
// the same nameserver over tcp.
func TestDNSResolverTruncated(t *testing.T) {
	var pc net.PacketConn
	var tl net.Listener
	for range 20 {
		var err error
		if pc, err = net.ListenPacket("udp", "127.0.0.1:0"); err != nil {
			t.Fatal(err)
		}
		if tl, err = net.Listen("tcp", pc.LocalAddr().String()); err == nil {
			break
		}
		pc.Close()
		pc = nil
	}
	if pc == nil {
		t.Fatal("no port free for both udp and tcp")
	}
	answer := func(truncate bool) dns.HandlerFunc {
		return func(w dns.ResponseWriter, r *dns.Msg) {
			m := new(dns.Msg)
			m.SetReply(r)
			if truncate {
				m.Truncated = true
			} else if q := r.Question[0]; q.Qtype == dns.TypeA {
				rr, _ := dns.NewRR(q.Name + " 60 IN A 127.0.0.1")
				m.Answer = append(m.Answer, rr)
			}
			w.WriteMsg(m)
		}
	}
	udp := &dns.Server{PacketConn: pc, Handler: answer(true)}
	tcp := &dns.Server{Listener: tl, Handler: answer(false)}
	go udp.ActivateAndServe()
	go tcp.ActivateAndServe()
	defer udp.Shutdown()
	defer tcp.Shutdown()

	target := listen(t)
	go func() {
		for {
			c, err := target.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	_, port, _ := net.SplitHostPort(target.Addr().String())
	wantUp(t, run(config.Endpoint{
		URL:    "tcp://big.example:" + port,
		Client: &config.ClientOptions{DNSResolver: pc.LocalAddr().String()},
	}, "[CONNECTED] == true"))
}

// healthFunc is a health service whose Check returns what check does.
type healthFunc struct {
	healthpb.UnimplementedHealthServer
	check func() (*healthpb.HealthCheckResponse, error)
}

func (f healthFunc) Check(context.Context, *healthpb.HealthCheckRequest) (*healthpb.HealthCheckResponse, error) {
	return f.check()
}

// sshServer serves SSH with the given host keys. auth counts the
// authentication attempts it sees.
func sshServer(t *testing.T, auth *atomic.Int32, keys ...ssh.Signer) string {
	cfg := &ssh.ServerConfig{
		ServerVersion: "SSH-2.0-ArgusTest_1.0",
		PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
			return nil, errors.New("no")
		},
		AuthLogCallback: func(ssh.ConnMetadata, string, error) { auth.Add(1) },
	}
	for _, k := range keys {
		cfg.AddHostKey(k)
	}
	l := listen(t)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _, _, _ = ssh.NewServerConn(c, cfg)
			}()
		}
	}()
	return "ssh://" + l.Addr().String()
}

func authorizedKey(k ssh.PublicKey) string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
}

func TestSSHHostKeys(t *testing.T) {
	ecdsaKey, err := ssh.NewSignerFromKey(genKey(t))
	if err != nil {
		t.Fatal(err)
	}
	_, edPriv, _ := ed25519.GenerateKey(rand.Reader)
	edKey, err := ssh.NewSignerFromKey(edPriv)
	if err != nil {
		t.Fatal(err)
	}
	other, err := ssh.NewSignerFromKey(genKey(t))
	if err != nil {
		t.Fatal(err)
	}
	var auth atomic.Int32
	url := sshServer(t, &auth, ecdsaKey, edKey)
	pin := func(keys ...ssh.Signer) *config.ClientOptions {
		c := &config.ClientOptions{SSH: &config.ClientSSH{}}
		for _, k := range keys {
			c.SSH.HostKeys = append(c.SSH.HostKeys, authorizedKey(k.PublicKey()))
		}
		return c
	}

	wantUp(t, run(config.Endpoint{URL: url}, "[CONNECTED] == true"))
	// The server has both keys: either pin works, whichever it prefers.
	wantUp(t, run(config.Endpoint{URL: url, Client: pin(edKey)}, "[CONNECTED] == true"))
	wantUp(t, run(config.Endpoint{URL: url, Client: pin(ecdsaKey)}, "[CONNECTED] == true"))
	wantUp(t, run(config.Endpoint{URL: url, Client: pin(edKey, ecdsaKey)}, "[CONNECTED] == true"))

	o := run(config.Endpoint{URL: url, Client: pin(other)}, "[CONNECTED] == true")
	wantDown(t, o)
	if !strings.Contains(o.Error, "is not one of client.ssh.hostKeys") {
		t.Errorf("error = %q", o.Error)
	}

	if n := auth.Load(); n != 0 {
		t.Errorf("server saw %d authentication attempts, want none", n)
	}
}
