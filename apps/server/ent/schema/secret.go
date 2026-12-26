package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Secret is a value config references as ${secret:NAME}.
type Secret struct {
	ent.Schema
}

func (Secret) Fields() []ent.Field {
	return []ent.Field{
		field.String("site").Default("").
			Comment("Key of the site whose definitions may reference it, empty for the deployment's."),
		field.String("name").NotEmpty(),
		field.Bytes("value").Sensitive().
			Comment("AES-256-GCM with a key derived from ARGUS_SECRETS_KEY: a version byte, the nonce, then the ciphertext."),
		field.Bool("push_token").Default(false).
			Comment("Stored from an endpoint's token field. Only these resolve for the editor's push URL, so a token can't reveal another secret."),
		field.Time("created_at").Default(time.Now).Immutable(),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

func (Secret) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site", "name").Unique(),
	}
}
