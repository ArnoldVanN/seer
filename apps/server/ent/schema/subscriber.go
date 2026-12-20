package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Subscriber is an email address that gets a site's incident updates. It
// gets them once it's confirmed from the email Subscribe sends.
type Subscriber struct {
	ent.Schema
}

func (Subscriber) Fields() []ent.Field {
	return []ent.Field{
		field.String("site").NotEmpty(),
		field.String("email").NotEmpty().Comment("Lowercased."),
		field.String("token").Unique().NotEmpty().Sensitive().
			Comment("In the confirm and unsubscribe links of the emails sent to it."),
		field.Time("confirmed_at").Optional().Nillable(),
		field.Time("confirm_sent_at").Optional().Nillable().
			Comment("When the last confirmation email was queued, so subscribing again doesn't send one each time."),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}

func (Subscriber) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("messages", SubscriberMessage.Type).
			Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

func (Subscriber) Indexes() []ent.Index {
	return []ent.Index{index.Fields("site", "email").Unique()}
}

// SubscriberMessage is an email waiting to be sent to a subscriber, queued
// like Notification. An update's email is rendered when it's sent, so an
// edit made before then is included, and deleting the update drops it.
type SubscriberMessage struct {
	ent.Schema
}

func (SubscriberMessage) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id"),
		field.Int("subscriber_id"),
		field.Enum("kind").Values("confirm", "update"),
		field.Int("status_update_id").Optional().Nillable().
			Comment("Update messages: the status update to send."),
		field.Int("attempts").Default(0),
		field.Time("next_attempt_at").Default(time.Now),
		field.String("last_error").Default(""),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}

func (SubscriberMessage) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("subscriber", Subscriber.Type).Ref("messages").Field("subscriber_id").Unique().Required(),
		edge.From("status_update", StatusUpdate.Type).Ref("messages").Field("status_update_id").Unique(),
	}
}

func (SubscriberMessage) Indexes() []ent.Index {
	return []ent.Index{index.Fields("subscriber_id", "id")}
}
