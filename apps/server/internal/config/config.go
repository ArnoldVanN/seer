// Package config loads argus's YAML config, from one file or several merged
// into one. ${VAR} references are expanded from the environment before
// parsing, so secrets can stay out of the files. ${secret:NAME} references
// stay, for the secrets store to resolve when the value is used.
package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/mail"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/http/httpguts"
	"gopkg.in/yaml.v3"

	"github.com/ArnoldVanN/argus/apps/server/internal/netguard"
)

type Config struct {
	Storage Storage `yaml:"storage,omitempty"`
	Server  Server  `yaml:"server,omitempty"`
	UI      UI      `yaml:"ui,omitempty"`
	// The mail server email alert targets and email subscribers are sent
	// through.
	SMTP *SMTP `yaml:"smtp,omitempty"`
	// How visitors of the implicit site of a config without sites may
	// subscribe to its incidents. Each site in sites has its own.
	Subscribers  Subscribers   `yaml:"subscribers,omitempty"`
	AlertTargets []AlertTarget `yaml:"alertTargets,omitempty"`
	Sites        []Site        `yaml:"sites,omitempty"`
	Dashboards   []Dashboard   `yaml:"dashboards,omitempty"`
	Endpoints    []Endpoint    `yaml:"endpoints,omitempty"`
	// Planned windows during which endpoints don't count downtime or alert.
	Maintenance []Maintenance `yaml:"maintenance,omitempty"`
	GitOps      *GitOps       `yaml:"gitops,omitempty"`

	// The files the config was parsed from, before env expansion.
	Files []File `yaml:"-"`
	// Where definitions from somewhere other than Files come from, by
	// OriginKey. Config sync stores it with each row.
	Origin map[string]string `yaml:"-"`

	// Hash of the definitions config sync writes to the DB.
	Hash string `yaml:"-"`
	// Raw is the expanded file contents, or the merged files, served to the
	// UI as needed.
	Raw []byte `yaml:"-"`

	dashboardIndex map[string]*Dashboard
}

type Storage struct {
	Type      string    `yaml:"type,omitempty"`
	DSN       string    `yaml:"dsn,omitempty"`
	Retention Retention `yaml:"retention,omitempty"`
}

// Retention is how long each tier is kept. Zero means forever.
type Retention struct {
	Raw      Duration `yaml:"raw,omitempty"`
	Rollup5m Duration `yaml:"rollup5m,omitempty"`
	Rollup1h Duration `yaml:"rollup1h,omitempty"`
	Rollup1d Duration `yaml:"rollup1d,omitempty"`
	// Audit log entries.
	Audit Duration `yaml:"audit,omitempty"`
}

type Server struct {
	PublicPort  int `yaml:"publicPort,omitempty"`
	PrivatePort int `yaml:"privatePort,omitempty"`
	OpsPort     int `yaml:"opsPort,omitempty"`
	// Origins allowed to call the public port from a browser. Empty allows any,
	// which is fine since the public port only serves public data.
	CORSOrigins []string `yaml:"corsOrigins,omitempty"`
	// Shared HS256 secret the web app signs private-port tokens with.
	InternalJWTSecret string `yaml:"internalJwtSecret,omitempty"`
	// Bearer tokens for the admin API on the private port. ARGUS_ADMIN_API_KEY
	// adds one more. Empty disables the admin API.
	AdminAPIKeys []string `yaml:"adminApiKeys,omitempty"`
	Network      Network  `yaml:"network,omitempty"`
	// The status page's URL, such as https://status.example.com. Emails to
	// subscribers link to https://<first host> of their site, or to this URL
	// on a site without hosts.
	PublicURL string `yaml:"publicUrl,omitempty"`
	// How long a web sign-in lasts. A session keeps the groups the user had
	// at sign-in, so this also bounds how long a group change takes to apply.
	SessionTTL Duration `yaml:"sessionTtl,omitempty"`
}

// Network limits the addresses definitions from outside the config files
// make argus connect to: those from the admin API, the config editor and
// GitOps repositories. The config files' are the operator's, and connect
// anywhere.
type Network struct {
	// Refuses connections to loopback, private, link-local and other
	// internal addresses, and the admin API and GitOps repositories can't
	// set client.proxy, client.dnsResolver or client.tls. For a deployment
	// whose admin API serves people who don't run its network.
	Restricted bool `yaml:"restricted,omitempty"`
	// Ranges connections may use anyway, such as a VPN range.
	AllowCIDRs []string `yaml:"allowCIDRs,omitempty"`
	// More ranges to refuse, such as the cluster's pod and service ranges.
	DenyCIDRs []string `yaml:"denyCIDRs,omitempty"`
}

