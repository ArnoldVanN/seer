package checker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/monitor/condition"
	"github.com/ArnoldVanN/argus/apps/server/internal/netguard"
)

// errKexDone ends the handshake once the server has proven its host key,
// before any authentication request is sent.
var errKexDone = errors.New("ssh: key exchange done")

// probeSSH completes the key exchange with the server at ssh://host[:port],
// then stops before authentication: getting that far shows sshd is serving,
// not just accepting connections. With client.ssh.hostKeys the server must
// also present one of those keys. [BODY] is the server's version line, such
// as "SSH-2.0-OpenSSH_9.6".
func probeSSH(ctx context.Context, e *config.Endpoint, g *netguard.Guard, out *condition.Context) error {
	pinned, err := e.Client.HostKeys()
	if err != nil {
		return err
	}
	addr := withPort(hostPort(e.URL), "22")
	start := time.Now()
	conn, err := dialer(e, g).DialContext(ctx, "tcp", addr)
	if err != nil {
		out.ResponseTime = time.Since(start)
		return err
	}
	defer conn.Close()
	setIP(out, conn)
	deadline(ctx, conn)

	banner := &bannerConn{Conn: conn}
	kex := false
	var keyErr error
	cfg := &ssh.ClientConfig{
		User:              "argus",
		HostKeyAlgorithms: hostKeyAlgorithms(pinned),
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if len(pinned) > 0 && !slices.ContainsFunc(pinned, func(p ssh.PublicKey) bool {
				return bytes.Equal(p.Marshal(), key.Marshal())
			}) {
				keyErr = fmt.Errorf("ssh host key %s %s is not one of client.ssh.hostKeys", key.Type(), ssh.FingerprintSHA256(key))
				return keyErr
			}
			kex = true
			return errKexDone
		},
	}
	c, _, _, err := ssh.NewClientConn(banner, addr, cfg)
	out.ResponseTime = time.Since(start)
	if c != nil {
		c.Close()
	}
	out.Body = banner.line()
	switch {
	case keyErr != nil:
		return keyErr
	case !kex:
		return fmt.Errorf("ssh handshake: %w", err)
	}
	out.Connected = true
	return nil
}

// hostKeyAlgorithms makes the server sign with a pinned key's type, when it
// has several host keys. nil leaves the library's defaults.
func hostKeyAlgorithms(pinned []ssh.PublicKey) []string {
	var algs []string
	for _, k := range pinned {
		if k.Type() == ssh.KeyAlgoRSA {
			algs = append(algs, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256)
			continue
		}
		algs = append(algs, k.Type())
	}
	return algs
}

// bannerConn keeps what the server sends up to its version line. RFC 4253
// lets a server send other lines before it.
type bannerConn struct {
	net.Conn
	buf  []byte
	done bool
}

// Servers may send at most this much before the version line.
const maxBanner = 8 << 10

func (b *bannerConn) Read(p []byte) (int, error) {
	n, err := b.Conn.Read(p)
	if !b.done {
		b.buf = append(b.buf, p[:n]...)
		b.done = b.version() != nil || len(b.buf) > maxBanner
	}
	return n, err
}

// version is the first complete line starting with "SSH-", or nil.
func (b *bannerConn) version() []byte {
	rest := b.buf
	for {
		l, r, ok := bytes.Cut(rest, []byte("\n"))
		if !ok {
			return nil
		}
		if bytes.HasPrefix(l, []byte("SSH-")) {
			return bytes.TrimRight(l, "\r")
		}
		rest = r
	}
}

// line is the version line, or else the first line, for [BODY].
func (b *bannerConn) line() []byte {
	if v := b.version(); v != nil {
		return v
	}
	l, _, _ := bytes.Cut(b.buf, []byte("\n"))
	return bytes.TrimRight(l, "\r")
}
