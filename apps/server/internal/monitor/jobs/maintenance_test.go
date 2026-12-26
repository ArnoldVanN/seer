package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/argus/apps/server/ent/rollup"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/testdb"
)

func TestRollupResponseTimesCountSuccessesOnly(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	cfg, err := config.Parse([]byte(`
endpoints:
  - { key: a, url: "http://a", conditions: ["[STATUS] == 200"] }
  - { key: b, url: "http://b", conditions: ["[STATUS] == 200"] }
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	ids := d.Ent.Endpoint.Query().Order(ent.Asc(endpoint.FieldKey)).IDsX(ctx)

	// a: two successes and a fast failure. b: failures only.
	at := time.Now().UTC().Truncate(5 * time.Minute)
	for i, r := range []struct {
		ep int
		ok bool
		ms int64
	}{{ids[0], true, 100}, {ids[0], true, 300}, {ids[0], false, 5}, {ids[1], false, 7}} {
		d.Ent.Result.Create().SetEndpointID(r.ep).SetSlot(int64(i)).SetCheckedAt(at.Add(time.Duration(i) * time.Second)).
			SetSuccess(r.ok).SetResponseTimeMs(r.ms).ExecX(ctx)
	}
	if err := Rollup(ctx, d); err != nil {
		t.Fatal(err)
	}

	for _, res := range []rollup.Resolution{rollup.Resolution5m, rollup.Resolution1h, rollup.Resolution1d} {
		a := d.Ent.Rollup.Query().Where(rollup.EndpointID(ids[0]), rollup.ResolutionEQ(res)).OnlyX(ctx)
		if a.Checks != 3 || a.Successes != 2 || a.RtSumMs != 400 || a.RtMinMs != 100 || a.RtMaxMs != 300 {
			t.Errorf("%s rollup of a = %+v, want 3 checks and times of the 2 successes", res, a)
		}
		b := d.Ent.Rollup.Query().Where(rollup.EndpointID(ids[1]), rollup.ResolutionEQ(res)).OnlyX(ctx)
		if b.Checks != 1 || b.RtSumMs != 0 || b.RtMinMs != 0 || b.RtMaxMs != 0 {
			t.Errorf("%s rollup of b = %+v, want no response times", res, b)
		}
	}
}

func TestRollupLeavesOutMaintenance(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	cfg, err := config.Parse([]byte(`
endpoints:
  - { key: a, url: "http://a", conditions: ["[STATUS] == 200"] }
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := SyncConfig(ctx, d, cfg, 0, "test"); err != nil {
		t.Fatal(err)
	}
	id := d.Ent.Endpoint.Query().OnlyIDX(ctx)

	// Outside maintenance: one success. Inside: a failure and a slow success.
	at := time.Now().UTC().Truncate(5 * time.Minute)
	for i, r := range []struct {
		ok, maint bool
		ms        int64
	}{{true, false, 100}, {false, true, 5}, {true, true, 900}} {
		d.Ent.Result.Create().SetEndpointID(id).SetSlot(int64(i)).SetCheckedAt(at.Add(time.Duration(i) * time.Second)).
			SetSuccess(r.ok).SetResponseTimeMs(r.ms).SetMaintenance(r.maint).ExecX(ctx)
	}
	if err := Rollup(ctx, d); err != nil {
		t.Fatal(err)
	}
	for _, res := range []rollup.Resolution{rollup.Resolution5m, rollup.Resolution1h, rollup.Resolution1d} {
		r := d.Ent.Rollup.Query().Where(rollup.EndpointID(id), rollup.ResolutionEQ(res)).OnlyX(ctx)
		if r.Checks != 1 || r.Successes != 1 || r.Maintenance != 2 || r.RtSumMs != 100 || r.RtMaxMs != 100 {
			t.Errorf("%s rollup = %+v, want 1 check, 1 success, 2 maintenance and only the first's time", res, r)
		}
	}
}
