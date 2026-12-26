package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Endpoint is a check synced from the config file. The full definition lives
// in Spec so new check options don't need a migration.
type Endpoint struct {
	ent.Schema
}

func (Endpoint) Fields() []ent.Field {
	return []ent.Field{
		field.String("key").NotEmpty(),
		field.String("name"),
		field.String("type"),
		field.Int("interval_seconds").Positive(),
		field.Bool("enabled").Default(true),
		field.Bool("paused").Default(false).
			Comment("Not checked, but still shown on dashboards and badges."),
		field.Time("resumed_at").Optional().Nillable().
			Comment("When it was last unpaused or re-enabled. Push endpoints count missed pings from here."),
		field.Bytes("spec").Comment("JSON-encoded config.Endpoint"),
		field.String("site").Default("").
			Comment("Key of the site that defines it, empty at the top level."),
		field.Enum("source").Values("config", "api").Default("config").
			Comment("What owns the row: config sync only touches config rows, the write API only api rows."),
		field.String("origin").Default("").
			Comment("Config rows: the git source that defines it, empty for argus's config files."),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

func (Endpoint) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("state", EndpointState.Type).Unique().
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("results", Result.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("rollups", Rollup.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("notifications", Notification.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

func (Endpoint) Indexes() []ent.Index {
	return []ent.Index{index.Fields("site", "key").Unique()}
}
