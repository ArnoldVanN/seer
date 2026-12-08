package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
)

// MaintenanceWindow is a planned window from the config file or the admin
// API. Its schedule and selectors are in spec. There are only ever a few, so
// they're read whole and evaluated in Go.
type MaintenanceWindow struct {
	ent.Schema
}

func (MaintenanceWindow) Fields() []ent.Field {
	return []ent.Field{
		field.String("key").Unique().NotEmpty(),
		field.Bytes("spec").Comment("JSON-encoded config.Maintenance"),
		field.String("site").Default("").
			Comment("Key of the site that defines it, empty at the top level. Its groups match only endpoints of the same site."),
		field.Enum("source").Values("config", "api").Default("config").
			Comment("What owns the row: config sync only touches config rows, the write API only api rows."),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}
