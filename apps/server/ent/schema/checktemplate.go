package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
)

// CheckTemplate holds check settings a new endpoint can start from, created
// through the admin API. A migration seeds the common checks.
type CheckTemplate struct {
	ent.Schema
}

func (CheckTemplate) Fields() []ent.Field {
	return []ent.Field{
		field.String("key").Unique().NotEmpty(),
		field.String("name"),
		field.String("description").Default(""),
		field.Bytes("spec").Comment("JSON-encoded config.Endpoint, without the fields each endpoint sets itself"),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}