// Guard returns what restricted mode allows, or nil when it's disabled.
func (n Network) Guard() (*netguard.Guard, error) {
	if !n.Restricted {
		return nil, nil
	}
	return netguard.New(n.AllowCIDRs, n.DenyCIDRs)
}

// RestrictedClient returns the client options of c that restricted mode
// refuses outside the config files: a proxy, which connects to the target
// in the check's place, a nameserver, which can answer for internal names,
// and TLS files on argus's disk.
func RestrictedClient(c *ClientOptions) []string {
	if c == nil {
		return nil
	}
	var fields []string
	if c.Proxy != "" {
		fields = append(fields, "client.proxy")
	}
	if c.DNSResolver != "" {
		fields = append(fields, "client.dnsResolver")
	}
	if c.TLS != nil {
		fields = append(fields, "client.tls")
	}
	return fields
}

type UI struct {
	Title       string `yaml:"title,omitempty" json:"title,omitempty"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	// Logo URL. Empty uses the Argus logo; "none" hides it.
	Logo string `yaml:"logo,omitempty" json:"logo,omitempty"`
	// Dark-mode logo URL. Empty uses Logo.
	LogoDark string `yaml:"logoDark,omitempty" json:"logoDark,omitempty"`
	// Where the logo links to, e.g. the main site. Empty links to the status page.
	HomeURL       string `yaml:"homeUrl,omitempty" json:"homeUrl,omitempty"`
	Favicon       string `yaml:"favicon,omitempty" json:"favicon,omitempty"`
	CustomCSS     string `yaml:"customCss,omitempty" json:"customCss,omitempty"`
	CustomCSSFile string `yaml:"customCssFile,omitempty" json:"-"`
	// Footer text and links, shown above the "Powered by Argus" credit.
	Footer      string `yaml:"footer,omitempty" json:"footer,omitempty"`
	FooterLinks []Link `yaml:"footerLinks,omitempty" json:"footerLinks,omitempty"`
	// Pointer so a site can turn the credit back on.
	HidePoweredBy *bool `yaml:"hidePoweredBy,omitempty" json:"hidePoweredBy,omitempty"`
}

type SMTP struct {
	Host string `yaml:"host,omitempty"`
	// 465 uses implicit TLS. Any other port upgrades with STARTTLS, which
	// must be offered unless the host is local or AllowPlaintext is set.
	Port           int    `yaml:"port,omitempty"`
	Username       string `yaml:"username,omitempty"`
	Password       string `yaml:"password,omitempty"`
	From           string `yaml:"from,omitempty"`
	AllowPlaintext bool   `yaml:"allowPlaintext,omitempty"`
}

// AlertTarget is a named place to send alerts. Top-level targets are global,
// and any endpoint's alerts can name them. A site's targets are only for
// that site's endpoints.
type AlertTarget struct {
	Key  string `yaml:"key,omitempty" json:"key"`
	Type string `yaml:"type,omitempty" json:"type"`
	// Webhook URL, or a Slack or Discord incoming webhook URL.
	URL     string            `yaml:"url,omitempty" json:"url,omitempty"`
	Method  string            `yaml:"method,omitempty" json:"method,omitempty"`
	Headers map[string]string `yaml:"headers,omitempty" json:"headers,omitempty"`
	// Email recipients, sent to through the smtp server.
	To []string `yaml:"to,omitempty" json:"to,omitempty"`

	// Key of the site that owns it, empty for none. Set by nesting it under
	// the site, or with site on a top-level definition, so another file can
	// add to a site.
	Site string `yaml:"site,omitempty" json:"-"`
}

// TargetTypes are the types an alert target can have.
var TargetTypes = []string{"webhook", "slack", "discord", "email"}

// UsableFrom reports whether an endpoint of the given site, empty at the top
// level, may send alerts to t.
func (t AlertTarget) UsableFrom(site string) bool { return t.Site == "" || t.Site == site }

// Validate checks a target on its own. Email targets need smtp to send
// through.
func (t AlertTarget) Validate(where string, smtp *SMTP) []error {
	var errs []error
	if !ValidKey(t.Key) {
		errs = append(errs, fmt.Errorf("%s: key must match %s", where, keyPattern))
	}
	switch t.Type {
	case "webhook", "slack", "discord":
		// A secret's value is only known when the alert is sent.
		if u, err := url.Parse(t.URL); !HasSecretRef(t.URL) && (err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "") {
			errs = append(errs, fmt.Errorf("%s: url must be an http(s) URL", where))
		}
		if len(t.To) > 0 {
			errs = append(errs, fmt.Errorf("%s: to is for email targets", where))
		}
	case "email":
		if smtp == nil {
			errs = append(errs, fmt.Errorf("%s: email targets need smtp in the config file to send through", where))
		}
		if len(t.To) == 0 {
			errs = append(errs, fmt.Errorf("%s: to is required", where))
		}
		for _, addr := range t.To {
			if _, err := mail.ParseAddress(addr); err != nil {
				errs = append(errs, fmt.Errorf("%s: %q: %w", where, addr, err))
			}
		}
		if t.URL != "" {
			errs = append(errs, fmt.Errorf("%s: url is for webhook, slack and discord targets", where))
		}
	default:
		errs = append(errs, fmt.Errorf("%s: type must be one of %s", where, strings.Join(TargetTypes, ", ")))
	}
	if t.Type != "webhook" && (t.Method != "" || len(t.Headers) > 0) {
		errs = append(errs, fmt.Errorf("%s: method and headers are for webhook targets", where))
	}
	if t.Method != "" && !validToken(t.Method) {
		errs = append(errs, fmt.Errorf("%s: method %q is not an HTTP method", where, t.Method))
	}
	for _, k := range slices.Sorted(maps.Keys(t.Headers)) {
		switch v := t.Headers[k]; {
		case !httpguts.ValidHeaderFieldName(k):
			errs = append(errs, fmt.Errorf("%s: %q is not a valid header name", where, k))
		case v == "":
			errs = append(errs, fmt.Errorf("%s: header %s needs a value", where, k))
		case !httpguts.ValidHeaderFieldValue(v):
			errs = append(errs, fmt.Errorf("%s: header %s has a character a header value can't hold", where, k))
		}
	}
	return errs
}

func validToken(s string) bool {
	for _, r := range s {
		if !httpguts.IsTokenRune(r) {
			return false
		}
	}
	return s != ""
}

type Link struct {
	Name string `yaml:"name,omitempty" json:"name"`
	URL  string `yaml:"url,omitempty" json:"url"`
}

// Section is a titled part of a dashboard: its endpoints, in order.
type Section struct {
	Title     string   `yaml:"title,omitempty" json:"title,omitempty"`
	Endpoints []string `yaml:"endpoints,omitempty" json:"endpoints"`
}

type Dashboard struct {
	Key           string    `yaml:"key,omitempty" json:"key"`
	Title         string    `yaml:"title,omitempty" json:"title"`
	Description   string    `yaml:"description,omitempty" json:"description,omitempty"`
	Visibility    string    `yaml:"visibility,omitempty" json:"visibility"`
	Sections      []Section `yaml:"sections,omitempty" json:"sections"`
	AllowedGroups []string  `yaml:"allowedGroups,omitempty" json:"allowedGroups"`
	// History range shown when the URL doesn't pick one: 24h, 7d, 30d, 90d or 1y.
	DefaultRange string `yaml:"defaultRange,omitempty" json:"defaultRange,omitempty"`
	// CSS for this dashboard's page, after the site's.
	CustomCSS     string `yaml:"customCss,omitempty" json:"customCss,omitempty"`
	CustomCSSFile string `yaml:"customCssFile,omitempty" json:"customCssFile,omitempty"`
	// Left out of the dashboard list, so it gets no tab and is never the
	// home page. Its page and its endpoints' badges still work.
	Unlisted bool `yaml:"unlisted,omitempty" json:"unlisted,omitempty"`

	// Key of the site that owns it, empty for none. Set by nesting it under
	// the site, or with site on a top-level definition, so another file can
	// add to a site.
	Site string `yaml:"site,omitempty" json:"-"`
	// Set on the dashboard made for a config without dashboards. It shows
	// every enabled top-level endpoint, by name, instead of sections.
	TopLevelEndpoints bool `yaml:"-" json:"topLevelEndpoints,omitempty"`
}

// DashboardByRef returns the dashboard with the canonical ref, or nil.
func (c *Config) DashboardByRef(ref string) *Dashboard { return c.dashboardIndex[ref] }

type Endpoint struct {
	Key  string `yaml:"key,omitempty" json:"key"`
	Name string `yaml:"name,omitempty" json:"name"`
	// Shown under the name on dashboards and on the endpoint's page.
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	Links       []Link `yaml:"links,omitempty" json:"links,omitempty"`
	// http, tcp, dns, icmp, ssh, tls, starttls, websocket, grpc or push.
	// Inferred from URL when empty, or push when there's a token and no URL.
	Type     string   `yaml:"type,omitempty" json:"type"`
	URL      string   `yaml:"url,omitempty" json:"url"`
	Interval Duration `yaml:"interval,omitempty" json:"interval"`
	Timeout  Duration `yaml:"timeout,omitempty" json:"timeout"`
	Enabled  *bool    `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	// Stops checks but keeps it on dashboards and badges as paused.
	Paused bool `yaml:"paused,omitempty" json:"paused,omitempty"`

	Method  string            `yaml:"method,omitempty" json:"method,omitempty"`
	Headers map[string]string `yaml:"headers,omitempty" json:"headers,omitempty"`
	Body    string            `yaml:"body,omitempty" json:"body,omitempty"`
	// Skip TLS verification for self-signed internal services.
	Insecure bool `yaml:"insecure,omitempty" json:"insecure,omitempty"`

	DNS *DNSQuery `yaml:"dns,omitempty" json:"dns,omitempty"`

	Client *ClientOptions `yaml:"client,omitempty" json:"client,omitempty"`

	// Push endpoints only. Token authenticates pings; Interval is how often
	// one is expected, and Grace how late it may be before the endpoint
	// counts as failed.
	Token string   `yaml:"token,omitempty" json:"token,omitempty"`
	Grace Duration `yaml:"grace,omitempty" json:"grace,omitempty"`

	Conditions []string `yaml:"conditions,omitempty" json:"conditions"`

	// Consecutive results needed to flip the status.
	FailureThreshold int `yaml:"failureThreshold,omitempty" json:"failureThreshold"`
	SuccessThreshold int `yaml:"successThreshold,omitempty" json:"successThreshold"`

	Alerts []Alert `yaml:"alerts,omitempty" json:"alerts,omitempty"`

	// Key of the site that owns it, empty for none. Set by nesting it under
	// the site, or with site on a top-level definition, so another file can
	// add to a site.
	Site string `yaml:"site,omitempty" json:"-"`
}

