package audit

import (
	"testing"
)

func TestDiff(t *testing.T) {
	before := map[string]any{
		"interval": "60s",
		"url":      "https://a.test",
		"headers":  map[string]any{"Authorization": "Bearer old", "Accept": "text/html"},
		"paused":   false,
		"tags":     []any{"a"},
	}
	after := map[string]any{
		"interval": "30s",
		"url":      "https://a.test",
		"headers":  map[string]any{"Authorization": "Bearer new", "Accept": "text/html"},
		"tags":     []any{"a", "b"},
		"name":     "API",
	}
	got := Diff(before, after, nil, nil, []string{"headers"})
	want := []struct {
		field    string
		old, new string
		redacted bool
	}{
		{field: "headers.Authorization", redacted: true},
		{field: "interval", old: `"60s"`, new: `"30s"`},
		{field: "name", new: `"API"`},
		{field: "tags", old: `["a"]`, new: `["a","b"]`},
	}
	if len(got) != len(want) {
		t.Fatalf("Diff = %+v, want %d changes", got, len(want))
	}
	for i, w := range want {
		g := got[i]
		if g.Field != w.field || string(g.Old) != w.old || string(g.New) != w.new || g.Redacted != w.redacted {
			t.Errorf("change %d = {%s %s %s %v}, want %+v", i, g.Field, g.Old, g.New, g.Redacted, w)
		}
	}
}

func TestDiffSecretVersions(t *testing.T) {
	def := map[string]any{"headers": map[string]any{"X-Token": "${secret:api_token}"}, "url": "https://a.test"}
	got := Diff(def, def, map[string]string{"headers.X-Token": "api_token@1"}, map[string]string{"headers.X-Token": "api_token@2"}, nil)
	if len(got) != 1 || got[0].Field != "headers.X-Token" || !got[0].Redacted || got[0].Old != nil {
		t.Errorf("Diff = %+v, want a redacted change to headers.X-Token", got)
	}
}

func TestRedacted(t *testing.T) {
	for path, want := range map[string]bool{
		"headers.Authorization": true,
		"HEADERS":               true,
		"gitops.Token":          true,
		"gitops.Repo":           false,
		"urlHost":               false,
		"url":                   true,
	} {
		if got := redacted(path, []string{"headers", "gitops.token", "url"}); got != want {
			t.Errorf("redacted(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestChangeSkipsNoOps(t *testing.T) {
	a := Actor{Kind: ActorAPIKey, ID: "abcd1234"}
	it := &Item{Def: map[string]any{"interval": "60s"}}
	if _, ok := Change(a, KindEndpoint, "web", it, it); ok {
		t.Error("an unchanged put made an entry")
	}
	e, ok := Change(a, KindEndpoint, "web", nil, it)
	if !ok || e.Action != ActionCreate {
		t.Errorf("create = %+v, %v", e, ok)
	}
	e, ok = Change(a, KindEndpoint, "web", it, nil)
	if !ok || e.Action != ActionDelete || len(e.Changes) != 1 {
		t.Errorf("delete = %+v, %v", e, ok)
	}
}

func TestDiffZeroValues(t *testing.T) {
	got := Diff(map[string]any{"blocked": true, "max": float64(5)}, map[string]any{"blocked": false}, nil, nil, nil)
	if len(got) != 2 || string(got[0].New) != "false" || string(got[1].New) != "0" {
		t.Errorf("Diff = %+v, want blocked to false and max to 0", got)
	}
	if got := Diff(map[string]any{"paused": false}, map[string]any{}, nil, nil, nil); len(got) != 0 {
		t.Errorf("an omitted false changed: %+v", got)
	}
}

func TestScrubURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://example.com/health":        "https://example.com/health",
		"https://user:s3cret@example.com/x": "https://user:redacted@example.com/x",
		"https://example.com/x?api_key=abc": "https://example.com/x?api_key=redacted",
		"https://user@example.com/x":        "https://user@example.com/x",
		"socks5://proxy:pw@10.0.0.1:1080":   "socks5://proxy:redacted@10.0.0.1:1080",
	} {
		if got := scrubURL(in); got != want {
			t.Errorf("scrubURL(%q) = %q, want %q", in, got, want)
		}
	}
	it := &Item{Def: map[string]any{"url": "https://u:old@a.test", "client": map[string]any{"proxy": "http://p:pw@proxy.test"}}}
	scrubURLs(KindEndpoint, it)
	other := &Item{Def: map[string]any{"url": "https://u:new@a.test", "client": map[string]any{"proxy": "http://p:pw@proxy.test"}}}
	scrubURLs(KindEndpoint, other)
	got := Diff(it.Def, other.Def, it.Versions, other.Versions, nil)
	if len(got) != 1 || got[0].Field != "url" || !got[0].Redacted {
		t.Errorf("Diff = %+v, want a redacted change to url", got)
	}
}
