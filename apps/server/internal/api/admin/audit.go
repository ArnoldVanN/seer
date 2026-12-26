package admin

import (
	"context"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"github.com/rs/zerolog/log"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	"github.com/ArnoldVanN/argus/apps/server/internal/audit"
	adminv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1"
)

// AuditInterceptor records the admin API's writes in the audit log. It runs
// after the admin check, which names the actor. Each write's item is loaded
// before and after the call, and the entry lists the fields that differ, so
// a put that changes nothing records nothing. A call that fails is recorded
// too when the item changed anyway, such as a block whose session revoke
// failed.
//
// Entries are written after the call returns, outside its transaction. A
// failed entry is logged and counted in argus_audit_record_failures_total,
// and the change stays.
func AuditInterceptor(c *ent.Client) connect.Interceptor {
	return auditInterceptor{c: c}
}

type auditInterceptor struct{ c *ent.Client }

// auditTarget names the item a write changes, from the method's audit
// option. key is empty for creates until the response names the item.
type auditTarget struct {
	kind, site, key string
	// The call's own action, for writes that aren't a put or delete.
	action string
	// Deleting an endpoint without purge keeps its row, which still counts
	// as a delete.
	delete bool
	// Path of the key in the response, for creates.
	keyFrom string
}

func auditTargetOf(req connect.AnyRequest) (auditTarget, bool) {
	md, ok := req.Spec().Schema.(protoreflect.MethodDescriptor)
	if !ok {
		return auditTarget{}, false
	}
	o, ok := proto.GetExtension(md.Options(), adminv1.E_Audit).(*adminv1.AuditOptions)
	if !ok || o == nil || o.Kind == "" {
		return auditTarget{}, false
	}
	msg, ok := req.Any().(proto.Message)
	if !ok {
		return auditTarget{}, false
	}
	return auditTarget{
		kind:    o.Kind,
		key:     fieldText(msg, o.Key),
		site:    fieldText(msg, o.Site),
		action:  o.Action,
		delete:  strings.HasPrefix(string(md.Name()), "Delete"),
		keyFrom: o.KeyFromResponse,
	}, true
}

// fieldText reads the string or integer at a dotted path of message fields,
// as text. Empty for an empty path or an unset message on the way.
func fieldText(m proto.Message, path string) string {
	if path == "" {
		return ""
	}
	r := m.ProtoReflect()
	names := strings.Split(path, ".")
	for i, name := range names {
		fd := r.Descriptor().Fields().ByName(protoreflect.Name(name))
		if fd == nil {
			return ""
		}
		v := r.Get(fd)
		if i < len(names)-1 {
			if fd.Kind() != protoreflect.MessageKind || !r.Has(fd) {
				return ""
			}
			r = v.Message()
			continue
		}
		switch fd.Kind() {
		case protoreflect.StringKind:
			return v.String()
		case protoreflect.Int32Kind, protoreflect.Int64Kind, protoreflect.Sint32Kind, protoreflect.Sint64Kind:
			return strconv.FormatInt(v.Int(), 10)
		}
	}
	return ""
}

func (a auditInterceptor) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		t, ok := auditTargetOf(req)
		actor, named := audit.ActorFrom(ctx)
		if !ok || !named {
			return next(ctx, req)
		}
		procedure := req.Spec().Procedure
		var before *audit.Item
		loaded := true
		if t.key != "" {
			var err error
			if before, err = audit.Snapshot(ctx, a.c, t.kind, t.site, t.key); err != nil {
				loaded = false
				audit.Failed(audit.StageBefore)
				log.Error().Err(err).Str("call", procedure).Msg("audit: loading the item before the write failed")
			}
		}
		resp, err := next(ctx, req)
		if err != nil {
			// Without a key there's no item to compare, and without the
			// item from before nothing shows that the call changed it.
			if t.key != "" && loaded {
				a.record(ctx, actor, t, before, loaded, nil, procedure)
			}
			return resp, err
		}
		a.record(ctx, actor, t, before, loaded, resp, procedure)
		return resp, nil
	}
}

// record writes the entry of a write. resp is nil for a call that failed.
func (a auditInterceptor) record(ctx context.Context, actor audit.Actor, t auditTarget, before *audit.Item, loaded bool, resp connect.AnyResponse, procedure string) {
	// Recorded even when the caller has gone, since the write is done.
	ctx = context.WithoutCancel(ctx)
	if t.key == "" && t.keyFrom != "" && resp != nil {
		if m, ok := resp.Any().(proto.Message); ok {
			t.key = fieldText(m, t.keyFrom)
		}
	}
	// A propose that no repository defines the item for writes the database
	// instead, so only a pull request in the response makes it a proposal.
	if resp != nil {
		if pr := proposedIn(resp.Any()); pr != "" {
			e := audit.Entry{Actor: actor, Action: audit.ActionPropose, Kind: t.kind, Key: t.key, Site: t.site, ProposedIn: pr}
			if t.kind == audit.KindSite {
				e.Site = t.key
			}
			if before != nil {
				e.Name = before.Name
			}
			a.write(ctx, e, procedure)
			return
		}
	}
	after, err := audit.Snapshot(ctx, a.c, t.kind, t.site, t.key)
	if err != nil {
		audit.Failed(audit.StageAfter)
		log.Error().Err(err).Str("call", procedure).Msg("audit: loading the item after the write failed")
		return
	}
	var e audit.Entry
	switch {
	case !loaded:
		// Unknown fields, since the item from before is missing. A nil
		// before would make every write a create.
		if after == nil {
			return
		}
		e = audit.Entry{Actor: actor, Action: audit.ActionSave, Kind: t.kind, Key: t.key, Site: after.Site, Name: after.Name}
		if t.delete {
			e.Action = audit.ActionDelete
		}
	case t.action != "":
		if resp == nil {
			return
		}
		e = audit.Entry{Actor: actor, Action: t.action, Kind: t.kind, Key: t.key, Site: t.site}
		if after != nil {
			e.Site, e.Name = after.Site, after.Name
		}
	default:
		var changed bool
		if e, changed = audit.Change(actor, t.kind, t.key, before, after); !changed {
			return
		}
		if t.delete {
			e.Action = audit.ActionDelete
		}
	}
	a.write(ctx, e, procedure)
}

func (a auditInterceptor) write(ctx context.Context, e audit.Entry, procedure string) {
	if err := audit.Record(ctx, a.c, e); err != nil {
		audit.Failed(audit.StageWrite)
		log.Error().Err(err).Str("call", procedure).Msg("audit: recording the change failed")
	}
}

func proposedIn(resp any) string {
	if r, ok := resp.(interface{ GetProposedIn() *adminv1.PullRequest }); ok {
		return r.GetProposedIn().GetUrl()
	}
	return ""
}

func (a auditInterceptor) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return next
}

// The admin API's streams only read.
func (a auditInterceptor) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return next
}
