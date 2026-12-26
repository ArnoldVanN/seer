package db

import (
	"github.com/ArnoldVanN/argus/apps/server/ent/schema"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
)

// ToSchemaSections converts a dashboard's sections for storing.
func ToSchemaSections(in []config.Section) []schema.Section {
	out := make([]schema.Section, len(in))
	for i, s := range in {
		out[i] = schema.Section(s)
	}
	return out
}

// ToConfigSections converts a stored dashboard's sections back.
func ToConfigSections(in []schema.Section) []config.Section {
	out := make([]config.Section, len(in))
	for i, s := range in {
		out[i] = config.Section(s)
	}
	return out
}
