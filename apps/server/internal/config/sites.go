package config

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Site is a status page on its own hostnames, with its own branding and set
// of dashboards. One deployment can serve several. Its items' keys are its
// own, and argus's config files can share an item between sites by naming it
// as site/key. An endpoint shown on two sites is still checked once.
type Site struct {
	Key   string   `yaml:"key,omitempty"`
	Hosts []string `yaml:"hosts,omitempty"`
	// Overrides the top-level ui field by field. customCss is appended to the
	// top-level CSS rather than replacing it.
	UI UI `yaml:"ui,omitempty"`
	// The site's dashboards, in tab order: definitions owned by this site, or
	// refs of dashboards defined elsewhere ("*" for every dashboard). Public
	// ones are on the site's root, private ones under the private path prefix.
	DashboardEntries []SiteDashboard `yaml:"dashboards,omitempty"`
	// Endpoints owned by this site. Their alerts and metrics name it.
	Endpoints []Endpoint `yaml:"endpoints,omitempty"`
	// Maintenance windows owned by this site.
	Maintenance []Maintenance `yaml:"maintenance,omitempty"`
	// Alert targets only this site's endpoints may use.
	AlertTargets []AlertTarget `yaml:"alertTargets,omitempty"`

	// Canonical refs of the dashboards, in order.
	Dashboards []string `yaml:"-"`
	// Set by dashboards: ["*"]. Config sync stores the site that way, so it
	// also lists dashboards created through the API.
	AllDashboards bool `yaml:"-"`
	// Set on the implicit site of a config without sites. It also lists
	// top-level dashboards created through the API, after the config's.
	TopLevelDashboards bool `yaml:"-"`
	// The site's own UI overrides, before the top-level ui is merged in, with
	// customCssFile read into CustomCSS. Config sync stores these and the
	// merge happens when a site is read from the DB.
	OwnUI UI `yaml:"-"`
	// Private sites need sign-in for everything, public dashboards included,
	// e.g. an admin view of every site's dashboards on one internal host.
	Private bool `yaml:"private,omitempty"`
	// Private sites only: groups that may use the site. Empty means any
	// signed-in user. Dashboards' own allowedGroups still apply.
	AllowedGroups []string `yaml:"allowedGroups,omitempty"`
	// The site's hosts serve only what visitors see: no private dashboards,
	// sign-in, config editor or user management. For a site whose private
	// dashboards are shown elsewhere through AdminStatusService, such as
	// a hosted page. Not with private.
	PublicOnly bool `yaml:"publicOnly,omitempty"`
	// The site's repository, which defines more of its dashboards,
	// endpoints, maintenance windows and alert targets. The config editor
	// proposes changes to the site's items there.
	GitOps *GitOps `yaml:"gitops,omitempty"`
	// How visitors may subscribe to the site's incidents and their updates.
	Subscribers Subscribers `yaml:"subscribers,omitempty"`
}

// Subscribers enables the ways visitors subscribe to a site's incident
// updates. The Atom and RSS feeds need no setting.
type Subscribers struct {
	// Visitors subscribe with their email address, and confirm it from the
	// email argus sends them. Needs smtp.
	Email bool `yaml:"email,omitempty" json:"email,omitempty"`
	// The most confirmed email subscribers the site takes. At the limit,
	// argus refuses new subscriptions and confirmations, and emails incident
	// updates to the earliest confirmed subscribers up to the limit. 0 is no
	// limit.
	Max int `yaml:"max,omitempty" json:"max,omitempty"`
}

// Stored is the setting as the site's row stores it: JSON, or nothing when
// it enables nothing.
func (s Subscribers) Stored() ([]byte, error) {
	if s == (Subscribers{}) {
		return nil, nil
	}
	return json.Marshal(s)
}

// ValidateSubscribers checks the subscribers setting of a site, named field
// in errors. hasURL reports whether the links in its emails have a base: the
// site's first host, or server.publicUrl.
func ValidateSubscribers(field string, s Subscribers, private, hasURL bool, smtp *SMTP) []error {
	var errs []error
	if s.Max < 0 {
		errs = append(errs, fmt.Errorf("%s.max can't be negative", field))
	}
	if !s.Email {
		return errs
	}
	if private {
		errs = append(errs, fmt.Errorf("%s: a private site can't have subscribers", field))
	}
	if smtp == nil {
		errs = append(errs, fmt.Errorf("%s.email needs smtp", field))
	}
	if !hasURL {
		errs = append(errs, fmt.Errorf("%s.email needs the site's hosts or server.publicUrl, for the links in its emails", field))
	}
	return errs
}

