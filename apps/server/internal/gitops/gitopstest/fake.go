// Package gitopstest is a fake GitHub-compatible API for one repository,
// with the calls the gitops package makes. The tests and cmd/fakegit use it.
package gitopstest

import (
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

type PR struct {
	Number     int
	Head, Base string
	Open       bool
	Merged     bool
}

type Repo struct {
	// The API's base URL, for gitops.apiUrl.
	URL string
	// Where pull request links point. Number is appended.
	PullURL string

	name     string
	mu       sync.Mutex
	owner    string
	commits  map[string]map[string][]byte // commit → path → contents
	branches map[string]string
	// The commit each branch was created or last reset from, which a merge
	// compares the branch against.
	forkedFrom map[string]string
	prs        []*PR
	n          int
}

// NewRepo holds owner/name with branch main holding files. Serve it with
// Handler.
func NewRepo(repo string, files map[string]string) *Repo {
	r := &Repo{
		name:       repo,
		PullURL:    "https://git.test/pull/",
		commits:    map[string]map[string][]byte{},
		branches:   map[string]string{},
		forkedFrom: map[string]string{},
	}
	r.owner, _, _ = strings.Cut(repo, "/")
	init := map[string][]byte{}
	for p, c := range files {
		init[p] = []byte(c)
	}
	r.branches["main"] = r.commit(init)
	return r
}

// New serves NewRepo(repo, files) until the test ends.
func New(t *testing.T, repo string, files map[string]string) *Repo {
	r := NewRepo(repo, files)
	srv := httptest.NewServer(r.Handler())
	t.Cleanup(srv.Close)
	r.URL = srv.URL
	return r
}

// Handler serves the API under /repos/owner/name.
func (r *Repo) Handler() http.Handler {
	return http.StripPrefix("/repos/"+r.name, http.HandlerFunc(r.serve))
}

func (r *Repo) Name() string { return r.name }

func (r *Repo) commit(files map[string][]byte) string {
	r.n++
	id := fmt.Sprintf("c%03d", r.n)
	r.commits[id] = files
	return id
}

// File returns path on branch, or "".
func (r *Repo) File(branch, path string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return string(r.commits[r.branches[branch]][path])
}

// Paths lists the files on branch.
func (r *Repo) Paths(branch string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Sorted(maps.Keys(r.commits[r.branches[branch]]))
}

// Push commits path on branch, as someone editing the repository would.
func (r *Repo) Push(branch, path, contents string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	files := clone(r.commits[r.branches[branch]])
	files[path] = []byte(contents)
	r.branches[branch] = r.commit(files)
}

// Remove commits the deletion of path on branch.
func (r *Repo) Remove(branch, path string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	files := clone(r.commits[r.branches[branch]])
	delete(files, path)
	r.branches[branch] = r.commit(files)
}

// Merge merges the open pull request and fails t without one.
func (r *Repo) Merge(t *testing.T) {
	open := r.Open()
	if len(open) == 0 {
		t.Fatal("no open pull request to merge")
	}
	if err := r.MergePR(open[0].Number); err != nil {
		t.Fatal(err)
	}
}

// MergePR applies the files the pull request changed to its base, as a
// merge without conflicts would, and closes it. A file changed on both
// sides takes the pull request's version.
func (r *Repo) MergePR(n int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	pr, err := r.openPR(n)
	if err != nil {
		return err
	}
	base := clone(r.commits[r.branches[pr.Base]])
	for path, change := range r.changes(pr) {
		if change.head == nil {
			delete(base, path)
		} else {
			base[path] = change.head
		}
	}
	r.branches[pr.Base] = r.commit(base)
	pr.Open, pr.Merged = false, true
	return nil
}

// ClosePR closes the pull request without merging it.
func (r *Repo) ClosePR(n int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	pr, err := r.openPR(n)
	if err != nil {
		return err
	}
	pr.Open = false
	return nil
}

func (r *Repo) openPR(n int) (*PR, error) {
	if n < 1 || n > len(r.prs) {
		return nil, fmt.Errorf("no pull request #%d", n)
	}
	pr := r.prs[n-1]
	if !pr.Open {
		return nil, errors.New("the pull request isn't open")
	}
	return pr, nil
}

// Change is a file a pull request changes. Base is nil for a new file, and
// head for a deleted one.
type Change struct{ base, head []byte }

func (c Change) Base() string { return string(c.base) }
func (c Change) Head() string { return string(c.head) }

// changes compares the head branch with the commit it was forked from.
func (r *Repo) changes(pr *PR) map[string]Change {
	from := r.commits[r.forkedFrom[pr.Head]]
	head := r.commits[r.branches[pr.Head]]
	out := map[string]Change{}
	for p, h := range head {
		if b, ok := from[p]; !ok || string(b) != string(h) {
			out[p] = Change{base: from[p], head: h}
		}
	}
	for p, b := range from {
		if _, ok := head[p]; !ok {
			out[p] = Change{base: b}
		}
	}
	return out
}

// Changes returns the files pull request n changes.
func (r *Repo) Changes(n int) (PR, map[string]Change, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if n < 1 || n > len(r.prs) {
		return PR{}, nil, fmt.Errorf("no pull request #%d", n)
	}
	pr := r.prs[n-1]
	return *pr, r.changes(pr), nil
}

// PRs returns every pull request, newest first.
func (r *Repo) PRs() []PR {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]PR, 0, len(r.prs))
	for i := len(r.prs) - 1; i >= 0; i-- {
		out = append(out, *r.prs[i])
	}
	return out
}

