package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// MaintenanceWindow is a planned window from the config file or the admin
// API. Its schedule and selectors are in spec. There are only ever a few, so
// they're read whole and evaluated in Go.
type MaintenanceWindow struct {
	ent.Schema
}

func (MaintenanceWindow) Fields() []ent.Field {
	return []ent.Field{
		field.String("key").NotEmpty(),
		field.Bytes("spec").Comment("JSON-encoded config.Maintenance"),
		field.String("site").Default("").
			Comment("Key of the site that defines it, empty at the top level."),
		field.Enum("source").Values("config", "api").Default("config").
			Comment("What owns the row: config sync only touches config rows, the write API only api rows."),
		field.String("origin").Default("").
			Comment("Config rows: the git source that defines it, empty for argus's config files."),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

func (MaintenanceWindow) Indexes() []ent.Index {
	return []ent.Index{index.Fields("site", "key").Unique()}
}
