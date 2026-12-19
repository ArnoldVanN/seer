package secrets_test

import (
	"context"
	"strings"
	"testing"

	"github.com/ArnoldVanN/seer/apps/server/internal/config"
	"github.com/ArnoldVanN/seer/apps/server/internal/secrets"
	"github.com/ArnoldVanN/seer/apps/server/internal/store/testdb"
)

func TestStore(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	sec, err := secrets.New(d, strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	if err := sec.Set(ctx, "", "TOKEN", "deployment-value"); err != nil {
		t.Fatal(err)
	}
	if err := sec.Set(ctx, "acme", "TOKEN", "site-value"); err != nil {
		t.Fatal(err)
	}
	if err := sec.Set(ctx, "", "bad-name", "x"); err == nil {
		t.Error("an invalid name should be refused")
	}

	for site, want := range map[string]string{"": "a deployment-value b", "acme": "a site-value b"} {
		if got, err := sec.Resolve(ctx, site, "a ${secret:TOKEN} b"); err != nil || got != want {
			t.Errorf("resolve in %q = %q, %v, want %q", site, got, err, want)
		}
	}
	if _, err := sec.Resolve(ctx, "other", "${secret:TOKEN}"); err == nil || !strings.Contains(err.Error(), "isn't in site other's secrets") {
		t.Errorf("another site's secret: %v", err)
	}
	if got, err := (*secrets.Store)(nil).Resolve(ctx, "", "no references"); err != nil || got != "no references" {
		t.Errorf("nil store without references = %q, %v", got, err)
	}
	if _, err := (*secrets.Store)(nil).Resolve(ctx, "", "${secret:TOKEN}"); err == nil {
		t.Error("a nil store should fail on a reference")
	}

	// The value is stored encrypted, and doesn't decrypt with another key.
	row := d.Ent.Secret.Query().FirstX(ctx)
	if strings.Contains(string(row.Value), "value") {
		t.Error("value stored in plain text")
	}
	other, err := secrets.New(d, strings.Repeat("o", 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Resolve(ctx, "", "${secret:TOKEN}"); err == nil || !strings.Contains(err.Error(), "can't be decrypted") {
		t.Errorf("another key: %v", err)
	}

	e := config.Endpoint{URL: "https://x.test/?k=${secret:TOKEN}", Headers: map[string]string{"Authorization": "Bearer ${secret:TOKEN}"}}
	stored := e.Headers
	redact, err := sec.ResolveEndpoint(ctx, "", &e)
	if err != nil || e.URL != "https://x.test/?k=deployment-value" || e.Headers["Authorization"] != "Bearer deployment-value" {
		t.Fatalf("resolved endpoint = %+v, %v", e, err)
	}
	if stored["Authorization"] != "Bearer ${secret:TOKEN}" {
		t.Error("resolving changed the stored headers")
	}
	if got := redact(`Get "https://x.test/?k=deployment-value": timeout`); got != `Get "https://x.test/?k=${secret:TOKEN}": timeout` {
		t.Errorf("redacted = %q", got)
	}

	if err := sec.Missing(ctx, "", "${secret:TOKEN} ${secret:NOPE}"); err == nil || !strings.Contains(err.Error(), "${secret:NOPE}") || strings.Contains(err.Error(), "${secret:TOKEN}") {
		t.Errorf("missing = %v", err)
	}
	if ok, err := sec.Delete(ctx, "acme", "TOKEN"); !ok || err != nil {
		t.Errorf("delete = %v, %v", ok, err)
	}
	if list, err := sec.List(ctx); err != nil || len(list) != 1 || list[0].Name != "TOKEN" || list[0].Site != "" {
		t.Errorf("list = %v, %v", list, err)
	}
}
