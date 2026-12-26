package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// File is one config file's name and contents.
type File struct {
	Name string
	Data []byte
	// A repository's file. Its writers mustn't read argus's environment, so
	// ${VAR} isn't expanded. The implicit site and dashboard the other files
	// get stay next to the sites and dashboards it adds.
	Repo bool
}

func (f File) expanded() []byte {
	if f.Repo {
		return f.Data
	}
	return []byte(expandEnv(string(f.Data)))
}

// Load reads, merges, expands, defaults and validates the config at path: a
// file, a directory whose *.yaml and *.yml files are read in name order, or a
// comma-separated list of either.
func Load(path string) (*Config, error) {
	names, err := configFiles(path)
	if err != nil {
		return nil, err
	}
	files := make([]File, len(names))
	for i, n := range names {
		b, err := os.ReadFile(n)
		if err != nil {
			return nil, err
		}
		files[i] = File{Name: n, Data: b}
	}
	return ParseFiles(files...)
}

func configFiles(spec string) ([]string, error) {
	var files []string
	for p := range strings.SplitSeq(spec, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		info, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			files = append(files, p)
			continue
		}
		entries, err := os.ReadDir(p)
		if err != nil {
			return nil, err
		}
		n := len(files)
		for _, e := range entries {
			name := e.Name()
			if ext := filepath.Ext(name); strings.HasPrefix(name, ".") || (ext != ".yaml" && ext != ".yml") {
				continue
			}
			full := filepath.Join(p, name)
			// Stat through symlinks: a Kubernetes ConfigMap mount's files are links.
			fi, err := os.Stat(full)
			if err != nil {
				return nil, err
			}
			if !fi.IsDir() {
				files = append(files, full)
			}
		}
		if len(files) == n {
			return nil, fmt.Errorf("%s: no .yaml or .yml files in the config directory", p)
		}
	}
	if len(files) == 0 {
		return nil, errors.New("no config file given")
	}
	return files, nil
}

// ParseFiles merges config files in order and parses the result. Mappings
// merge key by key and lists are concatenated, so files can each add
// endpoints, dashboards or sites. A setting given different values in two
// files is an error rather than an override.
func ParseFiles(files ...File) (*Config, error) { return ParseFilesOn(nil, files...) }

// ParseFilesOn is ParseFiles for files whose items can be on apiSites, the
// sites the admin API created, which only the database holds.
func ParseFilesOn(apiSites []string, files ...File) (*Config, error) {
	keep := implicit{apiSites: apiSites}
	if local := slices.DeleteFunc(slices.Clone(files), func(f File) bool { return f.Repo }); len(local) < len(files) && len(local) > 0 {
		own, err := ParseFiles(local...)
		if err != nil {
			return nil, err
		}
		keep.site, keep.dashboard = own.Sites[0].TopLevelDashboards, own.Dashboards[0].TopLevelEndpoints
	}
	var c *Config
	var err error
	if len(files) == 1 {
		c, err = parse(files[0].expanded(), keep)
	} else {
		var merged []byte
		if merged, err = mergeFiles(files); err == nil {
			c, err = parse(merged, keep)
		}
	}
	if err != nil {
		return nil, err
	}
	c.Files = files
	return c, nil
}

type doc struct {
	name string
	root *yaml.Node
}

func mergeFiles(files []File) ([]byte, error) {
	var docs []doc
	var root *yaml.Node
	for _, f := range files {
		expanded := f.expanded()
		// Each file must be valid on its own, so errors name the file and
		// line. What it references may live in another file, so validation
		// waits for the merge.
		var c Config
		dec := yaml.NewDecoder(bytes.NewReader(expanded))
		dec.KnownFields(true)
		if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("parse config: %s: %w", f.Name, err)
		}
		var n yaml.Node
		if err := yaml.Unmarshal(expanded, &n); err != nil {
			return nil, fmt.Errorf("parse config: %s: %w", f.Name, err)
		}
		if len(n.Content) == 0 || isNull(n.Content[0]) {
			continue
		}
		d := doc{f.Name, copyNode(n.Content[0])}
		if root == nil {
			root = copyNode(d.root)
		} else if err := mergeNode(root, d.root, nil, d.name, docs); err != nil {
			return nil, err
		}
		docs = append(docs, d)
	}
	if root == nil {
		return nil, nil
	}
	return yaml.Marshal(root)
}

// mergeNode merges src from file into dst. earlier are the files already
// merged, to name the one that set a conflicting value.
func mergeNode(dst, src *yaml.Node, path []string, file string, earlier []doc) error {
	switch {
	case isNull(src):
		return nil
	case isNull(dst):
		*dst = *src
		return nil
	case dst.Kind == yaml.MappingNode && src.Kind == yaml.MappingNode:
		for i := 0; i+1 < len(src.Content); i += 2 {
			k, v := src.Content[i], src.Content[i+1]
			if cur := mappingValue(dst, k.Value); cur != nil {
				if err := mergeNode(cur, v, append(path, k.Value), file, earlier); err != nil {
					return err
				}
				continue
			}
			dst.Content = append(dst.Content, k, v)
		}
		return nil
	case dst.Kind == yaml.SequenceNode && src.Kind == yaml.SequenceNode:
		dst.Content = append(dst.Content, src.Content...)
		return nil
	case dst.Kind == yaml.ScalarNode && src.Kind == yaml.ScalarNode && dst.Value == src.Value:
		return nil
	}
	where := strings.Join(path, ".")
	for _, d := range earlier {
		if lookup(d.root, path) != nil {
			return fmt.Errorf("config: %s is set in both %s and %s, set it in only one", where, d.name, file)
		}
	}
	return fmt.Errorf("config: %s is set in more than one file, last in %s", where, file)
}

func mappingValue(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func lookup(n *yaml.Node, path []string) *yaml.Node {
	for _, k := range path {
		if n.Kind != yaml.MappingNode {
			return nil
		}
		if n = mappingValue(n, k); n == nil {
			return nil
		}
	}
	if isNull(n) {
		return nil
	}
	return n
}

func isNull(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && n.Tag == "!!null"
}

// copyNode deep-copies n with aliases expanded, so merging into one part of
// a file never changes another part that shares its anchor.
func copyNode(n *yaml.Node) *yaml.Node {
	if n.Kind == yaml.AliasNode {
		return copyNode(n.Alias)
	}
	c := *n
	c.Anchor = ""
	c.Content = make([]*yaml.Node, len(n.Content))
	for i, child := range n.Content {
		c.Content[i] = copyNode(child)
	}
	return &c
}