type DNSQuery struct {
	Name string `yaml:"name,omitempty" json:"name"`
	Type string `yaml:"type,omitempty" json:"type"`
}

type Alert struct {
	// Key of the alert target to send to.
	Target           string `yaml:"target,omitempty" json:"target"`
	FailureThreshold int    `yaml:"failureThreshold,omitempty" json:"failureThreshold"`
	SuccessThreshold int    `yaml:"successThreshold,omitempty" json:"successThreshold"`
	SendOnResolved   *bool  `yaml:"sendOnResolved,omitempty" json:"sendOnResolved,omitempty"`
	Description      string `yaml:"description,omitempty" json:"description,omitempty"`
}

func (e Endpoint) IsEnabled() bool { return e.Enabled == nil || *e.Enabled }

func (a Alert) ResolvedEnabled() bool { return a.SendOnResolved == nil || *a.SendOnResolved }

// Duration accepts Go duration strings ("30s") plus d, w and y suffixes
// ("14d", "2y") for retention periods. A year is 365 days.
type Duration time.Duration

func (d Duration) D() time.Duration { return time.Duration(d) }

func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	v, err := ParseDuration(n.Value)
	if err != nil {
		return fmt.Errorf("line %d: %w", n.Line, err)
	}
	*d = Duration(v)
	return nil
}

