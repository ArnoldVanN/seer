package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
)

// User is someone who has signed in to the web app, keyed by their session
// subject. A row is created on first sign-in and updated on every sign-in
// after it.
type User struct {
	ent.Schema
}

func (User) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable().NotEmpty().Comment(`Session subject: "admin:<username>" or "oidc:<sub>"`),
		field.String("name"),
		field.String("email").Default(""),
		field.String("username").Default(""),
		field.Enum("role").Values("none", "editor", "admin").Default("none"),
		field.Bool("blocked").Default(false),
		field.Time("created_at").Default(time.Now).Immutable(),
		field.Time("last_sign_in_at").Default(time.Now),
	}
}