// SiteDashboard is a site's dashboards entry: a key, or a full definition.
type SiteDashboard struct {
	Key string
	Def *Dashboard
}

func (s SiteDashboard) MarshalYAML() (any, error) {
	if s.Def != nil {
		return s.Def, nil
	}
	return s.Key, nil
}

func (s *SiteDashboard) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		s.Key = n.Value
		return nil
	}
	// Node.Decode doesn't reject unknown fields, so decode through a
	// strict decoder like the rest of the file.
	raw, err := yaml.Marshal(n)
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var d Dashboard
	if err := dec.Decode(&d); err != nil {
		return fmt.Errorf("line %d: %w", n.Line, err)
	}
	s.Def = &d
	return nil
}

// flattenSites moves site-owned endpoints, dashboards, maintenance windows
// and alert targets into the top-level lists, marked with their site, so the
// rest of argus sees one list of each. Top-level dashboards that name a site
// are added to its dashboards, after the ones nested under it. It runs before
// defaults and validation.
func (c *Config) flattenSites() []error {
	var errs []error
	nest := func(where, site, own string) string {
		if own != "" && own != site {
			errs = append(errs, fmt.Errorf("%s: site is %q, but it's nested under site %s", where, own, site))
		}
		return site
	}
	for i := range c.Sites {
		s := &c.Sites[i]
		for _, e := range s.Endpoints {
			e.Site = nest(fmt.Sprintf("sites.%s endpoint %q", s.Key, e.Key), s.Key, e.Site)
			c.Endpoints = append(c.Endpoints, e)
		}
		s.Endpoints = nil
		for _, m := range s.Maintenance {
			m.Site = nest(fmt.Sprintf("sites.%s maintenance %q", s.Key, m.Key), s.Key, m.Site)
			c.Maintenance = append(c.Maintenance, m)
		}
		s.Maintenance = nil
		for _, t := range s.AlertTargets {
			t.Site = nest(fmt.Sprintf("sites.%s alertTarget %q", s.Key, t.Key), s.Key, t.Site)
			c.AlertTargets = append(c.AlertTargets, t)
		}
		s.AlertTargets = nil
		s.Dashboards = nil
		for _, entry := range s.DashboardEntries {
			if entry.Def == nil {
				s.Dashboards = append(s.Dashboards, entry.Key)
				continue
			}
			d := *entry.Def
			d.Site = nest(fmt.Sprintf("sites.%s dashboard %q", s.Key, d.Key), s.Key, d.Site)
			c.Dashboards = append(c.Dashboards, d)
			s.Dashboards = append(s.Dashboards, d.Key)
		}
	}
	for _, d := range c.Dashboards {
		if s := c.SiteByKey(d.Site); s != nil && !slices.Contains(s.Dashboards, d.Key) {
			s.Dashboards = append(s.Dashboards, d.Key)
		}
	}
	return errs
}

// where names an endpoint or dashboard in error messages by where it's
// defined, since site-owned ones sit at the end of the flattened lists.
func where(kind string, i int, key, site string) string {
	if site != "" {
		return fmt.Sprintf("sites.%s %s %q", site, kind, key)
	}
	return fmt.Sprintf("%s[%d] (%s)", kind, i, key)
}

func (d *Dashboard) where(i int) string   { return where("dashboards", i, d.Key, d.Site) }
func (e *Endpoint) where(i int) string    { return where("endpoints", i, e.Key, e.Site) }
func (t *AlertTarget) where(i int) string { return where("alertTargets", i, t.Key, t.Site) }

func (c *Config) SiteByKey(key string) *Site {
	for i := range c.Sites {
		if c.Sites[i].Key == key {
			return &c.Sites[i]
		}
	}
	return nil
}

