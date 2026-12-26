package config

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoadDirectory(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"00-base.yaml": `
storage: { dsn: "postgres://x" }
ui: { title: Status, footerLinks: [{ name: Privacy, url: "https://p" }] }
server: { corsOrigins: ["https://a"] }
`,
		"10-web.yml": `
ui: { description: Ours, footerLinks: [{ name: Imprint, url: "https://i" }] }
server: { corsOrigins: ["https://b"] }
endpoints:
  - { key: web, url: "https://web", conditions: ["[STATUS] == 200"] }
`,
		"20-db.yaml": `
endpoints:
  - { key: db, url: "tcp://db:5432", conditions: ["[CONNECTED] == true"] }
dashboards:
  - { key: all, sections: [{ endpoints: [web, db] }] }
`,
		"empty.yaml":        "# nothing yet\n",
		"notes.txt":         "not: config",
		".hidden.yaml":      "nope: true",
		"..data/argus.yaml": "nope: true",
	})
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := []string{c.Endpoints[0].Key, c.Endpoints[1].Key}; len(c.Endpoints) != 2 || got[0] != "web" || got[1] != "db" {
		t.Errorf("endpoints = %+v, want web then db", c.Endpoints)
	}
	if c.UI.Title != "Status" || c.UI.Description != "Ours" || len(c.UI.FooterLinks) != 2 {
		t.Errorf("ui not merged: %+v", c.UI)
	}
	if len(c.Server.CORSOrigins) != 2 {
		t.Errorf("corsOrigins = %v, want both files' origins", c.Server.CORSOrigins)
	}
	if c.DashboardByRef("all") == nil || c.Storage.DSN != "postgres://x" {
		t.Errorf("dashboards or storage lost: %+v %+v", c.Dashboards, c.Storage)
	}
	if !strings.Contains(string(c.Raw), "key: db") {
		t.Errorf("Raw should hold the merged config:\n%s", c.Raw)
	}
}

func TestLoadList(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"argus.yaml": `ui: { title: Main }`,
		"more/a.yaml": `
endpoints:
  - { key: a, url: "https://a", conditions: ["[STATUS] == 200"] }
`,
	})
	c, err := Load(filepath.Join(dir, "argus.yaml") + ", " + filepath.Join(dir, "more"))
	if err != nil {
		t.Fatal(err)
	}
	if c.UI.Title != "Main" || len(c.Endpoints) != 1 {
		t.Errorf("got title %q and %d endpoints", c.UI.Title, len(c.Endpoints))
	}
}

func TestLoadSingleFileUnchanged(t *testing.T) {
	dir := t.TempDir()
	content := "# keep me\nendpoints:\n  - { key: a, url: \"https://a\", conditions: [\"[STATUS] == 200\"] }\n"
	writeFiles(t, dir, map[string]string{"argus.yaml": content})
	c, err := Load(filepath.Join(dir, "argus.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(c.Raw) != content {
		t.Errorf("Raw = %q, want the file as written", c.Raw)
	}
}

func TestLoadErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		files map[string]string
		want  []string
	}{
		"conflicting setting": {
			files: map[string]string{"a.yaml": "ui: { title: A }", "b.yaml": "ui: { title: B }"},
			want:  []string{"ui.title", "a.yaml", "b.yaml"},
		},
		"list and map": {
			files: map[string]string{"a.yaml": "endpoints: []", "b.yaml": "endpoints: { key: x }"},
			want:  []string{"b.yaml"},
		},
		"unknown field names the file": {
			files: map[string]string{"a.yaml": "ui: { title: A }", "b.yaml": "\nui: { titel: B }"},
			want:  []string{"b.yaml", "line 2", "titel"},
		},
		"duplicate endpoint across files": {
			files: map[string]string{
				"a.yaml": `endpoints: [{ key: x, url: "https://a", conditions: ["[STATUS] == 200"] }]`,
				"b.yaml": `endpoints: [{ key: x, url: "https://b", conditions: ["[STATUS] == 200"] }]`,
			},
			want: []string{"duplicate key"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, tc.files)
			_, err := Load(dir)
			if err == nil {
				t.Fatal("expected an error")
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q should mention %q", err, w)
				}
			}
		})
	}
}

func TestLoadEmptyDirectory(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"readme.md": "hi"})
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "no .yaml") {
		t.Errorf("err = %v, want no .yaml files", err)
	}
	if _, err := Load(filepath.Join(dir, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("err = %v, want ErrNotExist so migrate can run without a config", err)
	}
}

