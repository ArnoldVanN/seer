package checker

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
)

// pki is a throwaway CA with a server certificate for localhost and
// 127.0.0.1 and a client certificate, all also written as PEM files.
type pki struct {
	pool                          *x509.CertPool
	server, client                tls.Certificate
	caFile, serverCert, serverKey string
	clientCert, clientKey         string
	notAfter                      time.Time
}

func newPKI(t *testing.T) *pki {
	t.Helper()
	dir := t.TempDir()
	p := &pki{pool: x509.NewCertPool(), notAfter: time.Now().Add(90 * 24 * time.Hour).Truncate(time.Second)}

	caKey := genKey(t)
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "argus test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, _ := x509.ParseCertificate(caDER)
	p.pool.AddCert(ca)
	p.caFile = writePEM(t, dir, "ca.pem", "CERTIFICATE", caDER)

	leaf := func(serial int64, name string, usage x509.ExtKeyUsage) (tls.Certificate, string, string) {
		key := genKey(t)
		tmpl := &x509.Certificate{
			SerialNumber: big.NewInt(serial),
			Subject:      pkix.Name{CommonName: name},
			NotBefore:    time.Now().Add(-time.Hour),
			NotAfter:     p.notAfter,
			ExtKeyUsage:  []x509.ExtKeyUsage{usage},
			KeyUsage:     x509.KeyUsageDigitalSignature,
			DNSNames:     []string{"localhost"},
			IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1)},
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
		if err != nil {
			t.Fatal(err)
		}
		keyDER, _ := x509.MarshalECPrivateKey(key)
		certFile := writePEM(t, dir, name+".pem", "CERTIFICATE", der)
		keyFile := writePEM(t, dir, name+"-key.pem", "EC PRIVATE KEY", keyDER)
		cert, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			t.Fatal(err)
		}
		return cert, certFile, keyFile
	}
	p.server, p.serverCert, p.serverKey = leaf(2, "server", x509.ExtKeyUsageServerAuth)
	p.client, p.clientCert, p.clientKey = leaf(3, "client", x509.ExtKeyUsageClientAuth)
	return p
}

// serverTLS serves the server certificate. With mutual set it requires a
// client certificate from the CA.
func (p *pki) serverTLS(mutual bool) *tls.Config {
	cfg := &tls.Config{Certificates: []tls.Certificate{p.server}}
	if mutual {
		cfg.ClientAuth, cfg.ClientCAs = tls.RequireAndVerifyClientCert, p.pool
	}
	return cfg
}

// clientTLS is the endpoint config that trusts the CA and presents the
// client certificate.
func (p *pki) clientTLS() *config.ClientOptions {
	return &config.ClientOptions{TLS: &config.ClientTLS{CAFile: p.caFile, CertFile: p.clientCert, KeyFile: p.clientKey}}
}

func genKey(t *testing.T) *ecdsa.PrivateKey {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func writePEM(t *testing.T, dir, name, typ string, der []byte) string {
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// run checks e with a short timeout and the given conditions.
func run(e config.Endpoint, conds ...string) Outcome {
	e.Conditions = conds
	if e.Timeout == 0 {
		e.Timeout = config.Duration(5 * time.Second)
	}
	e.ApplyDefaults()
	return runOpen(&e)
}

func wantUp(t *testing.T, o Outcome) {
	t.Helper()
	if !o.Success {
		t.Fatalf("want success, got error %q, failed %v", o.Error, o.Failed)
	}
}

func wantDown(t *testing.T, o Outcome) {
	t.Helper()
	if o.Success {
		t.Fatalf("want failure, got success: %+v", o)
	}
}

// listen is a TCP listener on a free loopback port.
func listen(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

// runOpen runs a check without a guard, as for the config files' endpoints.
func runOpen(e *config.Endpoint) Outcome { return Run(context.Background(), e, nil) }
