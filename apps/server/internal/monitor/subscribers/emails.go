package subscribers

import (
	"bytes"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/incident"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/incidents"
)

// subscription is what emails to one subscriber of a site link to.
type subscription struct {
	// The site's title, which emails name it by.
	site string
	// Base of the links: https://<first host> or server.publicUrl.
	base  string
	token string
}

// mailBody is an email to a subscriber before its headers are added.
type mailBody struct {
	subject, body string
	// Set on update emails, for the List-Unsubscribe headers.
	unsubscribe string
}

func (s subscription) link(path string) string {
	return s.base + path + "?token=" + url.QueryEscape(s.token)
}

func (s subscription) confirmEmail() mailBody {
	return mailBody{
		subject: "Confirm your subscription to " + s.site,
		body: "Confirm that you want email updates about incidents on " + s.site + ":\n\n" +
			s.link("/subscribe/confirm") + "\n\n" +
			"If you didn't subscribe, ignore this email. You won't get any updates unless the subscription is confirmed.\n",
	}
}

var statusLabels = map[string]string{
	incidents.Investigating: "Investigating",
	incidents.Identified:    "Identified",
	incidents.Monitoring:    "Monitoring",
	incidents.Resolved:      "Resolved",
}

// updateEmail is the email of status update u of incident in.
func (s subscription) updateEmail(in *ent.Incident, u *ent.StatusUpdate) mailBody {
	status := statusLabels[u.Status]
	if in.Kind == incident.KindAnnouncement && u.Status == incidents.Resolved {
		status = "Ended"
	}
	subject := "[" + s.site + "] " + in.Title
	if status != "" {
		subject += ": " + status
	}
	var b strings.Builder
	b.WriteString(in.Title + "\n")
	if status != "" {
		b.WriteString(status + "\n")
	}
	b.WriteString("\n" + u.Message + "\n\n")
	b.WriteString("Posted " + u.PostedAt.UTC().Format(timeFormat) + "\n")
	if in.Kind == incident.KindAnnouncement && u.Status != incidents.Resolved {
		b.WriteString("Starts " + in.StartedAt.UTC().Format(timeFormat) + "\n")
		if in.EndsAt != nil {
			b.WriteString("Ends " + in.EndsAt.UTC().Format(timeFormat) + "\n")
		}
	}
	fmt.Fprintf(&b, "\nFull timeline: %s/incidents/%d\n", s.base, in.ID)
	unsubscribe := s.link("/subscribe/unsubscribe")
	b.WriteString("\n-- \nYou get this email because you subscribed to updates from " + s.site + ".\n")
	b.WriteString("Unsubscribe: " + unsubscribe + "\n")
	return mailBody{subject: subject, body: b.String(), unsubscribe: s.link("/subscribe/unsubscribe/one-click")}
}

const timeFormat = "Jan 2, 2006 15:04 UTC"

// encode adds the headers. id is the queued message's, which makes its
// Message-ID unique.
func (m mailBody) encode(from, to string, id int64, at time.Time) []byte {
	var b bytes.Buffer
	header := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	header("From", from)
	header("To", to)
	header("Subject", mime.QEncoding.Encode("utf-8", m.subject))
	header("Date", at.Format(time.RFC1123Z))
	domain := "argus.invalid"
	if a, err := mail.ParseAddress(from); err == nil {
		if _, d, ok := strings.Cut(a.Address, "@"); ok {
			domain = d
		}
	}
	header("Message-ID", fmt.Sprintf("<subscriber.%d.%d@%s>", id, at.UnixNano(), domain))
	// Asks auto-responders not to reply.
	header("Auto-Submitted", "auto-generated")
	if m.unsubscribe != "" {
		// RFC 8058 one-click unsubscribe, which mail clients show as a
		// button.
		header("List-Unsubscribe", "<"+m.unsubscribe+">")
		header("List-Unsubscribe-Post", "List-Unsubscribe=One-Click")
	}
	header("MIME-Version", "1.0")
	header("Content-Type", "text/plain; charset=utf-8")
	// Messages may have lines longer than SMTP's 998 octets.
	header("Content-Transfer-Encoding", "quoted-printable")
	b.WriteString("\r\n")
	w := quotedprintable.NewWriter(&b)
	w.Write([]byte(strings.ReplaceAll(m.body, "\n", "\r\n"))) //nolint:errcheck
	w.Close()                                                 //nolint:errcheck
	return b.Bytes()
}
