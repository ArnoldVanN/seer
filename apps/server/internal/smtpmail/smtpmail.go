// Package smtpmail sends email through the smtp server of the config.
package smtpmail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"time"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
)

// Conn is an open session with the smtp server, which can send several
// messages one after another.
type Conn struct {
	conn net.Conn
	cl   *smtp.Client
	from string
}

// Dial connects and authenticates within ctx's deadline.
func Dial(ctx context.Context, c config.SMTP) (*Conn, error) {
	from, err := mail.ParseAddress(c.From)
	if err != nil {
		return nil, fmt.Errorf("from: %w", err)
	}
	addr := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	tlsCfg := &tls.Config{ServerName: c.Host}
	var conn net.Conn
	if c.Port == 465 {
		conn, err = (&tls.Dialer{Config: tlsCfg}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, err
	}
	m := &Conn{conn: conn, from: from.Address}
	if err := m.deadline(ctx); err != nil {
		conn.Close()
		return nil, err
	}
	if m.cl, err = smtp.NewClient(conn, c.Host); err != nil {
		conn.Close()
		return nil, err
	}
	if err := m.start(c, addr, tlsCfg); err != nil {
		m.cl.Close()
		return nil, err
	}
	return m, nil
}

func (m *Conn) start(c config.SMTP, addr string, tlsCfg *tls.Config) error {
	if c.Port != 465 {
		if ok, _ := m.cl.Extension("STARTTLS"); ok {
			if err := m.cl.StartTLS(tlsCfg); err != nil {
				return err
			}
		} else if !c.AllowPlaintext && !isLocalhost(c.Host) {
			// Otherwise anyone on the path could strip STARTTLS and read the
			// message.
			return fmt.Errorf("%s doesn't offer STARTTLS. Set allowPlaintext to send unencrypted", addr)
		}
	}
	// PlainAuth refuses to send the password over an unencrypted connection
	// to anything but localhost.
	if c.Username != "" {
		return m.cl.Auth(smtp.PlainAuth("", c.Username, c.Password, c.Host))
	}
	return nil
}

// deadline applies ctx's deadline to the connection, or clears it.
func (m *Conn) deadline(ctx context.Context) error {
	dl, _ := ctx.Deadline()
	return m.conn.SetDeadline(dl)
}

// Send sends msg, a full message with its headers, to the addresses to,
// within ctx's deadline.
func (m *Conn) Send(ctx context.Context, to []string, msg []byte) error {
	if err := m.deadline(ctx); err != nil {
		return err
	}
	if err := m.cl.Mail(m.from); err != nil {
		return err
	}
	for _, to := range to {
		a, err := mail.ParseAddress(to)
		if err != nil {
			return fmt.Errorf("to: %w", err)
		}
		if err := m.cl.Rcpt(a.Address); err != nil {
			return err
		}
	}
	w, err := m.cl.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	return w.Close()
}

// Ready checks within ctx's deadline that the server still answers, and
// ends a transaction a failed Send left open.
func (m *Conn) Ready(ctx context.Context) error {
	if err := m.deadline(ctx); err != nil {
		return err
	}
	return m.cl.Reset()
}

// Close ends the session. A message already sent stays sent if QUIT fails,
// so its error isn't returned.
func (m *Conn) Close() {
	m.conn.SetDeadline(time.Now().Add(5 * time.Second)) //nolint:errcheck
	m.cl.Quit()                                         //nolint:errcheck
	m.cl.Close()                                        //nolint:errcheck
}

// Send sends one message in a session of its own.
func Send(ctx context.Context, c config.SMTP, to []string, msg []byte) error {
	m, err := Dial(ctx, c)
	if err != nil {
		return err
	}
	defer m.Close()
	return m.Send(ctx, to, msg)
}

// Rejected reports whether err is the server refusing a command. The session
// is still usable after Ready, unlike after a network error.
func Rejected(err error) bool {
	var te *textproto.Error
	return errors.As(err, &te)
}

// isLocalhost matches what smtp.PlainAuth treats as local: a relay on the
// same machine (or pod) needs no TLS.
func isLocalhost(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}
