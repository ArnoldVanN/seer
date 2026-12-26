package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// AlertTarget is a named place to send alerts, from the config file or the
// admin API. Endpoint alerts name it as their target.
type AlertTarget struct {
	ent.Schema
}

func (AlertTarget) Fields() []ent.Field {
	return []ent.Field{
		field.String("key").NotEmpty(),
		field.Bytes("spec").Comment("JSON-encoded config.AlertTarget"),
		field.String("site").Default("").
			Comment("Key of the site whose endpoints may use it, empty for every endpoint."),
		field.Enum("source").Values("config", "api").Default("config").
			Comment("What owns the row: config sync only touches config rows, the write API only api rows."),
		field.String("origin").Default("").
			Comment("Config rows: the git source that defines it, empty for argus's config files."),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

func (AlertTarget) Indexes() []ent.Index {
	return []ent.Index{index.Fields("site", "key").Unique()}
}
