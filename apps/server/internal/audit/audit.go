// Package audit records who changed the definitions, users and secrets, and
// what they changed. Entries come from the admin API, which the web app's
// config editor also calls, and from config sync for the config files and
// GitOps repositories.
package audit

import (
	"context"
	"encoding/hex"
	"time"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/ent/auditentry"
	"github.com/ArnoldVanN/argus/apps/server/ent/predicate"
	"github.com/ArnoldVanN/argus/apps/server/ent/schema"
)

const (
	ActorUser   = auditentry.ActorKindUser
	ActorAPIKey = auditentry.ActorKindAPIKey
	ActorSystem = auditentry.ActorKindSystem
)

const (
	ActionCreate  = "create"
	ActionUpdate  = "update"
	ActionDelete  = "delete"
	ActionPropose = "propose"
	// A write whose item couldn't be loaded beforehand, so the entry can't
	// tell a create from an update or list the fields.
	ActionSave = "save"
)

// SystemConfig is the actor of changes config sync applies from the config
// files. Changes from a GitOps repository name the repository instead.
const SystemConfig = "config"

type Actor struct {
	Kind auditentry.ActorKind
	// The user's session subject, the API key's fingerprint, or what the
	// system applied.
	ID   string
	Name string
}

// KeyFingerprint identifies an admin API key in entries without revealing
// it, from the key's SHA-256: its first 4 bytes, in hex.
func KeyFingerprint(sum [32]byte) string {
	return hex.EncodeToString(sum[:4])
}

type ctxKey struct{}

func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, ctxKey{}, a)
}

func ActorFrom(ctx context.Context) (Actor, bool) {
	a, ok := ctx.Value(ctxKey{}).(Actor)
	return a, ok
}

type Entry struct {
	ID         int
	At         time.Time
	Actor      Actor
	Action     string
	Kind       string
	Key        string
	Site       string
	Name       string
	Changes    []schema.AuditChange
	ProposedIn string
}

// Change builds the entry of a write that turned before into after, with
// either one nil for a create or delete. ok is false when nothing changed,
// such as for a put that repeats the stored definition.
func Change(a Actor, kind, key string, before, after *Item) (e Entry, ok bool) {
	var b, c map[string]any
	var bv, cv map[string]string
	it := after
	switch {
	case before == nil && after == nil:
		return Entry{}, false
	case before == nil:
		e.Action = ActionCreate
	case after == nil:
		e.Action, it = ActionDelete, before
	default:
		e.Action = ActionUpdate
	}
	if before != nil {
		b, bv = before.Def, before.Versions
	}
	if after != nil {
		c, cv = after.Def, after.Versions
	}
	e.Changes = Diff(b, c, bv, cv, Redact[kind])
	if e.Action == ActionUpdate && len(e.Changes) == 0 {
		return Entry{}, false
	}
	e.Actor, e.Kind, e.Key, e.Site, e.Name = a, kind, key, it.Site, it.Name
	return e, true
}

// recordBatch keeps each insert well under Postgres's limit of 65535 bind
// parameters, at 11 per entry.
const recordBatch = 1000

// Record writes entries, through a transaction's client to commit them with
// the change.
func Record(ctx context.Context, c *ent.Client, entries ...Entry) error {
	for len(entries) > 0 {
		n := min(len(entries), recordBatch)
		if err := record(ctx, c, entries[:n]); err != nil {
			return err
		}
		entries = entries[n:]
	}
	return nil
}

func record(ctx context.Context, c *ent.Client, entries []Entry) error {
	creates := make([]*ent.AuditEntryCreate, len(entries))
	for i, e := range entries {
		creates[i] = c.AuditEntry.Create().
			SetActorKind(e.Actor.Kind).
			SetActor(e.Actor.ID).
			SetActorName(e.Actor.Name).
			SetAction(e.Action).
			SetKind(e.Kind).
			SetKey(e.Key).
			SetSite(e.Site).
			SetName(e.Name).
			SetChanges(e.Changes).
			SetProposedIn(e.ProposedIn)
		if !e.At.IsZero() {
			creates[i].SetAt(e.At)
		}
	}
	return c.AuditEntry.CreateBulk(creates...).Exec(ctx)
}

type Filter struct {
	// Restricts entries to a site's when set. DeploymentOnly restricts them
	// to deployment-wide items, which have no site.
	Site           string
	DeploymentOnly bool
	Actor          string
	Kind           string
	Key            string
	// Entries older than the one with this ID, for the next page.
	Before int
	Limit  int
}

// List returns entries newest first.
func List(ctx context.Context, c *ent.Client, f Filter) ([]Entry, error) {
	var where []predicate.AuditEntry
	switch {
	case f.DeploymentOnly:
		where = append(where, auditentry.Site(""))
	case f.Site != "":
		where = append(where, auditentry.Site(f.Site))
	}
	if f.Actor != "" {
		where = append(where, auditentry.Actor(f.Actor))
	}
	if f.Kind != "" {
		where = append(where, auditentry.Kind(f.Kind))
	}
	if f.Key != "" {
		where = append(where, auditentry.Key(f.Key))
	}
	if f.Before > 0 {
		where = append(where, auditentry.IDLT(f.Before))
	}
	rows, err := c.AuditEntry.Query().Where(where...).
		Order(ent.Desc(auditentry.FieldID)).Limit(f.Limit).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, len(rows))
	for i, r := range rows {
		out[i] = Entry{
			ID: r.ID, At: r.At,
			Actor:  Actor{Kind: r.ActorKind, ID: r.Actor, Name: r.ActorName},
			Action: r.Action, Kind: r.Kind, Key: r.Key, Site: r.Site, Name: r.Name,
			Changes: r.Changes, ProposedIn: r.ProposedIn,
		}
	}
	return out, nil
}