// NormalizeHost lowercases a hostname and drops any port.
func NormalizeHost(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if host, _, err := net.SplitHostPort(h); err == nil {
		return host
	}
	return h
}

var hostnamePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)

// ValidHost reports whether h is a hostname or IP address, with an optional
// port. NormalizeHost alone would turn a pasted URL like
// https://status.example.com into the host "https".
func ValidHost(h string) bool {
	h = strings.ToLower(strings.TrimSpace(h))
	if host, port, err := net.SplitHostPort(h); err == nil {
		if _, err := strconv.ParseUint(port, 10, 16); err != nil {
			return false
		}
		h = host
	}
	return net.ParseIP(h) != nil || hostnamePattern.MatchString(h)
}

// applySiteDefaults runs after dashboard defaults. Without sites, everything
// is one implicit site on every hostname, using the top-level ui. With
// keepImplicit, that site stays first and lists the dashboards no site owns.
func (c *Config) applySiteDefaults(keepImplicit bool) {
	all := make([]string, len(c.Dashboards))
	var top []string
	for i, d := range c.Dashboards {
		all[i] = Ref(d.Site, d.Key)
		if d.Site == "" {
			top = append(top, d.Key)
		}
	}
	if len(c.Sites) == 0 || keepImplicit {
		c.Sites = append([]Site{{Key: "default", Dashboards: top, TopLevelDashboards: true, Subscribers: c.Subscribers}}, c.Sites...)
	}
	for i := range c.Sites {
		s := &c.Sites[i]
		if len(s.DashboardEntries) == 1 && s.DashboardEntries[0].Key == "*" {
			s.Dashboards = all
			s.AllDashboards = true
		}
		for j, h := range s.Hosts {
			s.Hosts[j] = NormalizeHost(h)
		}
		s.OwnUI = s.UI
		s.UI = mergeUI(c.UI, s.UI)
		s.GitOps.ApplyDefaults(s.Key)
	}
}

// MergeUI layers a site's own UI over the top-level one, field by field. Each
// side's CustomCSS must already be resolved; the site's is appended.
func MergeUI(base, over UI) UI {
	ui := mergeUI(base, over)
	ui.CustomCSS = strings.TrimSpace(base.CustomCSS + "\n" + over.CustomCSS)
	ui.CustomCSSFile = ""
	return ui
}

func mergeUI(base, over UI) UI {
	pick := func(b, o string) string {
		if o != "" {
			return o
		}
		return b
	}
	footerLinks := base.FooterLinks
	if len(over.FooterLinks) > 0 {
		footerLinks = over.FooterLinks
	}
	return UI{
		Title:         pick(base.Title, over.Title),
		Description:   pick(base.Description, over.Description),
		Logo:          pick(base.Logo, over.Logo),
		LogoDark:      pick(base.LogoDark, over.LogoDark),
		HomeURL:       pick(base.HomeURL, over.HomeURL),
		Favicon:       pick(base.Favicon, over.Favicon),
		Footer:        pick(base.Footer, over.Footer),
		FooterLinks:   footerLinks,
		HidePoweredBy: cmp.Or(over.HidePoweredBy, base.HidePoweredBy),
		// Resolved into CustomCSS by loadSiteCSS.
		CustomCSS:     over.CustomCSS,
		CustomCSSFile: over.CustomCSSFile,
	}
}

// loadSiteCSS gives each site the top-level CSS followed by its own, and
// each dashboard its own, reading customCssFile references.
func (c *Config) loadSiteCSS() error {
	base, err := readCSS(c.UI, "ui")
	if err != nil {
		return err
	}
	c.UI.CustomCSS = base
	for i := range c.Sites {
		s := &c.Sites[i]
		own, err := readCSS(s.UI, fmt.Sprintf("sites[%d].ui", i))
		if err != nil {
			return err
		}
		s.UI.CustomCSS = strings.TrimSpace(base + "\n" + own)
		s.OwnUI.CustomCSS, s.OwnUI.CustomCSSFile = strings.TrimSpace(own), ""
	}
	for i := range c.Dashboards {
		d := &c.Dashboards[i]
		css, err := readCSS(UI{CustomCSS: d.CustomCSS, CustomCSSFile: d.CustomCSSFile}, d.where(i))
		if err != nil {
			return err
		}
		d.CustomCSS = strings.TrimSpace(css)
	}
	return nil
}

