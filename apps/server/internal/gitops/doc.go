package gitops

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/ArnoldVanN/seer/apps/server/internal/config"
)

// Doc is seer's file in a repository. It holds only definitions. Items of a
// site name it with site, since the site may be defined in another file.
type Doc struct {
	Sites        []config.Site        `yaml:"sites,omitempty"`
	AlertTargets []config.AlertTarget `yaml:"alertTargets,omitempty"`
	Dashboards   []config.Dashboard   `yaml:"dashboards,omitempty"`
	Endpoints    []config.Endpoint    `yaml:"endpoints,omitempty"`
	Maintenance  []config.Maintenance `yaml:"maintenance,omitempty"`
}

const header = "# Managed by seer's config editor. Changes are proposed as pull requests.\n"

// Decode parses a repository file. Only definitions are allowed.
func Decode(data []byte) (*Doc, error) {
	var doc Doc
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse: %w (the file can only hold sites, alertTargets, dashboards, endpoints and maintenance)", err)
	}
	if errs := doc.noFiles(); len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return &doc, nil
}

// noFiles rejects fields that name files on seer's disk. Seer would read
// them, and a commit to the repository could then publish any file seer can
// read, through a page's CSS for example. Those settings belong in the
// config files.
func (d *Doc) noFiles() []error {
	var errs []error
	css := func(where, file string) {
		if file != "" {
			errs = append(errs, fmt.Errorf("%s: customCssFile reads a file on seer's disk, so a repository file can't set it. Use customCss", where))
		}
	}
	tls := func(e config.Endpoint) {
		if t := e.Client; t != nil && t.TLS != nil {
			errs = append(errs, fmt.Errorf("endpoint %s: client.tls reads files on seer's disk, so a repository file can't set it. Define the endpoint in the config files", e.Key))
		}
	}
	for _, x := range d.Dashboards {
		css("dashboard "+x.Key, x.CustomCSSFile)
	}
	for _, e := range d.Endpoints {
		tls(e)
	}
	for _, s := range d.Sites {
		css("site "+s.Key+": ui", s.UI.CustomCSSFile)
		for _, e := range s.DashboardEntries {
			if e.Def != nil {
				css("dashboard "+e.Def.Key, e.Def.CustomCSSFile)
			}
		}
		for _, e := range s.Endpoints {
			tls(e)
		}
	}
	return errs
}

// Encode writes d over prev, the file it was decoded from: values that
// didn't change keep their nodes in prev, with their comments and style, so
// a change only touches its own lines.
func (d *Doc) Encode(prev []byte) ([]byte, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(prev, &root); err != nil {
		return nil, err
	}
	if len(root.Content) == 0 || root.Content[0].Kind != yaml.MappingNode {
		return d.encodeNew()
	}
	var next yaml.Node
	if err := next.Encode(d); err != nil {
		return nil, err
	}
	if len(next.Content) == 0 {
		return []byte(header), nil
	}
	root.Content[0] = merge(root.Content[0], &next)
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(&root); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func (d *Doc) encodeNew() ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(header)
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(d); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(b.String()[len(header):]) == "{}" {
		return []byte(header), nil
	}
	return b.Bytes(), nil
}

// keys lists the definitions d holds, nested ones included, by kind.
func (d *Doc) keys() map[config.Kind][]string {
	out := map[config.Kind][]string{}
	add := func(k config.Kind, key string) { out[k] = append(out[k], key) }
	endpoints, maintenance, targets := d.Endpoints, d.Maintenance, d.AlertTargets
	for _, x := range d.Dashboards {
		add(config.KindDashboard, x.Key)
	}
	for _, s := range d.Sites {
		add(config.KindSite, s.Key)
		endpoints = append(endpoints, s.Endpoints...)
		maintenance = append(maintenance, s.Maintenance...)
		targets = append(targets, s.AlertTargets...)
		for _, x := range s.DashboardEntries {
			if x.Def != nil {
				add(config.KindDashboard, x.Def.Key)
			}
		}
	}
	for _, x := range endpoints {
		add(config.KindEndpoint, x.Key)
	}
	for _, x := range maintenance {
		add(config.KindMaintenance, x.Key)
	}
	for _, x := range targets {
		add(config.KindAlertTarget, x.Key)
	}
	return out
}

// merge returns next with the nodes of prev it doesn't change. Mapping keys
// keep prev's order, with new keys after them, and list items with a key
// match by it.
func merge(prev, next *yaml.Node) *yaml.Node {
	if same(prev, next) {
		return prev
	}
	switch {
	case prev.Kind == yaml.MappingNode && next.Kind == yaml.MappingNode:
		out := *prev
		out.Content = nil
		for i := 0; i+1 < len(prev.Content); i += 2 {
			if v := value(next, prev.Content[i].Value); v != nil {
				out.Content = append(out.Content, prev.Content[i], merge(prev.Content[i+1], v))
			}
		}
		// A new key goes after the key next has before it, as seer orders
		// fields.
		after := -2
		for i := 0; i+1 < len(next.Content); i += 2 {
			k := next.Content[i].Value
			if at := keyIndex(&out, k); at >= 0 {
				after = at
				continue
			}
			at := after + 2
			out.Content = slices.Insert(out.Content, at, next.Content[i], next.Content[i+1])
			after = at
		}
		return &out
	case prev.Kind == yaml.SequenceNode && next.Kind == yaml.SequenceNode && keyed(prev) && keyed(next):
		out := *prev
		out.Content = nil
		for _, n := range next.Content {
			k := value(n, "key").Value
			item := n
			for _, p := range prev.Content {
				if value(p, "key").Value == k {
					item = merge(p, n)
					break
				}
			}
			out.Content = append(out.Content, item)
		}
		return &out
	}
	return next
}

func keyIndex(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}
	return -1
}

func value(m *yaml.Node, key string) *yaml.Node {
	if m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// keyed reports whether every item of the list is a mapping with a key.
func keyed(s *yaml.Node) bool {
	for _, n := range s.Content {
		if k := value(n, "key"); k == nil || k.Kind != yaml.ScalarNode {
			return false
		}
	}
	return true
}

func same(a, b *yaml.Node) bool {
	var x, y any
	if a.Decode(&x) != nil || b.Decode(&y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

