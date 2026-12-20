package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Incident is an incident or announcement posted by hand on one site, with
// its timeline in StatusUpdate. It lives only in the database: config sync
// never touches it.
type Incident struct {
	ent.Schema
}

func (Incident) Fields() []ent.Field {
	return []ent.Field{
		field.String("site").NotEmpty().
			Comment("Key of the site it's posted on. Other sites never show it."),
		field.Enum("kind").Values("incident", "announcement"),
		field.String("title").NotEmpty(),
		field.Strings("endpoints").Optional().
			Comment("Canonical refs of the affected endpoints."),
		field.String("status").Default("").
			Comment("Status of the latest update: investigating, identified, monitoring or resolved. Announcements have none until they're ended, which sets resolved."),
		field.Time("started_at").Default(time.Now),
		field.Time("resolved_at").Optional().Nillable().
			Comment("When the update that resolved it, or ended the announcement, was posted."),
		field.Time("ends_at").Optional().Nillable().
			Comment("Announcements only: when they stop being shown without an update that ends them."),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}

func (Incident) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("updates", StatusUpdate.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

func (Incident) Indexes() []ent.Index {
	return []ent.Index{index.Fields("site", "started_at")}
}

// StatusUpdate is one entry of an incident's timeline.
type StatusUpdate struct {
	ent.Schema
}

func (StatusUpdate) Fields() []ent.Field {
	return []ent.Field{
		field.Int("incident_id"),
		field.String("status").Default("").
			Comment("The incident's status from this update on. Empty on an announcement's updates, except resolved on the one that ends it."),
		field.Text("message"),
		field.Time("posted_at").Default(time.Now),
	}
}

func (StatusUpdate) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("incident", Incident.Type).Ref("updates").Field("incident_id").Unique().Required(),
		edge.To("messages", SubscriberMessage.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

func (StatusUpdate) Indexes() []ent.Index {
	return []ent.Index{index.Fields("incident_id", "posted_at")}
}