func (d Duration) MarshalYAML() (any, error) { return formatDuration(time.Duration(d)), nil }

func (d Duration) MarshalJSON() ([]byte, error) {
	return []byte(`"` + time.Duration(d).String() + `"`), nil
}

func (d *Duration) UnmarshalJSON(b []byte) error {
	v, err := ParseDuration(strings.Trim(string(b), `"`))
	*d = Duration(v)
	return err
}

var longUnits = map[string]time.Duration{
	"d": 24 * time.Hour,
	"w": 7 * 24 * time.Hour,
	"y": 365 * 24 * time.Hour,
}

func ParseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "0" {
		return 0, nil
	}
	for suffix, unit := range longUnits {
		if n, ok := strings.CutSuffix(s, suffix); ok {
			if v, err := strconv.Atoi(n); err == nil {
				return time.Duration(v) * unit, nil
			}
		}
	}
	return time.ParseDuration(s)
}

var keyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// Ranges are the history ranges the UI offers.
var Ranges = []string{"24h", "7d", "30d", "90d", "1y"}

// Parse parses one config file's contents.
func Parse(raw []byte) (*Config, error) { return ParseFiles(File{Data: raw}) }

// implicit is what the config files get implicitly and keep when a
// repository's file adds sites or dashboards, as they do when the editor
// adds some.
type implicit struct {
	site, dashboard bool
	apiSites        []string
}

