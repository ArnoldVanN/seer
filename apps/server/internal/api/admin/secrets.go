package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/rs/zerolog/log"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/alerttarget"
	"github.com/ArnoldVanN/argus/apps/server/ent/endpoint"
	"github.com/ArnoldVanN/argus/apps/server/ent/site"
	"github.com/ArnoldVanN/argus/apps/server/internal/config"
	"github.com/ArnoldVanN/argus/apps/server/internal/secrets"
	adminv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1"
	"github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1/adminv1connect"
)

// SecretService shares Service's stores, since the delete check reads
// definitions and the GitOps pull request.
type SecretService struct{ *Service }

var _ adminv1connect.SecretServiceHandler = SecretService{}

func errNoSecrets() error {
	return connect.NewError(connect.CodeFailedPrecondition, secrets.ErrNoKey)
}

func (s SecretService) ListSecrets(ctx context.Context, _ *connect.Request[adminv1.ListSecretsRequest]) (*connect.Response[adminv1.ListSecretsResponse], error) {
	resp := &adminv1.ListSecretsResponse{Enabled: s.Secrets.Enabled()}
	if s.Secrets.Enabled() {
		st, err := s.Secrets.Status(ctx)
		if err != nil {
			return nil, err
		}
		if s.Secrets.Rotating() || st.ReplicasOnKey < st.Replicas || st.Unreadable > 0 {
			resp.KeyRotation = &adminv1.KeyRotation{
				PreviousKey: s.Secrets.Rotating(), Replicas: int32(st.Replicas), ReplicasOnKey: int32(st.ReplicasOnKey),
				Pending: int32(st.Pending), Unreadable: int32(st.Unreadable),
			}
		}
	}
	rows, err := s.Secrets.List(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return connect.NewResponse(resp), nil
	}
	uses, err := s.secretUses(ctx, nil)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		resp.Secrets = append(resp.Secrets, &adminv1.Secret{
			Site: r.Site, Name: r.Name, UpdatedAt: timestamppb.New(r.UpdatedAt), UsedBy: uses[useKey{r.Site, r.Name}],
		})
	}
	return connect.NewResponse(resp), nil
}

func (s SecretService) PutSecret(ctx context.Context, req *connect.Request[adminv1.PutSecretRequest]) (*connect.Response[adminv1.PutSecretResponse], error) {
	m := req.Msg
	if !s.Secrets.Enabled() {
		return nil, errNoSecrets()
	}
	var errs []error
	if m.Site != "" && !config.ValidKey(m.Site) {
		errs = append(errs, fmt.Errorf("site: invalid key %q", m.Site))
	}
	if !config.ValidSecretName(m.Name) {
		errs = append(errs, fmt.Errorf("name: must match %s", config.SecretNamePattern))
	}
	if m.Value == "" {
		errs = append(errs, errors.New("value: required"))
	}
	if len(errs) > 0 {
		return nil, invalid(errs)
	}
	if m.CreateOnly {
		ok, err := s.Secrets.Exists(ctx, m.Site, m.Name)
		if err != nil {
			return nil, err
		}
		if ok {
			return nil, connect.NewError(connect.CodeAlreadyExists, fmt.Errorf("%s already has a secret called %s", secrets.ScopeName(m.Site), m.Name))
		}
	}
	if err := s.Secrets.Set(ctx, m.Site, m.Name, m.Value); err != nil {
		return nil, err
	}
	uses, err := s.secretUses(ctx, nil)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.PutSecretResponse{Secret: &adminv1.Secret{
		Site: m.Site, Name: m.Name, UpdatedAt: timestamppb.Now(), UsedBy: uses[useKey{m.Site, m.Name}],
	}}), nil
}

func (s SecretService) DeleteSecret(ctx context.Context, req *connect.Request[adminv1.DeleteSecretRequest]) (*connect.Response[adminv1.DeleteSecretResponse], error) {
	m := req.Msg
	if !s.Secrets.Enabled() {
		return nil, errNoSecrets()
	}
	uses, err := s.secretUses(ctx, &m.Site)
	if err != nil {
		return nil, err
	}
	if u := uses[useKey{m.Site, m.Name}]; len(u) > 0 {
		names := make([]string, len(u))
		for i, x := range u {
			names[i] = strings.ReplaceAll(x.Kind, "_", " ") + " " + x.Key
			if x.Kind == "site" {
				names[i] += "'s repository"
			}
		}
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("%s is referenced by %s. Remove the references first", m.Name, strings.Join(names, ", ")))
	}
	if _, err := s.Secrets.Delete(ctx, m.Site, m.Name); err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.DeleteSecretResponse{}), nil
}

