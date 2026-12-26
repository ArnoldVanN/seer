package checker

import (
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
)

// These tests run the checkers against real servers in containers. They
// need ARGUS_TEST_DOCKER=1 and the images already pulled, since they never
// pull:
//
//	docker pull axllent/mailpit:latest
//	docker pull ubuntu/squid:latest
//	docker pull jmalloc/echo-server:latest

func needDocker(t *testing.T) {
	t.Helper()
	if os.Getenv("ARGUS_TEST_DOCKER") != "1" {
		t.Skip("set ARGUS_TEST_DOCKER=1 to run against containers")
	}
}

// container runs image with args until the test ends and returns the
// loopback address its port is published on.
func container(t *testing.T, port string, args ...string) string {
	t.Helper()
	run := append([]string{"run", "-d", "--rm", "--pull=never", "-p", "127.0.0.1::" + port}, args...)
	out, err := exec.Command("docker", run...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker run: %v\n%s", err, out)
	}
	id := strings.TrimSpace(string(out))
	t.Cleanup(func() {
		if t.Failed() {
			logs, _ := exec.Command("docker", "logs", "--tail", "30", id).CombinedOutput()
			t.Logf("container logs:\n%s", logs)
		}
		exec.Command("docker", "rm", "-f", id).Run()
	})
	out, err = exec.Command("docker", "port", id, port).Output()
	if err != nil {
		t.Fatalf("docker port: %v", err)
	}
	return strings.TrimSpace(strings.Split(string(out), "\n")[0])
}

// eventually checks e until it passes, while the container starts up.
func eventually(t *testing.T, e config.Endpoint, conds ...string) Outcome {
	t.Helper()
	var o Outcome
	for range 60 {
		if o = run(e, conds...); o.Success {
			return o
		}
		time.Sleep(250 * time.Millisecond)
	}
	wantUp(t, o)
	return o
}

func TestDockerMailpitSTARTTLS(t *testing.T) {
	needDocker(t)
	addr := container(t, "1025", "-e", "MP_SMTP_TLS_CERT=sans:localhost", "-e", "MP_SMTP_TLS_KEY=sans:localhost",
		"axllent/mailpit:latest")
	url := "starttls://" + addr

	o := eventually(t, config.Endpoint{URL: url, Insecure: true}, "[CONNECTED] == true", "[CERTIFICATE_EXPIRATION] > 1d")
	t.Logf("mailpit: STARTTLS in %s", o.ResponseTime)
	// Its certificate is self-signed.
	wantDown(t, run(config.Endpoint{URL: url}, "[CONNECTED] == true"))
	// Mailpit doesn't speak TLS before STARTTLS.
	wantDown(t, run(config.Endpoint{URL: "tls://" + addr, Insecure: true}, "[CONNECTED] == true"))
}

func TestDockerSquidProxy(t *testing.T) {
	needDocker(t)
	dir := t.TempDir()
	conf := filepath.Join(dir, "squid.conf")
	if err := os.WriteFile(conf, []byte("http_port 3128\nhttp_access allow all\ncache deny all\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	addr := container(t, "3128", "--add-host=host.docker.internal:host-gateway",
		"-v", conf+":/etc/squid/squid.conf:ro", "ubuntu/squid:latest")
	via := &config.ClientOptions{Proxy: "http://" + addr}

	// Reachable from the container but not from here, so a pass shows the
	// request went through Squid.
	l, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("via " + r.Header.Get("Via")))
	})}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	_, port, _ := net.SplitHostPort(l.Addr().String())
	target := "http://host.docker.internal:" + port + "/"

	eventually(t, config.Endpoint{URL: target, Client: via}, "[STATUS] == 200", "[BODY] == pat(via *squid/*)")
	wantDown(t, run(config.Endpoint{URL: target, Timeout: config.Duration(2 * time.Second)}, "[STATUS] == 200"))
}

func TestDockerEchoWebSocket(t *testing.T) {
	needDocker(t)
	addr := container(t, "8080", "jmalloc/echo-server:latest")
	url := "ws://" + addr + "/"

	// The server greets each connection before echoing, so the first message
	// back is the greeting.
	eventually(t, config.Endpoint{URL: url, Body: "hello"}, "[STATUS] == 101", "[BODY] == pat(Request served by *)")
	wantUp(t, run(config.Endpoint{URL: url}, "[CONNECTED] == true"))
	wantDown(t, run(config.Endpoint{URL: "wss://" + addr + "/", Body: "hello"}, "[CONNECTED] == true"))
}