// parse takes the config after env expansion and any merge.
func parse(expanded []byte, keep implicit) (*Config, error) {
	var c Config
	dec := yaml.NewDecoder(bytes.NewReader(expanded))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	c.Raw = expanded

	if errs := c.flattenSites(); len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	c.applyDefaults(keep)
	if err := c.validate(keep.apiSites); err != nil {
		return nil, err
	}
	if err := c.loadSiteCSS(); err != nil {
		return nil, err
	}

	c.dashboardIndex = make(map[string]*Dashboard, len(c.Dashboards))
	for i := range c.Dashboards {
		c.dashboardIndex[Ref(c.Dashboards[i].Site, c.Dashboards[i].Key)] = &c.Dashboards[i]
	}

	h, err := c.definitionHash()
	if err != nil {
		return nil, err
	}
	c.Hash = h
	return &c, nil
}

func (c *Config) applyDefaults(keep implicit) {
	if c.Storage.Type == "" {
		c.Storage.Type = "postgres"
	}
	c.GitOps.ApplyDefaults("")
	if m := c.SMTP; m != nil && m.Port == 0 {
		m.Port = 587
	}
	if c.Storage.DSN == "" {
		c.Storage.DSN = os.Getenv("ARGUS_DB_DSN")
	}
	r := &c.Storage.Retention
	if r.Raw == 0 {
		r.Raw = Duration(14 * 24 * time.Hour)
	}
	if r.Rollup5m == 0 {
		r.Rollup5m = Duration(90 * 24 * time.Hour)
	}
	if r.Rollup1h == 0 {
		r.Rollup1h = Duration(2 * 365 * 24 * time.Hour)
	}
	// Rollup1d stays 0: kept forever.
	if r.Audit == 0 {
		r.Audit = Duration(365 * 24 * time.Hour)
	}

	// Env overrides the file, so the same config runs next to other local
	// services or on remapped ports.
	envPort(&c.Server.PublicPort, "ARGUS_PUBLIC_PORT")
	envPort(&c.Server.PrivatePort, "ARGUS_PRIVATE_PORT")
	envPort(&c.Server.OpsPort, "ARGUS_OPS_PORT")
	if c.Server.PublicPort == 0 {
		c.Server.PublicPort = 8080
	}
	if c.Server.PrivatePort == 0 {
		c.Server.PrivatePort = 8081
	}
	if c.Server.OpsPort == 0 {
		c.Server.OpsPort = 9090
	}
	if c.Server.InternalJWTSecret == "" {
		c.Server.InternalJWTSecret = os.Getenv("ARGUS_INTERNAL_JWT_SECRET")
	}
	if c.Server.SessionTTL <= 0 {
		c.Server.SessionTTL = Duration(8 * time.Hour)
	}
	if k := os.Getenv("ARGUS_ADMIN_API_KEY"); k != "" {
		c.Server.AdminAPIKeys = append(c.Server.AdminAPIKeys, k)
	}

	if c.UI.Title == "" {
		c.UI.Title = "Status"
	}

	for i := range c.Endpoints {
		c.Endpoints[i].ApplyDefaults()
	}

	// With no dashboards configured, every top-level endpoint goes on one
	// public page, which is what a Gatus user would expect. That includes
	// endpoints made in the editor later, so it lists none by key.
	if len(c.Dashboards) == 0 || keep.dashboard {
		c.Dashboards = append([]Dashboard{{Key: "default", Title: c.UI.Title, Visibility: "public", TopLevelEndpoints: true}}, c.Dashboards...)
	}
	for i := range c.Dashboards {
		c.Dashboards[i].ApplyDefaults()
	}
	c.applySiteDefaults(keep.site)
}

// ApplyDefaults fills in what an endpoint's definition may leave out.
func (e *Endpoint) ApplyDefaults() {
	if e.Name == "" {
		e.Name = e.Key
	}
	// A URL that starts with a reference hides its scheme until the check
	// runs, so its type has to be set. Validate reports it.
	if e.Type == "" && !strings.HasPrefix(e.URL, "${secret:") {
		if e.URL == "" && e.Token != "" {
			e.Type = "push"
		} else {
			e.Type = inferType(e.URL)
		}
	}
	if e.Interval == 0 {
		e.Interval = Duration(60 * time.Second)
	}
	if e.Timeout == 0 {
		e.Timeout = Duration(10 * time.Second)
	}
	if e.Type == "push" && e.Grace == 0 {
		e.Grace = Duration(min(e.Interval.D()/2, 5*time.Minute))
	}
	if e.Method == "" && e.Type == "http" {
		e.Method = "GET"
	}
	if e.FailureThreshold == 0 {
		e.FailureThreshold = 1
	}
	if e.SuccessThreshold == 0 {
		e.SuccessThreshold = 1
	}
	for j := range e.Alerts {
		a := &e.Alerts[j]
		if a.FailureThreshold == 0 {
			a.FailureThreshold = 3
		}
		if a.SuccessThreshold == 0 {
			a.SuccessThreshold = 2
		}
	}
}

