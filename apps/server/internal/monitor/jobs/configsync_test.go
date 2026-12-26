package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/alerttarget"
	"github.com/ArnoldVanN/argus/apps/server/ent/dashboard"
	"github.com/ArnoldVanN/argus/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/testdb"
)

func TestSyncConfigLeavesAPIRowsAlone(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()

	d.Ent.Endpoint.Create().SetKey("api-ep").SetName("API endpoint").SetType("push").
		SetIntervalSeconds(60).SetSpec([]byte(`{}`)).SetSource(endpoint.SourceAPI).ExecX(ctx)
	d.Ent.Endpoint.Create().SetKey("shared").SetName("owned by API").SetType("push").
		SetIntervalSeconds(60).SetSpec([]byte(`{}`)).SetSource(endpoint.SourceAPI).ExecX(ctx)
	d.Ent.Dashboard.Create().SetKey("api-dash").SetTitle("API dashboard").
		SetVisibility(dashboard.VisibilityPublic).SetPosition(0).SetSource(dashboard.SourceAPI).ExecX(ctx)
	d.Ent.Dashboard.Create().SetKey("shared-dash").SetTitle("owned by API").
		SetVisibility(dashboard.VisibilityPublic).SetPosition(0).SetSource(dashboard.SourceAPI).ExecX(ctx)

	sync := func(gen int64, yaml string) {
		t.Helper()
		cfg, err := config.Parse([]byte(yaml))
		if err != nil {
			t.Fatal(err)
		}
		if err := SyncConfig(ctx, d, cfg, gen, "test"); err != nil {
			t.Fatal(err)
		}
	}

	sync(1, `
dashboards:
  - { key: status, title: Status, visibility: public, sections: [{ endpoints: [a] }] }
  - { key: shared-dash, title: from config, visibility: public, sections: [{ endpoints: [a] }] }
endpoints:
  - { key: a, url: "http://a", conditions: ["[STATUS] == 200"] }
  - { key: shared, name: from config, url: "http://shared", conditions: ["[STATUS] == 200"] }
`)

	a := d.Ent.Endpoint.Query().Where(endpoint.Key("a")).OnlyX(ctx)
	if a.Source != endpoint.SourceConfig || !a.Enabled {
		t.Fatalf("a: source %s, enabled %v; want config, enabled", a.Source, a.Enabled)
	}
	shared := d.Ent.Endpoint.Query().Where(endpoint.Key("shared")).OnlyX(ctx)
	if shared.Source != endpoint.SourceAPI || shared.Name != "owned by API" {
		t.Fatalf("shared endpoint taken over by config: source %s, name %q", shared.Source, shared.Name)
	}
	sharedDash := d.Ent.Dashboard.Query().Where(dashboard.Key("shared-dash")).OnlyX(ctx)
	if sharedDash.Source != dashboard.SourceAPI || sharedDash.Title != "owned by API" {
		t.Fatalf("shared dashboard taken over by config: source %s, title %q", sharedDash.Source, sharedDash.Title)
	}

	// Dropping everything from the config disables and deletes only config rows.
	sync(2, `
dashboards:
  - { key: other, title: Other, visibility: public, sections: [{ endpoints: [b] }] }
endpoints:
  - { key: b, url: "http://b", conditions: ["[STATUS] == 200"] }
`)

	if d.Ent.Endpoint.Query().Where(endpoint.Key("a")).OnlyX(ctx).Enabled {
		t.Error("config endpoint a still enabled after removal from the config")
	}
	for _, k := range []string{"api-ep", "shared"} {
		if !d.Ent.Endpoint.Query().Where(endpoint.Key(k)).OnlyX(ctx).Enabled {
			t.Errorf("API endpoint %s disabled by config sync", k)
		}
	}
	if d.Ent.Dashboard.Query().Where(dashboard.Key("status")).ExistX(ctx) {
		t.Error("config dashboard status not deleted after removal from the config")
	}
	for _, k := range []string{"api-dash", "shared-dash"} {
		if !d.Ent.Dashboard.Query().Where(dashboard.Key(k)).ExistX(ctx) {
			t.Errorf("API dashboard %s deleted by config sync", k)
		}
	}
}