type useKey struct{ site, name string }

// secretUses maps each secret to the endpoints, alert targets and site
// repositories that reference it, in Postgres or in the open pull requests
// of the repositories' files. With strict, a pull request that can't be read
// fails the call instead of being omitted, when its file's items resolve in
// the secrets of site *strict. Other sites' repositories can't reference
// those secrets.
func (s *Service) secretUses(ctx context.Context, strict *string) (map[useKey][]*adminv1.SecretUse, error) {
	out := map[useKey][]*adminv1.SecretUse{}
	add := func(kind, key, scope string, spec []byte) {
		names := config.SecretRefs(string(spec))
		slices.Sort(names)
		for _, n := range slices.Compact(names) {
			k := useKey{scope, n}
			if !slices.ContainsFunc(out[k], func(u *adminv1.SecretUse) bool { return u.Kind == kind && u.Key == key }) {
				out[k] = append(out[k], &adminv1.SecretUse{Kind: kind, Key: key})
			}
		}
	}
	eps, err := s.DB.Ent.Endpoint.Query().Order(ent.Asc(endpoint.FieldKey)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, e := range eps {
		add("endpoint", config.Ref(e.Site, e.Key), secrets.Scope(e.Source == endpoint.SourceAPI, e.Origin, e.Site), e.Spec)
	}
	ts, err := s.DB.Ent.AlertTarget.Query().Order(ent.Asc(alerttarget.FieldKey)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, t := range ts {
		add("alert_target", config.Ref(t.Site, t.Key), secrets.Scope(t.Source == alerttarget.SourceAPI, t.Origin, t.Site), t.Spec)
	}
	sts, err := s.DB.Ent.Site.Query().Where(site.GitopsNotNil()).Order(ent.Asc(site.FieldKey)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, st := range sts {
		// A site from the admin API keeps its repository's token in its own
		// secrets.
		scope := ""
		if st.Source == site.SourceAPI {
			scope = st.Key
		}
		add("site", st.Key, scope, st.Gitops)
	}
	repos, err := s.GitOps.All(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range repos {
		_, doc, err := r.Pending(ctx)
		if err != nil {
			if strict != nil && *strict == r.Site() {
				return nil, fmt.Errorf("check the pull request in %s for references: %w", r.Config().Repo, gitHostError(err))
			}
			log.Warn().Err(err).Str("repo", r.Config().Repo).Msg("gitops: reading argus's file failed, listing secret uses without it")
			continue
		}
		keys := doc.Refs()
		for _, k := range keys[config.KindEndpoint] {
			if spec, err := json.Marshal(doc.Endpoint(k)); err == nil {
				add("endpoint", k, r.Site(), spec)
			}
		}
		for _, k := range keys[config.KindAlertTarget] {
			if spec, err := json.Marshal(doc.AlertTarget(k)); err == nil {
				add("alert_target", k, r.Site(), spec)
			}
		}
		// A site's repository token is one of the deployment's secrets.
		for _, k := range keys[config.KindSite] {
			if st := doc.Site(k); st != nil && st.GitOps != nil {
				add("site", k, "", []byte(st.GitOps.Token))
			}
		}
	}
	return out, nil
}

// secretField is a field that holds credentials, such as a push token or a
// webhook URL. A value pasted into it is stored as a secret, and the field
// references the secret.
type secretField struct {
	// Prefixes errors, such as "token".
	label string
	// The definition's scope, where a pasted value is stored.
	scope string
	// The secret a pasted value is stored as, numbered when taken.
	name string
	// The field's saved text, and the scope it resolves in, which differs
	// when the definition moves to another site.
	stored, storedScope string
	// Proposing to a repository, which may only hold references.
	refOnly bool
	// An endpoint's push token, which the editor shows resolved.
	token bool
	// Names other fields of the definition took.
	taken map[string]bool
}

// secretWrite is a secret to store once the definition is valid.
type secretWrite struct {
	site, name, value string
	token             bool
}

// text returns what to save for value, and value resolved, for validation.
// An empty value keeps the saved text. A pasted value returns the
// reference w stores the value under.
func (f secretField) text(ctx context.Context, sec *secrets.Store, value string) (text, resolved string, w *secretWrite, err error) {
	fail := func(err error) (string, string, *secretWrite, error) {
		return "", "", nil, fmt.Errorf("%s: %w", f.label, err)
	}
	moved := f.storedScope != f.scope && config.HasSecretRef(f.stored)
	switch {
	case value == "" && f.stored == "":
		return "", "", nil, nil
	case moved && (value == "" || value == f.stored):
		// The definition moved to another site, and the secret moves with it.
		if value, err = sec.Resolve(ctx, f.storedScope, f.stored); err != nil {
			return fail(err)
		}
	case value == "":
		r, err := sec.Resolve(ctx, f.storedScope, f.stored)
		if err != nil {
			return fail(err)
		}
		return f.stored, r, nil, nil
	case config.HasSecretRef(value):
		r, err := sec.Resolve(ctx, f.scope, value)
		if err != nil {
			return fail(err)
		}
		return value, r, nil, nil
	case f.storedScope == f.scope && config.HasSecretRef(f.stored):
		// The editor shows an editor-owned push token resolved, and sends it
		// back unchanged.
		if cur, err := sec.Resolve(ctx, f.scope, f.stored); err == nil && cur == value {
			return f.stored, value, nil, nil
		}
	}
	if !sec.Enabled() {
		if f.refOnly {
			return fail(errors.New("the repository can only hold ${secret:NAME} references, and ARGUS_SECRETS_KEY isn't set, so argus can't store the value as a secret"))
		}
		return value, value, nil, nil
	}
	name, err := f.secretName(ctx, sec)
	if err != nil {
		return "", "", nil, err
	}
	return config.SecretRef(name), value, &secretWrite{f.scope, name, value, f.token}, nil
}

// secretName returns f.name, or the numbered name f.stored references, so
// a new value replaces the field's own secret. A name another secret has
// is numbered. A proposal always gets a new name, since the applied file
// may reference the field's secret until the pull request is merged.
func (f secretField) secretName(ctx context.Context, sec *secrets.Store) (string, error) {
	if refs := config.SecretRefs(f.stored); !f.refOnly && len(refs) == 1 && f.storedScope == f.scope &&
		config.SecretRef(refs[0]) == f.stored && numbered(refs[0], f.name) && !f.taken[refs[0]] {
		return refs[0], nil
	}
	for i := 1; ; i++ {
		n := f.name
		if i > 1 {
			n = fmt.Sprintf("%s_%d", f.name, i)
		}
		if f.taken[n] {
			continue
		}
		ok, err := sec.Exists(ctx, f.scope, n)
		if err != nil || !ok {
			return n, err
		}
	}
}

var numberSuffix = regexp.MustCompile(`^_[0-9]+$`)

func numbered(name, base string) bool {
	rest, ok := strings.CutPrefix(name, base)
	return ok && (rest == "" || numberSuffix.MatchString(rest))
}

// secretName derives a secret's name from a definition's key and a field,
// such as API_TOKEN for endpoint api's token.
func secretName(key, field string) string {
	n := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		}
		return '_'
	}, key+"_"+field)
	if n[0] >= '0' && n[0] <= '9' {
		n = "_" + n
	}
	return n
}

// writeSecrets stores ws. undo restores the secrets as they were, for when
// saving the definition fails.
func (s *Service) writeSecrets(ctx context.Context, ws []*secretWrite) (undo func(), err error) {
	var restores []func(context.Context) error
	undo = func() {
		for _, r := range slices.Backward(restores) {
			if err := r(context.WithoutCancel(ctx)); err != nil {
				log.Error().Err(err).Msg("restoring a secret after a failed save")
			}
		}
	}
	for _, w := range ws {
		if w == nil {
			continue
		}
		restore, err := s.Secrets.Snapshot(ctx, w.site, w.name)
		if err != nil {
			undo()
			return nil, err
		}
		set := s.Secrets.Set
		if w.token {
			set = s.Secrets.SetToken
		}
		if err := set(ctx, w.site, w.name, w.value); err != nil {
			undo()
			return nil, err
		}
		restores = append(restores, restore)
	}
	return undo, nil
}

// secretFields collects the secret fields of one definition.
type secretFields struct {
	ctx                context.Context
	sec                *secrets.Store
	scope, storedScope string
	refOnly            bool
	writes             []*secretWrite
	taken              map[string]bool
	errs               []error
}

// field returns the text to save for value and value resolved. saved is
// the field's saved text.
func (c *secretFields) field(label, name, value, saved string, token bool) (string, string) {
	if c.taken == nil {
		c.taken = map[string]bool{}
	}
	f := secretField{label: label, scope: c.scope, name: name, stored: saved, storedScope: c.storedScope, refOnly: c.refOnly, token: token, taken: c.taken}
	text, resolved, w, err := f.text(c.ctx, c.sec, value)
	if err != nil {
		c.errs = append(c.errs, err)
		return value, value
	}
	if w != nil {
		c.taken[w.name] = true
		c.writes = append(c.writes, w)
	}
	return text, resolved
}

// endpointSecrets replaces e's pasted credentials with references, and
// returns e resolved, for validation. stored is e as saved, if it is, and
// storedScope the scope it resolves in.
func (s *Service) endpointSecrets(ctx context.Context, e *config.Endpoint, stored *config.Endpoint, storedScope, scope string, refOnly bool) (config.Endpoint, []*secretWrite, []error) {
	var prev config.Endpoint
	if stored != nil {
		prev = *stored
	}
	check := *e
	check.Headers = maps.Clone(e.Headers)
	c := &secretFields{ctx: ctx, sec: s.Secrets, scope: scope, storedScope: storedScope, refOnly: refOnly}
	if e.Type == "push" {
		e.Token, check.Token = c.field("token", secretName(e.Key, "TOKEN"), e.Token, prev.Token, true)
	}
	for _, k := range slices.Sorted(maps.Keys(e.Headers)) {
		if sensitiveHeader(k) {
			e.Headers[k], check.Headers[k] = c.field("header "+k, secretName(e.Key, k), e.Headers[k], prev.Headers[k], false)
		}
	}
	// References typed into the other fields.
	if _, err := s.Secrets.ResolveEndpoint(ctx, scope, &check); err != nil {
		c.errs = append(c.errs, err)
	} else if e.Type == "" && config.HasSecretRef(e.URL) {
		// The type is inferred from the URL, which only the resolved one
		// shows.
		inferred := check
		inferred.ApplyDefaults()
		e.Type, check.Type = inferred.Type, inferred.Type
	}
	return check, c.writes, c.errs
}

// targetSecrets is endpointSecrets for an alert target, whose URL and
// header values all hold credentials.
func (s *Service) targetSecrets(ctx context.Context, t *config.AlertTarget, stored *config.AlertTarget, storedScope, scope string, refOnly bool) (config.AlertTarget, []*secretWrite, []error) {
	var prev config.AlertTarget
	if stored != nil && stored.Type == t.Type {
		prev = *stored
	}
	check := *t
	check.Headers = maps.Clone(t.Headers)
	if t.Type == "email" {
		return check, nil, nil
	}
	c := &secretFields{ctx: ctx, sec: s.Secrets, scope: scope, storedScope: storedScope, refOnly: refOnly}
	t.URL, check.URL = c.field("url", secretName(t.Key, "URL"), t.URL, prev.URL, false)
	for _, k := range slices.Sorted(maps.Keys(t.Headers)) {
		t.Headers[k], check.Headers[k] = c.field("header "+k, secretName(t.Key, k), t.Headers[k], prev.Headers[k], false)
	}
	return check, c.writes, c.errs
}

// sensitiveHeader reports whether an endpoint's header usually carries
// credentials.
func sensitiveHeader(name string) bool {
	n := strings.ToLower(name)
	switch n {
	case "authorization", "proxy-authorization", "cookie":
		return true
	}
	for _, w := range []string{"token", "key", "secret", "auth", "password", "session"} {
		if strings.Contains(n, w) {
			return true
		}
	}
	return false
}

// redactEndpoint hides the credentials of an endpoint that argus's config
// files or a repository define, keeping ${secret:NAME} references. e's
// headers may be shared with a cached file, so it gets its own.
func redactEndpoint(e *config.Endpoint) {
	if !config.HasSecretRef(e.Token) {
		e.Token = ""
	}
	e.Headers = maps.Clone(e.Headers)
	for k, v := range e.Headers {
		if sensitiveHeader(k) && !config.HasSecretRef(v) {
			e.Headers[k] = ""
		}
	}
}