// ApplyDefaults fills in what a dashboard's definition may leave out.
func (d *Dashboard) ApplyDefaults() {
	if d.Title == "" {
		d.Title = d.Key
	}
	if d.Visibility == "" {
		d.Visibility = "public"
	}
	if d.DefaultRange == "" {
		d.DefaultRange = "90d"
	}
}

func envPort(dst *int, key string) {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil && v > 0 {
		*dst = v
	}
}

func inferType(url string) string {
	switch {
	case strings.HasPrefix(url, "tcp://"):
		return "tcp"
	case strings.HasPrefix(url, "icmp://"):
		return "icmp"
	case strings.HasPrefix(url, "dns://"):
		return "dns"
	case strings.HasPrefix(url, "ssh://"):
		return "ssh"
	case strings.HasPrefix(url, "tls://"):
		return "tls"
	case strings.HasPrefix(url, "starttls://"):
		return "starttls"
	case strings.HasPrefix(url, "ws://"), strings.HasPrefix(url, "wss://"):
		return "websocket"
	case strings.HasPrefix(url, "grpc://"), strings.HasPrefix(url, "grpcs://"):
		return "grpc"
	default:
		return "http"
	}
}

func (c *Config) validate(apiSites []string) error {
	var errs []error
	if c.Storage.Type != "postgres" {
		errs = append(errs, fmt.Errorf("storage.type %q is not supported (only postgres)", c.Storage.Type))
	}
	keys := map[string]bool{}
	for i, e := range c.Endpoints {
		where := e.where(i)
		if keys[Ref(e.Site, e.Key)] {
			errs = append(errs, fmt.Errorf("%s: duplicate key", where))
		}
		keys[Ref(e.Site, e.Key)] = true
		errs = append(errs, e.Validate(where)...)
	}
	for i, k := range c.Server.AdminAPIKeys {
		if len(k) < MinAdminKey {
			errs = append(errs, fmt.Errorf("server.adminApiKeys[%d]: shorter than %d characters; generate one with `openssl rand -hex 32`", i, MinAdminKey))
		}
	}
	if _, err := c.Server.Network.Guard(); err != nil {
		errs = append(errs, fmt.Errorf("server.network: %w", err))
	}
	errs = append(errs, ValidateLinks("ui.footerLinks", c.UI.FooterLinks)...)
	if u := c.Server.PublicURL; u != "" && !absoluteHTTP(u) {
		errs = append(errs, fmt.Errorf("server.publicUrl %q must be an http or https URL", u))
	}
	errs = append(errs, c.SMTP.validate()...)
	errs = append(errs, c.GitOps.Validate("gitops")...)
	errs = append(errs, c.validateSources()...)
	errs = append(errs, c.validateTargets()...)

	dkeys := map[string]bool{}
	for i, d := range c.Dashboards {
		where := d.where(i)
		if dkeys[Ref(d.Site, d.Key)] {
			errs = append(errs, fmt.Errorf("%s: duplicate key", where))
		}
		dkeys[Ref(d.Site, d.Key)] = true
		errs = append(errs, d.Validate(where)...)
	}
	mkeys := map[string]bool{}
	for i, m := range c.Maintenance {
		where := m.where(i)
		if mkeys[Ref(m.Site, m.Key)] {
			errs = append(errs, fmt.Errorf("%s: duplicate key", where))
		}
		mkeys[Ref(m.Site, m.Key)] = true
		errs = append(errs, m.Validate(where)...)
	}
	errs = append(errs, c.reserved()...)
	errs = append(errs, c.resolveRefs()...)
	errs = append(errs, c.validateSites(apiSites)...)
	return errors.Join(errs...)
}

// ValidKey reports whether k can key an endpoint, dashboard or site.
func ValidKey(k string) bool { return keyPattern.MatchString(k) }