func readCSS(ui UI, where string) (string, error) {
	css := ui.CustomCSS
	if ui.CustomCSSFile != "" {
		b, err := os.ReadFile(ui.CustomCSSFile)
		if err != nil {
			return "", fmt.Errorf("%s.customCssFile: %w", where, err)
		}
		css += "\n" + string(b)
	}
	return css, nil
}

func (c *Config) validateSites(apiSites []string) []error {
	var errs []error
	keys := map[string]bool{}
	hosts := map[string]string{}
	onSite := map[string]bool{}
	for i, s := range c.Sites {
		where := fmt.Sprintf("sites[%d] (%s)", i, s.Key)
		if !keyPattern.MatchString(s.Key) {
			errs = append(errs, fmt.Errorf("%s: key must match %s", where, keyPattern))
		}
		if keys[s.Key] {
			errs = append(errs, fmt.Errorf("%s: duplicate key", where))
		}
		keys[s.Key] = true
		// Every site but the first needs hosts: it's how requests reach it.
		if i > 0 && len(s.Hosts) == 0 {
			errs = append(errs, fmt.Errorf("%s: hosts is required (only the first site catches unknown hosts)", where))
		}
		for _, h := range s.Hosts {
			if other, ok := hosts[h]; ok {
				errs = append(errs, fmt.Errorf("%s: host %q is also on site %s", where, h, other))
			}
			hosts[h] = s.Key
		}
		for _, e := range s.DashboardEntries {
			if e.Def == nil && e.Key == "*" && len(s.DashboardEntries) > 1 {
				errs = append(errs, fmt.Errorf(`%s: "*" can't be combined with other dashboards`, where))
			}
		}
		// Inherited links were already checked at the top level.
		if !slices.Equal(s.UI.FooterLinks, c.UI.FooterLinks) {
			errs = append(errs, ValidateLinks(where+": ui.footerLinks", s.UI.FooterLinks)...)
		}
		if len(s.AllowedGroups) > 0 && !s.Private {
			errs = append(errs, fmt.Errorf("%s: allowedGroups needs private: true", where))
		}
		if s.PublicOnly && s.Private {
			errs = append(errs, fmt.Errorf("%s: publicOnly and private can't both be set", where))
		}
		// The first site serves unknown hosts, localhost included, so sign-in
		// and the config editor stay reachable there.
		if i == 0 && s.PublicOnly {
			errs = append(errs, fmt.Errorf("%s: publicOnly isn't allowed on the first site, which serves unknown hosts", where))
		}
		errs = append(errs, s.GitOps.Validate(fmt.Sprintf("sites.%s.gitops", s.Key))...)
		field := where + ": subscribers"
		if s.TopLevelDashboards {
			// The implicit site, which takes the top-level setting.
			field = "subscribers"
		}
		errs = append(errs, ValidateSubscribers(field, s.Subscribers, s.Private, len(s.Hosts) > 0 || c.Server.PublicURL != "", c.SMTP)...)
		// resolveRefs checked these.
		for _, d := range s.Dashboards {
			onSite[d] = true
		}
	}
	unknown := func(kind string, i int, key, site string) {
		if site != "" && !keys[site] && !slices.Contains(apiSites, site) {
			errs = append(errs, fmt.Errorf("%s: unknown site %q", where(kind, i, key, ""), site))
		}
	}
	for i, e := range c.Endpoints {
		unknown("endpoints", i, e.Key, e.Site)
	}
	for i, d := range c.Dashboards {
		unknown("dashboards", i, d.Key, d.Site)
	}
	for i, m := range c.Maintenance {
		unknown("maintenance", i, m.Key, m.Site)
	}
	for i, t := range c.AlertTargets {
		unknown("alertTargets", i, t.Key, t.Site)
	}
	for _, d := range c.Dashboards {
		// A dashboard of a site from the admin API is on that site.
		if !onSite[Ref(d.Site, d.Key)] && !slices.Contains(apiSites, d.Site) {
			errs = append(errs, fmt.Errorf("dashboard %q isn't on any site", Ref(d.Site, d.Key)))
		}
	}
	return errs
}