func TestSyncConfigAlertTargets(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	d.Ent.AlertTarget.Create().SetKey("shared").SetSpec([]byte(`{"type":"slack","url":"https://api.test"}`)).
		SetSource(alerttarget.SourceAPI).ExecX(ctx)

	sync := func(gen int64, yaml string) {
		t.Helper()
		cfg, err := config.Parse([]byte(yaml))
		if err != nil {
			t.Fatal(err)
		}
		if err := SyncConfig(ctx, d, cfg, gen, "test"); err != nil {
			t.Fatal(err)
		}
	}
	sync(1, `
alertTargets:
  - { key: ops, type: discord, url: https://discord.test/ops }
  - { key: shared, type: discord, url: https://discord.test/shared }
sites:
  - key: acme
    dashboards: ["*"]
    alertTargets: [{ key: acme-hook, type: webhook, url: https://acme.test/hook }]
`)
	ops := d.Ent.AlertTarget.Query().Where(alerttarget.Key("ops")).OnlyX(ctx)
	if ops.Source != alerttarget.SourceConfig || ops.Site != "" {
		t.Errorf("ops: source %s, site %q, want config, global", ops.Source, ops.Site)
	}
	if hook := d.Ent.AlertTarget.Query().Where(alerttarget.Key("acme-hook")).OnlyX(ctx); hook.Site != "acme" {
		t.Errorf("acme-hook: site %q, want acme", hook.Site)
	}
	if shared := d.Ent.AlertTarget.Query().Where(alerttarget.Key("shared")).OnlyX(ctx); shared.Source != alerttarget.SourceAPI || string(shared.Spec) != `{"type":"slack","url":"https://api.test"}` {
		t.Errorf("shared target taken over by config: source %s, spec %s", shared.Source, shared.Spec)
	}

	sync(2, `
alertTargets: [{ key: ops, type: discord, url: https://discord.test/ops }]
`)
	keys := d.Ent.AlertTarget.Query().Order(ent.Asc(alerttarget.FieldKey)).Select(alerttarget.FieldKey).StringsX(ctx)
	if len(keys) != 2 || keys[0] != "ops" || keys[1] != "shared" {
		t.Errorf("targets after removing acme-hook = %v, want [ops shared]", keys)
	}
}

func TestSyncConfigStampsResume(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()

	gen := int64(0)
	sync := func(yaml string) *ent.Endpoint {
		t.Helper()
		gen++
		cfg, err := config.Parse([]byte(yaml))
		if err != nil {
			t.Fatal(err)
		}
		if err := SyncConfig(ctx, d, cfg, gen, "test"); err != nil {
			t.Fatal(err)
		}
		return d.Ent.Endpoint.Query().Where(endpoint.Key("cron")).OnlyX(ctx)
	}
	paused := `
endpoints:
  - { key: cron, token: 0123456789abcdef, paused: true }
`
	running := `
endpoints:
  - { key: cron, token: 0123456789abcdef }
`
	removed := `
endpoints:
  - { key: other, token: 0123456789abcdef }
`

	if e := sync(paused); e.ResumedAt != nil || !e.Paused {
		t.Fatalf("new paused endpoint: paused %v, resumed_at %v; want paused, nil", e.Paused, e.ResumedAt)
	}
	first := sync(running).ResumedAt
	if first == nil {
		t.Fatal("unpausing left resumed_at unset")
	}
	if e := sync(running); e.ResumedAt == nil || !e.ResumedAt.Equal(*first) {
		t.Errorf("a sync with no change moved resumed_at from %v to %v", first, e.ResumedAt)
	}

	time.Sleep(10 * time.Millisecond)
	sync(removed)
	if e := sync(running); e.ResumedAt == nil || !e.ResumedAt.After(*first) {
		t.Errorf("re-adding a removed endpoint: resumed_at %v, want after %v", e.ResumedAt, first)
	}
}

// Without anything from a repository, the GitOps pull's sync leaves the
// config alone, so replicas with different config files don't overwrite
// each other's every minute.
func TestPeriodicSyncWithoutRepos(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	parse := func(key string) *config.Config {
		t.Helper()
		cfg, err := config.Parse([]byte(`endpoints: [{ key: ` + key + `, url: https://x.test, conditions: ["[STATUS] == 200"] }]`))
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	if err := SyncConfig(ctx, d, parse("new"), 0, "new"); err != nil {
		t.Fatal(err)
	}
	if err := syncConfig(ctx, d, parse("old"), 0, "old", true); err != nil {
		t.Fatal(err)
	}
	if !d.Ent.Endpoint.Query().Where(endpoint.Key("new"), endpoint.Enabled(true)).ExistX(ctx) {
		t.Error("the periodic sync replaced the other replica's config")
	}
}