// Validate checks an endpoint on its own, after ApplyDefaults. Whether its
// alert targets exist is checked by the caller.
func (e Endpoint) Validate(where string) []error {
	var errs []error
	if !ValidKey(e.Key) {
		errs = append(errs, fmt.Errorf("%s: key must match %s", where, keyPattern))
	}
	if e.Type == "push" {
		errs = append(errs, e.validatePush(where)...)
	} else {
		if e.URL == "" {
			errs = append(errs, fmt.Errorf("%s: url is required", where))
		}
		if len(e.Conditions) == 0 {
			errs = append(errs, fmt.Errorf("%s: at least one condition is required", where))
		}
		if e.Token != "" {
			errs = append(errs, fmt.Errorf("%s: token is only for push endpoints", where))
		}
	}
	switch e.Type {
	case "http", "tcp", "icmp", "push", "ssh":
	case "tls", "starttls", "websocket", "grpc":
		if HasSecretRef(e.URL) {
			// A secret's value is only known when the check runs.
			break
		}
		errs = append(errs, e.validateURL(where)...)
	case "dns":
		if e.DNS == nil || e.DNS.Name == "" {
			errs = append(errs, fmt.Errorf("%s: dns.name is required for dns endpoints", where))
		}
	case "":
		errs = append(errs, fmt.Errorf("%s: type is required when the url starts with a ${secret:NAME} reference", where))
	default:
		errs = append(errs, fmt.Errorf("%s: unknown type %q", where, e.Type))
	}
	if e.Interval.D() < time.Second {
		errs = append(errs, fmt.Errorf("%s: interval must be at least 1s", where))
	}
	errs = append(errs, e.Client.validate(where, e.Type)...)
	for _, a := range e.Alerts {
		switch {
		case a.Target == "":
			errs = append(errs, fmt.Errorf("%s: alert target is required", where))
		case !ValidRef(a.Target):
			errs = append(errs, fmt.Errorf("%s: invalid alert target %q", where, a.Target))
		}
	}
	errs = append(errs, ValidateLinks(where+": links", e.Links)...)
	return errs
}

func (e Endpoint) validateURL(where string) []error {
	var errs []error
	switch e.Type {
	case "tls", "starttls":
		if u, err := url.Parse(e.URL); err != nil || u.Port() == "" {
			errs = append(errs, fmt.Errorf("%s: %s endpoints need a url with a port, like %s://host:465", where, e.Type, e.Type))
		}
	case "websocket":
		if !strings.HasPrefix(e.URL, "ws://") && !strings.HasPrefix(e.URL, "wss://") {
			errs = append(errs, fmt.Errorf("%s: websocket endpoints need a ws:// or wss:// url", where))
		}
	case "grpc":
		if u, err := url.Parse(e.URL); err != nil || (u.Scheme != "grpc" && u.Scheme != "grpcs") || u.Port() == "" {
			errs = append(errs, fmt.Errorf("%s: grpc endpoints need a grpc:// or grpcs:// url with a port", where))
		}
	}
	return errs
}

// Validate checks a dashboard on its own, after ApplyDefaults. What it
// references is checked by the caller.
func (d Dashboard) Validate(where string) []error {
	var errs []error
	if !ValidKey(d.Key) {
		errs = append(errs, fmt.Errorf("%s: key must match %s", where, keyPattern))
	}
	if d.Visibility != "public" && d.Visibility != "private" {
		errs = append(errs, fmt.Errorf("%s: visibility must be public or private", where))
	}
	if !slices.Contains(Ranges, d.DefaultRange) {
		errs = append(errs, fmt.Errorf("%s: defaultRange must be one of %s", where, strings.Join(Ranges, ", ")))
	}
	seen := map[string]bool{}
	for i, sec := range d.Sections {
		if len(sec.Endpoints) == 0 {
			errs = append(errs, fmt.Errorf("%s: sections[%d]: endpoints is required", where, i))
		}
		for _, k := range sec.Endpoints {
			if seen[k] {
				errs = append(errs, fmt.Errorf("%s: sections[%d]: endpoint %q is already on the dashboard", where, i, k))
			}
			seen[k] = true
		}
	}
	return errs
}

// Kind is a type of definition.
type Kind string

const (
	KindSite        Kind = "site"
	KindDashboard   Kind = "dashboard"
	KindEndpoint    Kind = "endpoint"
	KindMaintenance Kind = "maintenance window"
	KindAlertTarget Kind = "alert target"
)

// OriginKey keys Config.Origin by the definition's kind and canonical ref.
func OriginKey(kind Kind, ref string) string { return string(kind) + ":" + ref }

// SetOrigin sets Origin and updates Hash, since config sync stores it.
func (c *Config) SetOrigin(o map[string]string) error {
	c.Origin = o
	h, err := c.definitionHash()
	c.Hash = h
	return err
}

// OriginOf returns where the definition comes from, empty for Files.
func (c *Config) OriginOf(kind Kind, ref string) string { return c.Origin[OriginKey(kind, ref)] }

