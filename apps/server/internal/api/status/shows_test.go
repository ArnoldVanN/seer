package status

import (
	"testing"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/schema"
)

func TestShows(t *testing.T) {
	d := &ent.Dashboard{Key: "home", Sections: []schema.Section{
		{Title: "Sites", Endpoints: []string{"example-web"}},
		{Endpoints: []string{"db"}},
	}}
	for key, want := range map[string]bool{"example-web": true, "db": true, "acme-web": false} {
		if got := shows(d, &ent.Endpoint{Key: key}); got != want {
			t.Errorf("shows(home, %s) = %v, want %v", key, got, want)
		}
	}
}