// Open returns the open pull requests.
func (r *Repo) Open() []PR {
	var out []PR
	for _, pr := range r.PRs() {
		if pr.Open {
			out = append(out, pr)
		}
	}
	return out
}

func clone(m map[string][]byte) map[string][]byte {
	out := make(map[string][]byte, len(m))
	maps.Copy(out, m)
	return out
}

func blobSHA(b []byte) string {
	s := sha1.Sum(b)
	return hex.EncodeToString(s[:])
}

func (r *Repo) pullJSON(pr *PR) map[string]any {
	return map[string]any{
		"number":   pr.Number,
		"html_url": fmt.Sprintf("%s%d", r.PullURL, pr.Number),
		"head":     map[string]string{"ref": pr.Head},
		"base":     map[string]string{"ref": pr.Base},
	}
}

func (r *Repo) serve(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	reply := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	notFound := func() { reply(http.StatusNotFound, map[string]string{"message": "Not Found"}) }
	var body map[string]any
	_ = json.NewDecoder(req.Body).Decode(&body)
	str := func(k string) string { s, _ := body[k].(string); return s }
	p := req.URL.Path
	switch {
	case req.Method == http.MethodGet && strings.HasPrefix(p, "/git/ref/heads/"):
		c, ok := r.branches[strings.TrimPrefix(p, "/git/ref/heads/")]
		if !ok {
			notFound()
			return
		}
		reply(http.StatusOK, map[string]any{"object": map[string]string{"sha": c}})
	case req.Method == http.MethodPost && p == "/git/refs":
		name := strings.TrimPrefix(str("ref"), "refs/heads/")
		if _, ok := r.branches[name]; ok {
			reply(http.StatusUnprocessableEntity, map[string]string{"message": "Reference already exists"})
			return
		}
		r.branches[name] = str("sha")
		r.forkedFrom[name] = str("sha")
		reply(http.StatusCreated, map[string]any{})
	case req.Method == http.MethodPatch && strings.HasPrefix(p, "/git/refs/heads/"):
		name := strings.TrimPrefix(p, "/git/refs/heads/")
		r.branches[name] = str("sha")
		r.forkedFrom[name] = str("sha")
		reply(http.StatusOK, map[string]any{})
	case strings.HasPrefix(p, "/contents/"):
		path := strings.TrimPrefix(p, "/contents/")
		if req.Method == http.MethodGet {
			ref := req.URL.Query().Get("ref")
			c, ok := r.branches[ref]
			if !ok {
				c = ref
			}
			data, ok := r.commits[c][path]
			if !ok {
				notFound()
				return
			}
			reply(http.StatusOK, map[string]string{"content": base64.StdEncoding.EncodeToString(data), "encoding": "base64", "sha": blobSHA(data)})
			return
		}
		branch := str("branch")
		files := clone(r.commits[r.branches[branch]])
		if cur, ok := files[path]; (ok && blobSHA(cur) != str("sha")) || (!ok && str("sha") != "") {
			reply(http.StatusConflict, map[string]string{"message": "sha does not match"})
			return
		}
		data, _ := base64.StdEncoding.DecodeString(str("content"))
		files[path] = data
		r.branches[branch] = r.commit(files)
		reply(http.StatusOK, map[string]any{})
	case req.Method == http.MethodGet && p == "/pulls":
		q := req.URL.Query()
		out := []map[string]any{}
		for _, pr := range r.prs {
			if pr.Open && r.owner+":"+pr.Head == q.Get("head") && pr.Base == q.Get("base") {
				out = append(out, r.pullJSON(pr))
			}
		}
		reply(http.StatusOK, out)
	case req.Method == http.MethodPost && p == "/pulls":
		pr := &PR{Number: len(r.prs) + 1, Head: str("head"), Base: str("base"), Open: true}
		r.prs = append(r.prs, pr)
		reply(http.StatusCreated, r.pullJSON(pr))
	default:
		notFound()
	}
}