// MinAdminKey keeps admin API keys out of guessing range.
const MinAdminKey = 32

// MinPushToken keeps push tokens out of guessing range.
const MinPushToken = 16

func (e Endpoint) validatePush(where string) []error {
	var errs []error
	// A secret token is checked when a ping is verified.
	if len(e.Token) < MinPushToken && !HasSecretRef(e.Token) {
		errs = append(errs, fmt.Errorf("%s: push endpoints need a token of at least %d characters; generate one with `openssl rand -hex 16`", where, MinPushToken))
	}
	if e.URL != "" {
		errs = append(errs, fmt.Errorf("%s: push endpoints have no url. They're pinged at /push/%s", where, Ref(e.Site, e.Key)))
	}
	if len(e.Conditions) > 0 {
		errs = append(errs, fmt.Errorf("%s: push endpoints have no conditions; a ping reports up or down itself", where))
	}
	if e.Grace < 0 {
		errs = append(errs, fmt.Errorf("%s: grace must not be negative", where))
	}
	return errs
}

func (m *SMTP) validate() []error {
	if m == nil {
		return nil
	}
	var errs []error
	if m.Host == "" || m.From == "" {
		errs = append(errs, errors.New("smtp: host and from are required"))
	}
	if _, err := mail.ParseAddress(m.From); m.From != "" && err != nil {
		errs = append(errs, fmt.Errorf("smtp: from %q: %w", m.From, err))
	}
	return errs
}

// validateTargets checks the alert targets. resolveRefs checks the targets
// endpoints' alerts name.
func (c *Config) validateTargets() []error {
	var errs []error
	targets := map[string]bool{}
	for i, t := range c.AlertTargets {
		where := t.where(i)
		if targets[Ref(t.Site, t.Key)] {
			errs = append(errs, fmt.Errorf("%s: duplicate key", where))
		}
		targets[Ref(t.Site, t.Key)] = true
		errs = append(errs, t.Validate(where, c.SMTP)...)
	}
	return errs
}

// ValidateLinks checks footer or endpoint links.
func ValidateLinks(where string, links []Link) []error {
	var errs []error
	for i, l := range links {
		if l.Name == "" || l.URL == "" {
			errs = append(errs, fmt.Errorf("%s[%d]: name and url are required", where, i))
		}
	}
	return errs
}

// absoluteHTTP reports whether u is an http or https URL with a host.
func absoluteHTTP(u string) bool {
	p, err := url.Parse(u)
	return err == nil && (p.Scheme == "http" || p.Scheme == "https") && p.Host != ""
}

// definitionHash covers only what config sync writes to the DB, so changing a
// port or UI title doesn't count as a new endpoint config.
func (c *Config) definitionHash() (string, error) {
	type owned[T any] struct {
		Site string
		Def  T
	}
	ds := make([]owned[Dashboard], len(c.Dashboards))
	for i, d := range c.Dashboards {
		ds[i] = owned[Dashboard]{d.Site, d}
	}
	es := make([]owned[Endpoint], len(c.Endpoints))
	for i, e := range c.Endpoints {
		es[i] = owned[Endpoint]{e.Site, e}
	}
	ts := make([]owned[AlertTarget], len(c.AlertTargets))
	for i, t := range c.AlertTargets {
		ts[i] = owned[AlertTarget]{t.Site, t}
	}
	ms := make([]owned[Maintenance], len(c.Maintenance))
	for i, m := range c.Maintenance {
		ms[i] = owned[Maintenance]{m.Site, m}
	}
	type site struct {
		Key           string
		Hosts         []string
		Dashboards    []string
		AllDashboards bool
		TopLevel      bool
		Private       bool
		AllowedGroups []string
		PublicOnly    bool `yaml:",omitempty"`
		UI            UI
		GitOps        *GitOps     `yaml:",omitempty"`
		Subscribers   Subscribers `yaml:",omitempty"`
	}
	ss := make([]site, len(c.Sites))
	for i, x := range c.Sites {
		ss[i] = site{x.Key, x.Hosts, x.Dashboards, x.AllDashboards, x.TopLevelDashboards, x.Private, x.AllowedGroups, x.PublicOnly, x.OwnUI, x.GitOps, x.Subscribers}
	}
	b, err := yaml.Marshal(struct {
		S []site
		D []owned[Dashboard]
		E []owned[Endpoint]
		M []owned[Maintenance] `yaml:",omitempty"`
		T []owned[AlertTarget] `yaml:",omitempty"`
		O map[string]string    `yaml:",omitempty"`
	}{ss, ds, es, ms, ts, c.Origin})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}