func TestMergeKeepsAnchorsApart(t *testing.T) {
	c, err := ParseFiles(
		File{Name: "a.yaml", Data: []byte(`
ui: &ui { title: Shared }
sites:
  - { key: one, ui: *ui, dashboards: [d] }
dashboards: [{ key: d, sections: [{ endpoints: [a] }] }]
endpoints: [{ key: a, url: "https://a", conditions: ["[STATUS] == 200"] }]
`)},
		File{Name: "b.yaml", Data: []byte(`ui: { description: Top only }`)},
	)
	if err != nil {
		t.Fatal(err)
	}
	if c.UI.Description != "Top only" || c.Sites[0].OwnUI.Description != "" {
		t.Errorf("merging ui leaked into the site's aliased ui: top %+v, site %+v", c.UI, c.Sites[0].OwnUI)
	}
}

func TestSecretRefsSurviveExpansion(t *testing.T) {
	t.Setenv("ARGUS_TEST_HOST", "web.test")
	c, err := ParseFiles(
		File{Name: "a.yaml", Data: []byte("endpoints:\n  - { key: web, url: \"https://${ARGUS_TEST_HOST}/?k=${secret:KEY}\", conditions: [\"[STATUS] == 200\"] }\n")},
		File{Name: "repo", Repo: true, Data: []byte("endpoints:\n  - { key: api, url: \"https://${ARGUS_TEST_HOST}/\", conditions: [\"[STATUS] == 200\"] }\n")},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Endpoints[0].URL; got != "https://web.test/?k=${secret:KEY}" {
		t.Errorf("config file URL = %q", got)
	}
	if got := c.Endpoints[1].URL; got != "https://${ARGUS_TEST_HOST}/" {
		t.Errorf("repository URL = %q, want it unexpanded", got)
	}
}

func TestRepoKeepsImplicitSiteAndDashboard(t *testing.T) {
	c, err := ParseFiles(
		File{Name: "a.yaml", Data: []byte("endpoints:\n  - { key: web, url: \"https://web.test/\", conditions: [\"[STATUS] == 200\"] }\n")},
		File{Name: "repo", Repo: true, Data: []byte(`
dashboards:
  - { key: ops, title: Ops }
sites:
  - key: team
    hosts: [team.test]
    dashboards:
      - { key: team-board, title: Team }
`)},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Sites) != 2 || c.Sites[0].Key != "default" || !c.Sites[0].TopLevelDashboards || c.Sites[1].Key != "team" {
		t.Fatalf("sites = %+v, want the implicit site first, then team", c.Sites)
	}
	if got := c.Sites[0].Dashboards; !slices.Equal(got, []string{"default", "ops"}) {
		t.Errorf("implicit site dashboards = %v, want the ones no site owns", got)
	}
	if d := c.Dashboards[0]; d.Key != "default" || !d.TopLevelEndpoints {
		t.Errorf("first dashboard = %+v, want the implicit one", d)
	}
}

func TestRepoKeepsNoImplicitSiteWhenConfigHasSites(t *testing.T) {
	c, err := ParseFiles(
		File{Name: "a.yaml", Data: []byte("sites:\n  - { key: main, dashboards: [\"*\"] }\ndashboards:\n  - { key: main, title: Main }\n")},
		File{Name: "repo", Repo: true, Data: []byte("sites:\n  - { key: team, hosts: [team.test], dashboards: [main] }\n")},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Sites) != 2 || c.Sites[0].Key != "main" || len(c.Dashboards) != 1 {
		t.Errorf("sites = %+v, dashboards = %+v, want only what the files define", c.Sites, c.Dashboards)
	}
}

func TestURLSecretNeedsType(t *testing.T) {
	_, err := Parse([]byte("endpoints:\n  - { key: db, url: \"${secret:DB_URL}\", conditions: [\"[CONNECTED] == true\"] }\n"))
	if err == nil || !strings.Contains(err.Error(), "type is required") {
		t.Errorf("url that is a reference without type: %v", err)
	}
	if _, err := Parse([]byte("endpoints:\n  - { key: db, type: tcp, url: \"${secret:DB_URL}\", conditions: [\"[CONNECTED] == true\"] }\n")); err != nil {
		t.Errorf("with type: %v", err)
	}
}
