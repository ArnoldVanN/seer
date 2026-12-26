package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
)

// GitSource is a file argus pulls definitions from, in a GitOps repository.
// Config sync builds the config from argus's config files and the last valid
// content of each source.
type GitSource struct {
	ent.Schema
}

func (GitSource) Fields() []ent.Field {
	return []ent.Field{
		field.String("key").Unique().NotEmpty().
			Comment(`"deployment" for the repository under gitops in the config file.`),
		field.String("repo"),
		field.String("path"),
		field.String("branch"),
		field.String("commit").Default("").
			Comment("The last commit pulled, valid or not."),
		field.Bytes("content").Optional().
			Comment("The file at the last commit that made a valid config. Empty until one does."),
		field.String("content_commit").Default("").
			Comment("The commit content is from."),
		field.String("error").Default("").
			Comment("Why the file at commit isn't used, empty when it is."),
		field.Time("checked_at").Optional().Nillable(),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
	}
}
