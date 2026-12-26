package config

import (
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/crypto/ssh"
)

// ClientOptions change how a check connects. Which ones apply depends on
// the endpoint's type, as clientOptionTypes lists.
type ClientOptions struct {
	// An http, https or socks5 URL. HTTP and WebSocket checks only.
	Proxy string `yaml:"proxy,omitempty" json:"proxy,omitempty"`
	// A nameserver to resolve the endpoint's host with, instead of the
	// system's: "1.1.1.1", "udp://1.1.1.1:53" or "tcp://[2606:4700::1111]:53".
	DNSResolver string     `yaml:"dnsResolver,omitempty" json:"dnsResolver,omitempty"`
	TLS         *ClientTLS `yaml:"tls,omitempty" json:"tls,omitempty"`
	SSH         *ClientSSH `yaml:"ssh,omitempty" json:"ssh,omitempty"`
}

// ClientSSH pins the server's identity for ssh checks.
type ClientSSH struct {
	// Public keys in authorized_keys format, such as "ssh-ed25519 AAAA…".
	// The check fails unless the server presents one of them.
	HostKeys []string `yaml:"hostKeys,omitempty" json:"hostKeys,omitempty"`
}

// HostKeys parses client.ssh.hostKeys. It's nil when none are set.
func (c *ClientOptions) HostKeys() ([]ssh.PublicKey, error) {
	if c == nil || c.SSH == nil {
		return nil, nil
	}
	var keys []ssh.PublicKey
	for _, s := range c.SSH.HostKeys {
		k, _, _, _, err := ssh.ParseAuthorizedKey([]byte(s))
		if err != nil {
			return nil, fmt.Errorf("hostKeys: %q is not a public key in authorized_keys format", s)
		}
		if _, ok := k.(*ssh.Certificate); ok {
			return nil, fmt.Errorf("hostKeys: %q is a certificate, not a public key", s)
		}
		keys = append(keys, k)
	}
	return keys, nil
}

// ClientTLS holds PEM files on Argus's disk. They are read on every check,
// so rotated certificates are picked up without a restart.
type ClientTLS struct {
	// A client certificate and its key, for mutual TLS.
	CertFile string `yaml:"certFile,omitempty" json:"certFile,omitempty"`
	KeyFile  string `yaml:"keyFile,omitempty" json:"keyFile,omitempty"`
	// CAs to verify the server with, instead of the system's.
	CAFile string `yaml:"caFile,omitempty" json:"caFile,omitempty"`
}

var clientOptionTypes = map[string][]string{
	"proxy":       {"http", "websocket"},
	"dnsResolver": {"http", "websocket", "grpc", "tcp", "ssh", "tls", "starttls"},
	"tls":         {"http", "websocket", "grpc", "tls", "starttls"},
	"ssh":         {"ssh"},
}

// Resolver is a parsed dnsResolver: network is udp or tcp, addr host:port.
func (c *ClientOptions) Resolver() (network, addr string, err error) {
	network, addr = "udp", c.DNSResolver
	if n, rest, ok := strings.Cut(addr, "://"); ok {
		network, addr = n, rest
	}
	if network != "udp" && network != "tcp" {
		return "", "", fmt.Errorf("dnsResolver %q: scheme must be udp or tcp", c.DNSResolver)
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(strings.Trim(addr, "[]"), "53")
	}
	host, _, _ := net.SplitHostPort(addr)
	if net.ParseIP(host) == nil {
		return "", "", fmt.Errorf("dnsResolver %q: must be an IP address", c.DNSResolver)
	}
	return network, addr, nil
}

func (c *ClientOptions) validate(where, typ string) []error {
	if c == nil {
		return nil
	}
	var errs []error
	only := func(opt string) {
		if allowed := clientOptionTypes[opt]; !slices.Contains(allowed, typ) {
			errs = append(errs, fmt.Errorf("%s: client.%s is for %s endpoints", where, opt, strings.Join(allowed, ", ")))
		}
	}
	if c.Proxy != "" {
		only("proxy")
		u, err := url.Parse(c.Proxy)
		if err != nil || u.Host == "" || !slices.Contains([]string{"http", "https", "socks5", "socks5h"}, u.Scheme) {
			errs = append(errs, fmt.Errorf("%s: client.proxy must be an http, https or socks5 URL", where))
		}
	}
	if c.DNSResolver != "" {
		only("dnsResolver")
		if _, _, err := c.Resolver(); err != nil {
			errs = append(errs, fmt.Errorf("%s: client.%w", where, err))
		}
	}
	if t := c.TLS; t != nil {
		only("tls")
		if (t.CertFile == "") != (t.KeyFile == "") {
			errs = append(errs, fmt.Errorf("%s: client.tls needs both certFile and keyFile, or neither", where))
		}
	}
	if c.SSH != nil {
		only("ssh")
		if len(c.SSH.HostKeys) == 0 {
			errs = append(errs, fmt.Errorf("%s: client.ssh needs at least one hostKeys entry", where))
		} else if _, err := c.HostKeys(); err != nil {
			errs = append(errs, fmt.Errorf("%s: client.ssh.%w", where, err))
		}
	}
	return errs
}
