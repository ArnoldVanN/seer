package config

import (
	"fmt"
	"maps"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
)

// GitOps names a repository argus pulls definitions from, and that the config
// editor proposes its changes to as a pull request. Argus owns one file in
// it, which holds only definitions. The deployment's repository, under gitops
// at the top level, can define sites, dashboards, endpoints, maintenance
// windows and alert targets. A site's repository, under gitops on the site,
// only defines the site's dashboards, endpoints, maintenance windows and
// alert targets.
type GitOps struct {
	// owner/name.
	Repo string `yaml:"repo"`
	// The file argus owns, relative to the repository root.
	Path string `yaml:"path"`
	// The branch argus pulls from, and that pull requests merge into.
	Branch string `yaml:"branch"`
	// The branch of argus's pull request. Every change is committed to it
	// until the pull request is merged or closed.
	PRBranch string `yaml:"prBranch"`
	// A GitHub-compatible REST API.
	APIURL string `yaml:"apiUrl"`
	// Needs read and write access to the repository's contents and pull
	// requests. A ${secret:NAME} reference resolves in the deployment's
	// secrets.
	Token string `yaml:"token"`
}

// SourceDeployment is the source key of the repository under gitops at the
// top level.
const SourceDeployment = "deployment"

// SiteSource is the source key of the repository under gitops on site.
func SiteSource(site string) string { return "site:" + site }

// SourceSite returns the site whose repository source is, or "" for the
// deployment's repository and for argus's config files.
func SourceSite(source string) string {
	site, _ := strings.CutPrefix(source, "site:")
	if site == source {
		return ""
	}
	return site
}

var repoPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// ApplyDefaults gives a site's repository the pull request branch
// argus/<site>, so it can share a repository with the deployment's.
func (g *GitOps) ApplyDefaults(site string) {
	if g == nil {
		return
	}
	if g.Branch == "" {
		g.Branch = "main"
	}
	if g.PRBranch == "" {
		g.PRBranch = "argus/editor"
		if site != "" {
			g.PRBranch = "argus/" + site
		}
	}
	if g.APIURL == "" {
		g.APIURL = "https://api.github.com"
	}
	g.APIURL = strings.TrimSuffix(g.APIURL, "/")
}

// Validate checks g after ApplyDefaults. where prefixes its errors.
func (g *GitOps) Validate(where string) []error {
	if g == nil {
		return nil
	}
	var errs []error
	if !repoPattern.MatchString(g.Repo) {
		errs = append(errs, fmt.Errorf("%s.repo: use owner/name", where))
	}
	if g.Path == "" || strings.HasPrefix(g.Path, "/") || path.Clean(g.Path) != g.Path {
		errs = append(errs, fmt.Errorf("%s.path: a file path relative to the repository root is required", where))
	}
	if ext := path.Ext(g.Path); ext != ".yaml" && ext != ".yml" {
		errs = append(errs, fmt.Errorf("%s.path: must end in .yaml or .yml", where))
	}
	if g.Token == "" {
		errs = append(errs, fmt.Errorf("%s.token is required", where))
	}
	if u, err := url.Parse(g.APIURL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		errs = append(errs, fmt.Errorf("%s.apiUrl: must be an http(s) URL", where))
	}
	if g.Branch == g.PRBranch {
		errs = append(errs, fmt.Errorf("%s.prBranch: must differ from branch %s", where, g.Branch))
	}
	return errs
}

// OneSecretRef reports whether s is a single ${secret:NAME} reference and
// nothing else.
func OneSecretRef(s string) bool {
	refs := SecretRefs(s)
	return len(refs) == 1 && SecretRef(refs[0]) == s
}

// Sources returns the repositories c pulls from, by source key.
func (c *Config) Sources() map[string]GitOps {
	out := map[string]GitOps{}
	if c.GitOps != nil {
		out[SourceDeployment] = *c.GitOps
	}
	for _, s := range c.Sites {
		if s.GitOps != nil {
			out[SiteSource(s.Key)] = *s.GitOps
		}
	}
	return out
}

// validateSources rejects two sources with the same file, or the same pull
// request branch, in one repository. Their pulls and pull requests would
// overwrite each other. It also rejects a source whose pull request branch
// another source reads.
func (c *Config) validateSources() []error {
	var errs []error
	files := map[string]string{}
	branches := map[string]string{}
	name := func(source string) string {
		if site := SourceSite(source); site != "" {
			return "sites." + site + ".gitops"
		}
		return "gitops"
	}
	sources := c.Sources()
	for _, k := range slices.Sorted(maps.Keys(sources)) {
		g := sources[k]
		repo := g.APIURL + " " + g.Repo
		if other, ok := files[repo+" "+g.Branch+" "+g.Path]; ok {
			errs = append(errs, fmt.Errorf("%s: %s in %s is also the file of %s", name(k), g.Path, g.Repo, name(other)))
		}
		files[repo+" "+g.Branch+" "+g.Path] = k
		if other, ok := branches[repo+" "+g.PRBranch]; ok {
			errs = append(errs, fmt.Errorf("%s.prBranch: %s in %s is also the pull request branch of %s", name(k), g.PRBranch, g.Repo, name(other)))
		}
		branches[repo+" "+g.PRBranch] = k
	}
	// Argus force-resets a pull request branch, which would discard the
	// commits of a source that reads it.
	for _, k := range slices.Sorted(maps.Keys(sources)) {
		g := sources[k]
		for _, o := range slices.Sorted(maps.Keys(sources)) {
			og := sources[o]
			if o != k && og.APIURL == g.APIURL && og.Repo == g.Repo && og.Branch == g.PRBranch {
				errs = append(errs, fmt.Errorf("%s.prBranch: %s in %s is the branch %s reads", name(k), g.PRBranch, g.Repo, name(o)))
			}
		}
	}
	return errs
}
