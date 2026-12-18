// Package config loads seer's YAML config, from one file or several merged
// into one. ${VAR} references are expanded from the environment before
// parsing, so secrets can stay out of the files.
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
)

type Config struct {
	Storage    Storage     `yaml:"storage"`
	Server     Server      `yaml:"server"`
	UI         UI          `yaml:"ui"`
	Alerting   Alerting    `yaml:"alerting"`
	Sites      []Site      `yaml:"sites"`
	Dashboards []Dashboard `yaml:"dashboards"`
	Endpoints  []Endpoint  `yaml:"endpoints"`
	// Planned windows during which endpoints don't count downtime or alert.
	Maintenance []Maintenance `yaml:"maintenance"`

	// Hash of the site, endpoint and dashboard definitions, used by config sync.
	Hash string `yaml:"-"`
	// Raw is the expanded file contents, or the merged files, served to the
	// UI as needed.
	Raw []byte `yaml:"-"`

	dashboardIndex map[string]*Dashboard
}

type Storage struct {
	Type      string    `yaml:"type"`
	DSN       string    `yaml:"dsn"`
	Retention Retention `yaml:"retention"`
}

// Retention is how long each tier is kept. Zero means forever.
type Retention struct {
	Raw      Duration `yaml:"raw"`
	Rollup5m Duration `yaml:"rollup5m"`
	Rollup1h Duration `yaml:"rollup1h"`
	Rollup1d Duration `yaml:"rollup1d"`
}

type Server struct {
	PublicPort  int `yaml:"publicPort"`
	PrivatePort int `yaml:"privatePort"`
	OpsPort     int `yaml:"opsPort"`
	// Origins allowed to call the public port from a browser. Empty allows any,
	// which is fine since the public port only serves public data.
	CORSOrigins []string `yaml:"corsOrigins"`
	// Shared HS256 secret the web app signs private-port tokens with.
	InternalJWTSecret string `yaml:"internalJwtSecret"`
	// Bearer tokens for the admin API on the private port. SEER_ADMIN_API_KEY
	// adds one more. Empty disables the admin API.
	AdminAPIKeys []string `yaml:"adminApiKeys"`
}

type UI struct {
	Title       string `yaml:"title" json:"title,omitempty"`
	Description string `yaml:"description" json:"description,omitempty"`
	// Logo URL. Empty uses the Seer logo; "none" hides it.
	Logo string `yaml:"logo" json:"logo,omitempty"`
	// Dark-mode logo URL. Empty uses Logo.
	LogoDark string `yaml:"logoDark" json:"logoDark,omitempty"`
	// Where the logo links to, e.g. the main site. Empty links to the status page.
	HomeURL       string `yaml:"homeUrl" json:"homeUrl,omitempty"`
	Favicon       string `yaml:"favicon" json:"favicon,omitempty"`
	CustomCSS     string `yaml:"customCss" json:"customCss,omitempty"`
	CustomCSSFile string `yaml:"customCssFile" json:"-"`
	// Footer text and links, shown above the "Powered by Seer" credit.
	Footer      string `yaml:"footer" json:"footer,omitempty"`
	FooterLinks []Link `yaml:"footerLinks" json:"footerLinks,omitempty"`
	// Pointer so a site can turn the credit back on.
	HidePoweredBy *bool `yaml:"hidePoweredBy" json:"hidePoweredBy,omitempty"`
}

// Alerting configures where alerts are sent. An endpoint alert's type names
// one of these providers.
type Alerting struct {
	Webhook *Webhook `yaml:"webhook"`
	Slack   *Chat    `yaml:"slack"`
	Discord *Chat    `yaml:"discord"`
	Email   *Email   `yaml:"email"`
}

// Webhook POSTs each event as JSON.
type Webhook struct {
	URL     string            `yaml:"url"`
	Method  string            `yaml:"method"`
	Headers map[string]string `yaml:"headers"`
}

// Chat is a Slack or Discord incoming webhook.
type Chat struct {
	WebhookURL string `yaml:"webhookUrl"`
}

