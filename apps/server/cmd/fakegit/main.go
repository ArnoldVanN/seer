// Dev-time tool: a fake GitHub-compatible git host holding one repository in
// memory, for trying the config editor's git mode without a real repository.
// Its pages list argus's pull requests with their diffs, merge or close them,
// and edit files on main.
//
//	go run ./cmd/fakegit [-addr localhost:18099] [-repo dev/ops]
//
// Run with pnpm dev:gitops from the repository root, which also starts argus
// with dev/gitops.yaml. Everything is lost on exit.
package main

import (
	"embed"
	"flag"
	"fmt"
	"html/template"
	"log"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/ArnoldVanN/argus/apps/server/internal/gitops/gitopstest"
)

//go:embed pages.html
var pagesFS embed.FS

var pages = template.Must(template.ParseFS(pagesFS, "pages.html"))

const example = `# Managed by argus's config editor. Changes are proposed as pull requests.
endpoints:
  - key: git-example
    name: From the repository
    url: https://example.com
    conditions: ["[STATUS] == 200"]
`

func main() {
	addr := flag.String("addr", "localhost:18099", "listen address")
	name := flag.String("repo", "dev/ops", "owner/name of the repository")
	path := flag.String("path", "argus/editor.yaml", "argus's file, created on main with an example endpoint")
	flag.Parse()

	repo := gitopstest.NewRepo(*name, map[string]string{*path: example})
	base := "http://" + *addr
	repo.PullURL = base + "/pull/"

	mux := http.NewServeMux()
	mux.Handle("/repos/", repo.Handler())
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		render(w, "home", map[string]any{"Repo": repo.Name(), "PRs": repo.PRs(), "Files": repo.Paths("main")})
	})
	mux.HandleFunc("GET /pull/{n}", func(w http.ResponseWriter, req *http.Request) {
		n, _ := strconv.Atoi(req.PathValue("n"))
		pr, changes, err := repo.Changes(n)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		type file struct {
			Path  string
			Lines []line
		}
		var files []file
		for _, p := range slices.Sorted(maps.Keys(changes)) {
			files = append(files, file{p, diff(changes[p].Base(), changes[p].Head())})
		}
		render(w, "pull", map[string]any{"Repo": repo.Name(), "PR": pr, "Files": files})
	})
	mux.HandleFunc("POST /pull/{n}/{action}", func(w http.ResponseWriter, req *http.Request) {
		n, _ := strconv.Atoi(req.PathValue("n"))
		var err error
		switch req.PathValue("action") {
		case "merge":
			err = repo.MergePR(n)
		case "close":
			err = repo.ClosePR(n)
		default:
			err = fmt.Errorf("unknown action %q", req.PathValue("action"))
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		http.Redirect(w, req, fmt.Sprintf("/pull/%d", n), http.StatusSeeOther)
	})
	mux.HandleFunc("GET /edit", func(w http.ResponseWriter, req *http.Request) {
		p := req.URL.Query().Get("path")
		render(w, "edit", map[string]any{"Repo": repo.Name(), "Path": p, "Contents": repo.File("main", p)})
	})
	mux.HandleFunc("POST /edit", func(w http.ResponseWriter, req *http.Request) {
		p := strings.TrimPrefix(req.FormValue("path"), "/")
		if p == "" {
			http.Error(w, "path is required", http.StatusBadRequest)
			return
		}
		repo.Push("main", p, strings.ReplaceAll(req.FormValue("contents"), "\r\n", "\n"))
		http.Redirect(w, req, "/", http.StatusSeeOther)
	})

	log.Printf("fake git host for %s on %s", *name, base)
	log.Fatal(http.ListenAndServe(*addr, mux))
}

func render(w http.ResponseWriter, page string, data any) {
	if err := pages.ExecuteTemplate(w, page, data); err != nil {
		log.Print(err)
	}
}

type line struct {
	Op   string // "+", "-" or " "
	Text string
}

// diff compares a and b line by line through their longest common
// subsequence. Argus's file is small, so the quadratic table is fine.
func diff(a, b string) []line {
	x, y := split(a), split(b)
	lcs := make([][]int, len(x)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(y)+1)
	}
	for i := len(x) - 1; i >= 0; i-- {
		for j := len(y) - 1; j >= 0; j-- {
			if x[i] == y[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var out []line
	i, j := 0, 0
	for i < len(x) || j < len(y) {
		switch {
		case i < len(x) && j < len(y) && x[i] == y[j]:
			out = append(out, line{" ", x[i]})
			i++
			j++
		case j < len(y) && (i == len(x) || lcs[i][j+1] >= lcs[i+1][j]):
			out = append(out, line{"+", y[j]})
			j++
		default:
			out = append(out, line{"-", x[i]})
			i++
		}
	}
	return out
}

func split(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}
