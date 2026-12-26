package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Replica is a live argus process, API or worker. Each one heartbeats its
// row, so a ARGUS_SECRETS_KEY rotation can wait until every replica has the
// new key.
type Replica struct {
	ent.Schema
}

func (Replica) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(),
		field.String("hostname"),
		field.String("key_id").Default("").
			Comment("Fingerprint of the replica's ARGUS_SECRETS_KEY, empty without one."),
		field.Time("last_heartbeat"),
	}
}

func (Replica) Indexes() []ent.Index {
	return []ent.Index{index.Fields("last_heartbeat")}
}
