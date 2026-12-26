package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type Dashboard struct {
	ent.Schema
}

func (Dashboard) Fields() []ent.Field {
	return []ent.Field{
		field.String("key").NotEmpty(),
		field.String("title"),
		field.Enum("visibility").Values("public", "private"),
		field.Int("position"),
		field.JSON("sections", []Section{}).Optional(),
		field.Bool("top_level_endpoints").Default(false).
			Comment("Shows every enabled top-level endpoint in one untitled section, instead of sections. Config sync sets it on the implicit dashboard of a config without dashboards."),
		field.Strings("allowed_groups").Optional().
			Comment("Private dashboards only: auth groups allowed to view it. Empty means any signed-in user."),
		field.String("site").Default("").
			Comment("Key of the site it belongs to, empty at the top level. That site shows it, after the dashboards it lists."),
		field.String("description").Default(""),
		field.String("default_range").Default("").
			Comment("History range shown when the URL doesn't pick one: 24h, 7d, 30d, 90d or 1y."),
		field.Text("custom_css").Default(""),
		field.Bool("unlisted").Default(false).
			Comment("Left out of the dashboard list but still viewable by URL, and still counts for badges and endpoint pages."),
		field.Enum("source").Values("config", "api").Default("config").
			Comment("What owns the row: config sync only touches config rows, the write API only api rows."),
		field.String("origin").Default("").
			Comment("Config rows: the git source that defines it, empty for argus's config files."),
	}
}

// Section is a titled part of a dashboard: its endpoints' keys, in order.
// It mirrors config.Section, which the generated code can't import because
// ent declares its own config.
type Section struct {
	Title     string   `json:"title,omitempty"`
	Endpoints []string `json:"endpoints"`
}

func (Dashboard) Indexes() []ent.Index {
	return []ent.Index{index.Fields("site", "key").Unique()}
}
