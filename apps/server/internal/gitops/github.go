package gitops

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ArnoldVanN/argus/apps/server/internal/netguard"
)

// github calls a GitHub-compatible REST API for one repository.
type github struct {
	api, repo string
	token     func(context.Context) (string, error)
	http      *http.Client
}

// PR is an open pull request.
type PR struct {
	Number int    `json:"number"`
	URL    string `json:"html_url"`
}

// errConflict is a write that lost to a concurrent change of the same
// branch or file.
var errConflict = errors.New("the branch changed during the write")

type apiError struct {
	status int
	msg    string
}

func (e *apiError) Error() string { return fmt.Sprintf("git host: %d %s", e.status, e.msg) }

func (g *github) do(ctx context.Context, method, path string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	token, err := g.token(ctx)
	if err != nil {
		return fmt.Errorf("token: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, method, g.api+"/repos/"+g.repo+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := g.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		var m struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(b, &m) != nil || m.Message == "" {
			m.Message = strings.TrimSpace(string(b))
		}
		return &apiError{res.StatusCode, m.Message}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func isStatus(err error, codes ...int) bool {
	var e *apiError
	if !errors.As(err, &e) {
		return false
	}
	for _, c := range codes {
		if e.status == c {
			return true
		}
	}
	return false
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}

// file returns a file's contents and blob SHA at ref, or found false.
func (g *github) file(ctx context.Context, ref, path string) (data []byte, sha string, found bool, err error) {
	var out struct {
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
		SHA      string `json:"sha"`
	}
	err = g.do(ctx, http.MethodGet, "/contents/"+escapePath(path)+"?ref="+url.QueryEscape(ref), nil, &out)
	if isStatus(err, http.StatusNotFound) {
		return nil, "", false, nil
	}
	if err != nil {
		return nil, "", false, err
	}
	if out.Encoding != "base64" {
		return nil, "", false, fmt.Errorf("git host: %s has encoding %q, want base64", path, out.Encoding)
	}
	data, err = base64.StdEncoding.DecodeString(strings.ReplaceAll(out.Content, "\n", ""))
	return data, out.SHA, true, err
}

// branch returns the commit SHA a branch points to, or found false.
func (g *github) branch(ctx context.Context, name string) (sha string, found bool, err error) {
	var out struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	err = g.do(ctx, http.MethodGet, "/git/ref/heads/"+escapePath(name), nil, &out)
	if isStatus(err, http.StatusNotFound) {
		return "", false, nil
	}
	return out.Object.SHA, err == nil, err
}

func (g *github) createBranch(ctx context.Context, name, sha string) error {
	err := g.do(ctx, http.MethodPost, "/git/refs", map[string]string{"ref": "refs/heads/" + name, "sha": sha}, nil)
	if isStatus(err, http.StatusUnprocessableEntity) {
		return errConflict
	}
	return err
}

// resetBranch points a branch at sha, dropping its own commits.
func (g *github) resetBranch(ctx context.Context, name, sha string) error {
	return g.do(ctx, http.MethodPatch, "/git/refs/heads/"+escapePath(name), map[string]any{"sha": sha, "force": true}, nil)
}

// putFile commits data to path on branch. sha is the blob being replaced,
// empty for a new file.
func (g *github) putFile(ctx context.Context, branch, path, message string, data []byte, sha string) error {
	body := map[string]string{
		"message": message,
		"content": base64.StdEncoding.EncodeToString(data),
		"branch":  branch,
	}
	if sha != "" {
		body["sha"] = sha
	}
	err := g.do(ctx, http.MethodPut, "/contents/"+escapePath(path), body, nil)
	if isStatus(err, http.StatusConflict, http.StatusUnprocessableEntity) {
		return errConflict
	}
	return err
}

// openPR returns the open pull request from head into base, or nil.
func (g *github) openPR(ctx context.Context, head, base string) (*PR, error) {
	owner, _, _ := strings.Cut(g.repo, "/")
	q := url.Values{"state": {"open"}, "head": {owner + ":" + head}, "base": {base}}
	var out []struct {
		PR
		Head struct {
			Ref string `json:"ref"`
		} `json:"head"`
		Base struct {
			Ref string `json:"ref"`
		} `json:"base"`
	}
	if err := g.do(ctx, http.MethodGet, "/pulls?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	// Some GitHub-compatible hosts ignore the head filter.
	for _, p := range out {
		if p.Head.Ref == head && p.Base.Ref == base {
			return &p.PR, nil
		}
	}
	return nil, nil
}

func (g *github) createPR(ctx context.Context, head, base, title, body string) (*PR, error) {
	var out PR
	err := g.do(ctx, http.MethodPost, "/pulls", map[string]string{"head": head, "base": base, "title": title, "body": body}, &out)
	return &out, err
}

func newGitHub(api, repo string, guard *netguard.Guard, token func(context.Context) (string, error)) *github {
	c := &http.Client{Timeout: 15 * time.Second, Transport: guard.Transport()}
	return &github{api: api, repo: repo, token: token, http: c}
}
