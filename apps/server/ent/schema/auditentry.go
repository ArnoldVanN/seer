package schema

import (
	"encoding/json"
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// AuditEntry records one change to the definitions, users or secrets: who
// made it, through which path, and the fields it changed. Entries name items
// by key instead of referencing their rows, so they outlive the items.
type AuditEntry struct {
	ent.Schema
}

func (AuditEntry) Fields() []ent.Field {
	return []ent.Field{
		field.Time("at").Default(time.Now).Immutable(),
		field.Enum("actor_kind").Values("user", "api_key", "system").Immutable(),
		field.String("actor").Default("").Immutable().
			Comment(`The user's session subject, the API key's fingerprint, or for system entries "config" or a GitOps repository's owner/name.`),
		field.String("actor_name").Default("").Immutable().
			Comment("The user's name when the entry was written, as users can be renamed by their identity provider."),
		field.String("action").Immutable().
			Comment("create, update, delete or propose for definitions, and the call's own verb for the rest, such as set_role or revoke_sessions."),
		field.String("kind").Immutable().
			Comment("site, dashboard, endpoint, alert_target, maintenance_window, check_template, secret, incident, status_update, subscriber or user."),
		field.String("key").Immutable(),
		field.String("site").Default("").Immutable().
			Comment("Key of the site the item belongs to, the site's own key for a site, and empty for deployment-wide items."),
		field.String("name").Default("").Immutable().
			Comment("The item's title or name when written, so an entry of a deleted item still reads well."),
		field.JSON("changes", []AuditChange{}).Optional().Immutable(),
		field.String("proposed_in").Default("").Immutable().
			Comment("URL of the GitOps pull request a proposal was committed to."),
	}
}

func (AuditEntry) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("at"),
		index.Fields("site", "at"),
		index.Fields("actor", "at"),
	}
}

// AuditChange is one field an audit entry changed, by its dotted path in the
// item's definition. Secret fields set Redacted and omit their values.
type AuditChange struct {
	Field    string          `json:"field"`
	Old      json.RawMessage `json:"old,omitempty"`
	New      json.RawMessage `json:"new,omitempty"`
	Redacted bool            `json:"redacted,omitempty"`
}
