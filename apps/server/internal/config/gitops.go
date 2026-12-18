package config

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// GitOps names a repository seer pulls definitions from, and that the config
// editor proposes its changes to as a pull request. Seer owns one file in
// it, which holds only definitions: sites, dashboards, endpoints, maintenance
// windows and alert targets.
type GitOps struct {
	// owner/name.
	Repo string `yaml:"repo"`
	// The file seer owns, relative to the repository root.
	Path string `yaml:"path"`
	// The branch seer pulls from, and that pull requests merge into.
	Branch string `yaml:"branch"`
	// The branch of seer's pull request. Every change is committed to it
	// until the pull request is merged or closed.
	PRBranch string `yaml:"prBranch"`
	// A GitHub-compatible REST API.
	APIURL string `yaml:"apiUrl"`
	// Needs read and write access to the repository's contents and pull
	// requests.
	Token string `yaml:"token"`
}

var repoPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

func (g *GitOps) applyDefaults() {
	if g == nil {
		return
	}
	if g.Branch == "" {
		g.Branch = "main"
	}
	if g.PRBranch == "" {
		g.PRBranch = "seer/editor"
	}
	if g.APIURL == "" {
		g.APIURL = "https://api.github.com"
	}
	g.APIURL = strings.TrimSuffix(g.APIURL, "/")
}

func (g *GitOps) validate() []error {
	if g == nil {
		return nil
	}
	var errs []error
	if !repoPattern.MatchString(g.Repo) {
		errs = append(errs, errors.New("gitops.repo: use owner/name"))
	}
	if g.Path == "" || strings.HasPrefix(g.Path, "/") || path.Clean(g.Path) != g.Path {
		errs = append(errs, errors.New("gitops.path: a file path relative to the repository root is required"))
	}
	if ext := path.Ext(g.Path); ext != ".yaml" && ext != ".yml" {
		errs = append(errs, errors.New("gitops.path: must end in .yaml or .yml"))
	}
	if g.Token == "" {
		errs = append(errs, errors.New("gitops.token is required"))
	}
	if u, err := url.Parse(g.APIURL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		errs = append(errs, errors.New("gitops.apiUrl: must be an http(s) URL"))
	}
	if g.Branch == g.PRBranch {
		errs = append(errs, fmt.Errorf("gitops.prBranch: must differ from branch %s", g.Branch))
	}
	return errs
}
