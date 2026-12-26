package gitops

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/ArnoldVanN/argus/apps/server/internal/config"
)

// Doc is argus's file in a repository. It holds only definitions. Items of a
// site name it with site, since the site may be defined in another file. In
// a site's repository they may omit it.
type Doc struct {
	Sites        []config.Site        `yaml:"sites,omitempty"`
	AlertTargets []config.AlertTarget `yaml:"alertTargets,omitempty"`
	Dashboards   []config.Dashboard   `yaml:"dashboards,omitempty"`
	Endpoints    []config.Endpoint    `yaml:"endpoints,omitempty"`
	Maintenance  []config.Maintenance `yaml:"maintenance,omitempty"`

	// The site whose repository the file is in, "" for the deployment's.
	site string
}

const header = "# Managed by argus's config editor. Changes are proposed as pull requests.\n"

// Decode parses the deployment repository's file. Only definitions are
// allowed.
func Decode(data []byte) (*Doc, error) {
	return DecodeSite(data, "")
}

// DecodeSite parses the file in site's repository, or the deployment's
// when site is "". A site's file only defines the site's items.
func DecodeSite(data []byte, site string) (*Doc, error) {
	doc := Doc{site: site}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
		if site != "" {
			return nil, fmt.Errorf("parse: %w (the file can only hold alertTargets, dashboards, endpoints and maintenance)", err)
		}
		return nil, fmt.Errorf("parse: %w (the file can only hold sites, alertTargets, dashboards, endpoints and maintenance)", err)
	}
	errs := doc.noFiles()
	if site != "" {
		errs = append(errs, doc.onlySite()...)
	} else {
		errs = append(errs, doc.repoTokens()...)
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return &doc, nil
}

// onlySite rejects what a site's repository can't define: sites, and items
// of other sites.
func (d *Doc) onlySite() []error {
	var errs []error
	if len(d.Sites) > 0 {
		errs = append(errs, fmt.Errorf("sites: the repository of site %s can't define sites. Define them in the config files or the deployment's repository", d.site))
	}
	check := func(kind config.Kind, key, site string) {
		if site != "" && site != d.site {
			errs = append(errs, fmt.Errorf("%s %s: site is %q, but the repository only holds site %s's items", kind, key, site, d.site))
		}
	}
	for _, x := range d.Dashboards {
		check(config.KindDashboard, x.Key, x.Site)
	}
	for _, x := range d.Endpoints {
		check(config.KindEndpoint, x.Key, x.Site)
	}
	for _, x := range d.Maintenance {
		check(config.KindMaintenance, x.Key, x.Site)
	}
	for _, x := range d.AlertTargets {
		check(config.KindAlertTarget, x.Key, x.Site)
	}
	return errs
}

// repoTokens requires a site repository's token to be a reference to a
// secret, so the deployment's repository never holds the token itself.
func (d *Doc) repoTokens() []error {
	var errs []error
	for _, s := range d.Sites {
		if g := s.GitOps; g != nil && !config.OneSecretRef(g.Token) {
			errs = append(errs, fmt.Errorf("site %s: gitops.token must be a ${secret:NAME} reference to one of the deployment's secrets", s.Key))
		}
	}
	return errs
}

// Expanded returns the file with the site filled in on every item, as argus's
// config files spell items of a site.
func (d *Doc) Expanded() ([]byte, error) {
	if d.site == "" {
		return nil, errors.New("only a site's file is expanded")
	}
	out := *d
	out.Dashboards = slices.Clone(d.Dashboards)
	for i := range out.Dashboards {
		out.Dashboards[i].Site = d.site
	}
	out.Endpoints = slices.Clone(d.Endpoints)
	for i := range out.Endpoints {
		out.Endpoints[i].Site = d.site
	}
	out.Maintenance = slices.Clone(d.Maintenance)
	for i := range out.Maintenance {
		out.Maintenance[i].Site = d.site
	}
	out.AlertTargets = slices.Clone(d.AlertTargets)
	for i := range out.AlertTargets {
		out.AlertTargets[i].Site = d.site
	}
	return yaml.Marshal(&out)
}

// noFiles rejects fields that name files on argus's disk. Argus would read
// them, and a commit to the repository could then publish any file argus can
// read, through a page's CSS for example. Those settings belong in the
// config files.
func (d *Doc) noFiles() []error {
	var errs []error
	css := func(where, file string) {
		if file != "" {
			errs = append(errs, fmt.Errorf("%s: customCssFile reads a file on argus's disk, so a repository file can't set it. Use customCss", where))
		}
	}
	tls := func(e config.Endpoint) {
		if t := e.Client; t != nil && t.TLS != nil {
			errs = append(errs, fmt.Errorf("endpoint %s: client.tls reads files on argus's disk, so a repository file can't set it. Define the endpoint in the config files", e.Key))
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

// Refs lists the refs of the definitions d holds, nested ones included, by
// kind. A site's ref is its key.
func (d *Doc) Refs() map[config.Kind][]string {
	out := map[config.Kind][]string{}
	add := func(k config.Kind, site, key string) {
		out[k] = append(out[k], config.Ref(cmp.Or(d.site, site), key))
	}
	for _, x := range d.Dashboards {
		add(config.KindDashboard, x.Site, x.Key)
	}
	for _, x := range d.Endpoints {
		add(config.KindEndpoint, x.Site, x.Key)
	}
	for _, x := range d.Maintenance {
		add(config.KindMaintenance, x.Site, x.Key)
	}
	for _, x := range d.AlertTargets {
		add(config.KindAlertTarget, x.Site, x.Key)
	}
	for _, s := range d.Sites {
		add(config.KindSite, "", s.Key)
		for _, x := range s.Endpoints {
			add(config.KindEndpoint, s.Key, x.Key)
		}
		for _, x := range s.Maintenance {
			add(config.KindMaintenance, s.Key, x.Key)
		}
		for _, x := range s.AlertTargets {
			add(config.KindAlertTarget, s.Key, x.Key)
		}
		for _, x := range s.DashboardEntries {
			if x.Def != nil {
				add(config.KindDashboard, s.Key, x.Def.Key)
			}
		}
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
		// A new key goes after the key next has before it, as argus orders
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
