package checker

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
)

// These tests run the checkers against real server binaries when they're
// installed, and skip otherwise.

func need(t *testing.T, bin string) string {
	t.Helper()
	path, err := exec.LookPath(bin)
	if err != nil {
		t.Skipf("%s not installed", bin)
	}
	return path
}

func freePort(t *testing.T) int {
	l := listen(t)
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return port
}

// start runs a server until the test ends and waits for it to listen.
func start(t *testing.T, port int, name string, args ...string) {
	t.Helper()
	var logs bytes.Buffer
	cmd := exec.Command(name, args...)
	cmd.Stdout, cmd.Stderr = &logs, &logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
		if t.Failed() {
			t.Logf("%s output:\n%s", filepath.Base(name), logs.String())
		}
	})
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	for range 100 {
		if c, err := net.DialTimeout("tcp", addr, 100*time.Millisecond); err == nil {
			c.Close()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s never listened on %s:\n%s", name, addr, logs.String())
}

func TestRealSSHD(t *testing.T) {
	sshd := need(t, "sshd")
	keygen := need(t, "ssh-keygen")
	dir := t.TempDir()
	key := filepath.Join(dir, "host_ed25519")
	if out, err := exec.Command(keygen, "-q", "-t", "ed25519", "-N", "", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	port := freePort(t)
	cfg := filepath.Join(dir, "sshd_config")
	if err := os.WriteFile(cfg, fmt.Appendf(nil, "Port %d\nListenAddress 127.0.0.1\nHostKey %s\nPidFile %s/sshd.pid\nStrictModes no\n",
		port, key, dir), 0o600); err != nil {
		t.Fatal(err)
	}
	start(t, port, sshd, "-D", "-e", "-f", cfg)

	o := run(config.Endpoint{URL: fmt.Sprintf("ssh://127.0.0.1:%d", port)},
		"[CONNECTED] == true", "[BODY] == pat(SSH-2.0-OpenSSH*)")
	wantUp(t, o)
	t.Logf("sshd answered in %s", o.ResponseTime)
}

func TestRealOpenSSL(t *testing.T) {
	openssl := need(t, "openssl")
	p := newPKI(t)
	trust := &config.ClientOptions{TLS: &config.ClientTLS{CAFile: p.caFile}}

	t.Run("tls", func(t *testing.T) {
		port := freePort(t)
		start(t, port, openssl, "s_server", "-quiet", "-accept", "127.0.0.1:"+strconv.Itoa(port),
			"-cert", p.serverCert, "-key", p.serverKey, "-www")
		url := fmt.Sprintf("tls://127.0.0.1:%d", port)
		wantUp(t, run(config.Endpoint{URL: url, Client: trust}, "[CONNECTED] == true", "[CERTIFICATE_EXPIRATION] > 89d"))
		wantDown(t, run(config.Endpoint{URL: url}, "[CONNECTED] == true"))
	})

	t.Run("https mutual TLS", func(t *testing.T) {
		port := freePort(t)
		start(t, port, openssl, "s_server", "-quiet", "-accept", "127.0.0.1:"+strconv.Itoa(port),
			"-cert", p.serverCert, "-key", p.serverKey, "-Verify", "1", "-CAfile", p.caFile, "-verify_return_error", "-www")
		url := fmt.Sprintf("https://127.0.0.1:%d/", port)
		wantUp(t, run(config.Endpoint{URL: url, Client: p.clientTLS()}, "[STATUS] == 200"))
		wantDown(t, run(config.Endpoint{URL: url, Client: trust}, "[STATUS] == 200"))
	})
}