type Email struct {
	Host string `yaml:"host"`
	// 465 uses implicit TLS; any other port upgrades with STARTTLS, which
	// must be offered unless the host is local or AllowPlaintext is set.
	Port           int      `yaml:"port"`
	Username       string   `yaml:"username"`
	Password       string   `yaml:"password"`
	From           string   `yaml:"from"`
	To             []string `yaml:"to"`
	AllowPlaintext bool     `yaml:"allowPlaintext"`
}

// AlertTarget is a named place to send alerts, created through the admin
// API, so each site can have its own. Email targets send through the
// server under alerting.email, to their own recipients.
type AlertTarget struct {
	Type string `json:"type"`
	// Webhook URL, or a Slack or Discord incoming webhook URL.
	URL     string            `json:"url,omitempty"`
	Method  string            `json:"method,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	To      []string          `json:"to,omitempty"`
}

// Validate checks a target against the providers in alerting.
func (t AlertTarget) Validate(alerting Alerting) []error {
	var errs []error
	switch t.Type {
	case "webhook", "slack", "discord":
		if u, err := url.Parse(t.URL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			errs = append(errs, fmt.Errorf("%s target: url must be an http(s) URL", t.Type))
		}
		if len(t.To) > 0 {
			errs = append(errs, fmt.Errorf("%s target: to is for email targets", t.Type))
		}
	case "email":
		if alerting.Email == nil {
			errs = append(errs, errors.New("email target: needs alerting.email in the config file to send through"))
		}
		if len(t.To) == 0 {
			errs = append(errs, errors.New("email target: to is required"))
		}
		for _, addr := range t.To {
			if _, err := mail.ParseAddress(addr); err != nil {
				errs = append(errs, fmt.Errorf("email target: %q: %w", addr, err))
			}
		}
		if t.URL != "" {
			errs = append(errs, errors.New("email target: url is for webhook, slack and discord targets"))
		}
	default:
		errs = append(errs, fmt.Errorf("alert target type must be one of %s", strings.Join(AlertTypes, ", ")))
	}
	if t.Type != "webhook" && (t.Method != "" || len(t.Headers) > 0) {
		errs = append(errs, errors.New("method and headers are for webhook targets"))
	}
	if t.Method != "" && !validToken(t.Method) {
		errs = append(errs, fmt.Errorf("webhook target: method %q is not an HTTP method", t.Method))
	}
	for _, k := range slices.Sorted(maps.Keys(t.Headers)) {
		switch v := t.Headers[k]; {
		case !httpguts.ValidHeaderFieldName(k):
			errs = append(errs, fmt.Errorf("webhook target: %q is not a valid header name", k))
		case v == "":
			errs = append(errs, fmt.Errorf("webhook target: header %s needs a value", k))
		case !httpguts.ValidHeaderFieldValue(v):
			errs = append(errs, fmt.Errorf("webhook target: header %s has a character a header value can't hold", k))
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

// AlertTypes are the provider names an alert's type can take.
var AlertTypes = []string{"webhook", "slack", "discord", "email"}

// Configured reports whether the provider for an alert type is set up.
func (a Alerting) Configured(alertType string) bool {
	switch alertType {
	case "webhook":
		return a.Webhook != nil
	case "slack":
		return a.Slack != nil
	case "discord":
		return a.Discord != nil
	case "email":
		return a.Email != nil
	}
	return false
}

type Link struct {
	Name string `yaml:"name" json:"name"`
	URL  string `yaml:"url" json:"url"`
}

// Section is a titled part of a dashboard: its endpoints, in order.
type Section struct {
	Title     string   `yaml:"title" json:"title,omitempty"`
	Endpoints []string `yaml:"endpoints" json:"endpoints"`
}

type Dashboard struct {
	Key           string    `yaml:"key" json:"key"`
	Title         string    `yaml:"title" json:"title"`
	Description   string    `yaml:"description" json:"description,omitempty"`
	Visibility    string    `yaml:"visibility" json:"visibility"`
	Sections      []Section `yaml:"sections" json:"sections"`
	AllowedGroups []string  `yaml:"allowedGroups" json:"allowedGroups"`
	// History range shown when the URL doesn't pick one: 24h, 7d, 30d, 90d or 1y.
	DefaultRange string `yaml:"defaultRange" json:"defaultRange,omitempty"`
	// CSS for this dashboard's page, after the site's.
	CustomCSS     string `yaml:"customCss" json:"customCss,omitempty"`
	CustomCSSFile string `yaml:"customCssFile" json:"customCssFile,omitempty"`
	// Left out of the dashboard list, so it gets no tab and is never the
	// home page. Its page and its endpoints' badges still work.
	Unlisted bool `yaml:"unlisted" json:"unlisted,omitempty"`

	// Key of the site that defines it, empty at the top level.
	Site string `yaml:"-" json:"-"`
	// Set on the dashboard made for a config without dashboards. It shows
	// every enabled top-level endpoint, by name, instead of sections.
	TopLevelEndpoints bool `yaml:"-" json:"topLevelEndpoints,omitempty"`
}

func (c *Config) DashboardByKey(key string) *Dashboard { return c.dashboardIndex[key] }

type Endpoint struct {
	Key  string `yaml:"key" json:"key"`
	Name string `yaml:"name" json:"name"`
	// Shown under the name on dashboards and on the endpoint's page.
	Description string `yaml:"description" json:"description,omitempty"`
	Links       []Link `yaml:"links" json:"links,omitempty"`
	// http, tcp, dns, icmp, ssh, tls, starttls, websocket, grpc or push.
	// Inferred from URL when empty, or push when there's a token and no URL.
	Type     string   `yaml:"type" json:"type"`
	URL      string   `yaml:"url" json:"url"`
	Interval Duration `yaml:"interval" json:"interval"`
	Timeout  Duration `yaml:"timeout" json:"timeout"`
	Enabled  *bool    `yaml:"enabled" json:"enabled,omitempty"`
	// Stops checks but keeps it on dashboards and badges as paused.
	Paused bool `yaml:"paused" json:"paused,omitempty"`

	Method  string            `yaml:"method" json:"method,omitempty"`
	Headers map[string]string `yaml:"headers" json:"headers,omitempty"`
	Body    string            `yaml:"body" json:"body,omitempty"`
	// Skip TLS verification for self-signed internal services.
	Insecure bool `yaml:"insecure" json:"insecure,omitempty"`

	DNS *DNSQuery `yaml:"dns" json:"dns,omitempty"`

	Client *ClientOptions `yaml:"client" json:"client,omitempty"`

	// Push endpoints only. Token authenticates pings; Interval is how often
	// one is expected, and Grace how late it may be before the endpoint
	// counts as failed.
	Token string   `yaml:"token" json:"token,omitempty"`
	Grace Duration `yaml:"grace" json:"grace,omitempty"`

	Conditions []string `yaml:"conditions" json:"conditions"`

	// Consecutive results needed to flip the status.
	FailureThreshold int `yaml:"failureThreshold" json:"failureThreshold"`
	SuccessThreshold int `yaml:"successThreshold" json:"successThreshold"`

	Alerts []Alert `yaml:"alerts" json:"alerts,omitempty"`

	// Key of the site that defines it, empty at the top level.
	Site string `yaml:"-" json:"-"`
}

type DNSQuery struct {
	Name string `yaml:"name" json:"name"`
	Type string `yaml:"type" json:"type"`
}

type Alert struct {
	Type string `yaml:"type" json:"type"`
	// An alert target created through the admin API, instead of a provider
	// under alerting. Not available in the config file.
	Target           string `yaml:"-" json:"target,omitempty"`
	FailureThreshold int    `yaml:"failureThreshold" json:"failureThreshold"`
	SuccessThreshold int    `yaml:"successThreshold" json:"successThreshold"`
	SendOnResolved   *bool  `yaml:"sendOnResolved" json:"sendOnResolved,omitempty"`
	Description      string `yaml:"description" json:"description,omitempty"`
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

// parse takes the config after env expansion and any merge.
func parse(expanded []byte) (*Config, error) {
	var c Config
	dec := yaml.NewDecoder(bytes.NewReader(expanded))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	c.Raw = expanded

	c.flattenSites()
	c.applyDefaults()
	if err := c.validate(); err != nil {
		return nil, err
	}
	if err := c.loadSiteCSS(); err != nil {
		return nil, err
	}

	c.dashboardIndex = make(map[string]*Dashboard, len(c.Dashboards))
	for i := range c.Dashboards {
		c.dashboardIndex[c.Dashboards[i].Key] = &c.Dashboards[i]
	}

	h, err := c.definitionHash()
	if err != nil {
		return nil, err
	}
	c.Hash = h
	return &c, nil
}

func (c *Config) applyDefaults() {
	if c.Storage.Type == "" {
		c.Storage.Type = "postgres"
	}
	if w := c.Alerting.Webhook; w != nil && w.Method == "" {
		w.Method = "POST"
	}
	if m := c.Alerting.Email; m != nil && m.Port == 0 {
		m.Port = 587
	}
	if c.Storage.DSN == "" {
		c.Storage.DSN = os.Getenv("SEER_DB_DSN")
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

	// Env overrides the file, so the same config runs next to other local
	// services or on remapped ports.
	envPort(&c.Server.PublicPort, "SEER_PUBLIC_PORT")
	envPort(&c.Server.PrivatePort, "SEER_PRIVATE_PORT")
	envPort(&c.Server.OpsPort, "SEER_OPS_PORT")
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
		c.Server.InternalJWTSecret = os.Getenv("SEER_INTERNAL_JWT_SECRET")
	}
	if k := os.Getenv("SEER_ADMIN_API_KEY"); k != "" {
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
	if len(c.Dashboards) == 0 {
		c.Dashboards = []Dashboard{{Key: "default", Title: c.UI.Title, Visibility: "public", TopLevelEndpoints: true}}
	}
	for i := range c.Dashboards {
		c.Dashboards[i].ApplyDefaults()
	}
	c.applySiteDefaults()
}

// ApplyDefaults fills in what an endpoint's definition may leave out.
func (e *Endpoint) ApplyDefaults() {
	if e.Name == "" {
		e.Name = e.Key
	}
	if e.Type == "" {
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

func (c *Config) validate() error {
	var errs []error
	if c.Storage.Type != "postgres" {
		errs = append(errs, fmt.Errorf("storage.type %q is not supported (only postgres)", c.Storage.Type))
	}
	keys := map[string]bool{}
	for i, e := range c.Endpoints {
		where := e.where(i)
		if keys[e.Key] {
			errs = append(errs, fmt.Errorf("%s: duplicate key", where))
		}
		keys[e.Key] = true
		errs = append(errs, e.Validate(where, c.Alerting)...)
	}
	for i, k := range c.Server.AdminAPIKeys {
		if len(k) < MinAdminKey {
			errs = append(errs, fmt.Errorf("server.adminApiKeys[%d]: shorter than %d characters; generate one with `openssl rand -hex 32`", i, MinAdminKey))
		}
	}
	errs = append(errs, ValidateLinks("ui.footerLinks", c.UI.FooterLinks)...)
	errs = append(errs, c.Alerting.validate()...)

	dkeys := map[string]bool{}
	for i, d := range c.Dashboards {
		where := d.where(i)
		if dkeys[d.Key] {
			errs = append(errs, fmt.Errorf("%s: duplicate key", where))
		}
		dkeys[d.Key] = true
		errs = append(errs, d.Validate(where)...)
		for j, sec := range d.Sections {
			for _, k := range sec.Endpoints {
				if !keys[k] {
					errs = append(errs, fmt.Errorf("%s: sections[%d]: unknown endpoint %q", where, j, k))
				}
			}
		}
	}
	mkeys := map[string]bool{}
	for i, m := range c.Maintenance {
		where := m.where(i)
		if mkeys[m.Key] {
			errs = append(errs, fmt.Errorf("%s: duplicate key", where))
		}
		mkeys[m.Key] = true
		errs = append(errs, m.Validate(where)...)
		for _, k := range m.Endpoints {
			if !keys[k] {
				errs = append(errs, fmt.Errorf("%s: unknown endpoint %q", where, k))
			}
		}
	}
	errs = append(errs, c.validateSites(dkeys)...)
	return errors.Join(errs...)
}

// ValidKey reports whether k can key an endpoint, dashboard or site.
func ValidKey(k string) bool { return keyPattern.MatchString(k) }

// Validate checks an endpoint on its own, after ApplyDefaults. Alert types
// must have a provider in alerting.
func (e Endpoint) Validate(where string, alerting Alerting) []error {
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
	case "dns":
		if e.DNS == nil || e.DNS.Name == "" {
			errs = append(errs, fmt.Errorf("%s: dns.name is required for dns endpoints", where))
		}
	default:
		errs = append(errs, fmt.Errorf("%s: unknown type %q", where, e.Type))
	}
	if e.Interval.D() < time.Second {
		errs = append(errs, fmt.Errorf("%s: interval must be at least 1s", where))
	}
	errs = append(errs, e.Client.validate(where, e.Type)...)
	for _, a := range e.Alerts {
		switch {
		case a.Target != "" && a.Type != "":
			errs = append(errs, fmt.Errorf("%s: an alert has a type or a target, not both", where))
		case a.Target != "":
			if !ValidKey(a.Target) {
				errs = append(errs, fmt.Errorf("%s: invalid alert target %q", where, a.Target))
			}
		case a.Type == "":
			errs = append(errs, fmt.Errorf("%s: alert type is required", where))
		case !slices.Contains(AlertTypes, a.Type):
			errs = append(errs, fmt.Errorf("%s: alert type must be one of %s", where, strings.Join(AlertTypes, ", ")))
		case !alerting.Configured(a.Type):
			errs = append(errs, fmt.Errorf("%s: alert type %q has no provider under alerting.%s", where, a.Type, a.Type))
		}
	}
	errs = append(errs, ValidateLinks(where+": links", e.Links)...)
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

// MinAdminKey keeps admin API keys out of guessing range.
const MinAdminKey = 32

// MinPushToken keeps push tokens out of guessing range.
const MinPushToken = 16

func (e Endpoint) validatePush(where string) []error {
	var errs []error
	if len(e.Token) < MinPushToken {
		errs = append(errs, fmt.Errorf("%s: push endpoints need a token of at least %d characters; generate one with `openssl rand -hex 16`", where, MinPushToken))
	}
	if e.URL != "" {
		errs = append(errs, fmt.Errorf("%s: push endpoints have no url; they're pinged at /push/%s", where, e.Key))
	}
	if len(e.Conditions) > 0 {
		errs = append(errs, fmt.Errorf("%s: push endpoints have no conditions; a ping reports up or down itself", where))
	}
	if e.Grace < 0 {
		errs = append(errs, fmt.Errorf("%s: grace must not be negative", where))
	}
	return errs
}

func (a Alerting) validate() []error {
	var errs []error
	if w := a.Webhook; w != nil && w.URL == "" {
		errs = append(errs, errors.New("alerting.webhook: url is required"))
	}
	if a.Slack != nil && a.Slack.WebhookURL == "" {
		errs = append(errs, errors.New("alerting.slack: webhookUrl is required"))
	}
	if a.Discord != nil && a.Discord.WebhookURL == "" {
		errs = append(errs, errors.New("alerting.discord: webhookUrl is required"))
	}
	if m := a.Email; m != nil {
		if m.Host == "" || m.From == "" || len(m.To) == 0 {
			errs = append(errs, errors.New("alerting.email: host, from and to are required"))
		}
		for _, addr := range append([]string{m.From}, m.To...) {
			if _, err := mail.ParseAddress(addr); addr != "" && err != nil {
				errs = append(errs, fmt.Errorf("alerting.email: %q: %w", addr, err))
			}
		}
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
		UI            UI
	}
	ss := make([]site, len(c.Sites))
	for i, x := range c.Sites {
		ss[i] = site{x.Key, x.Hosts, x.Dashboards, x.AllDashboards, x.TopLevelDashboards, x.Private, x.AllowedGroups, x.OwnUI}
	}
	b, err := yaml.Marshal(struct {
		S []site
		D []owned[Dashboard]
		E []owned[Endpoint]
		M []owned[Maintenance] `yaml:",omitempty"`
	}{ss, ds, es, ms})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}
