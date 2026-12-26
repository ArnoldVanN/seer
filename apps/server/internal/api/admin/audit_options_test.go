package admin

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/ArnoldVanN/argus/apps/server/internal/audit"
	adminv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/admin/v1"
)

var auditKinds = map[string]bool{
	audit.KindSite: true, audit.KindDashboard: true, audit.KindEndpoint: true, audit.KindAlertTarget: true,
	audit.KindMaintenanceWindow: true, audit.KindCheckTemplate: true, audit.KindSecret: true, audit.KindIncident: true,
	audit.KindStatusUpdate: true, audit.KindSubscriber: true, audit.KindUser: true,
}

// Every admin method that writes must say how the audit log records it.
func TestAuditOptions(t *testing.T) {
	_ = adminv1.File_argus_admin_v1_options_proto
	checked := 0
	protoregistry.GlobalFiles.RangeFilesByPackage("argus.admin.v1", func(f protoreflect.FileDescriptor) bool {
		for i := range f.Services().Len() {
			svc := f.Services().Get(i)
			for j := range svc.Methods().Len() {
				md := svc.Methods().Get(j)
				name := string(md.Name())
				o, _ := proto.GetExtension(md.Options(), adminv1.E_Audit).(*adminv1.AuditOptions)
				reads := strings.HasPrefix(name, "List") || strings.HasPrefix(name, "Get") || strings.HasPrefix(name, "Watch")
				full := string(md.FullName())
				switch {
				case reads && o != nil:
					t.Errorf("%s reads but has an audit option", full)
				case reads:
				case o == nil || o.Kind == "":
					t.Errorf("%s writes without an audit option", full)
				default:
					checked++
					if !auditKinds[o.Kind] {
						t.Errorf("%s: unknown kind %q", full, o.Kind)
					}
					if (o.Key == "") == (o.KeyFromResponse == "") {
						t.Errorf("%s: set exactly one of key and key_from_response", full)
					}
					for _, p := range []struct {
						msg  protoreflect.MessageDescriptor
						path string
					}{
						{md.Input(), o.Key}, {md.Input(), o.Site}, {md.Output(), o.KeyFromResponse},
					} {
						if p.path != "" && !validPath(p.msg, p.path) {
							t.Errorf("%s: %s doesn't name a string or integer field of %s", full, p.path, p.msg.Name())
						}
					}
				}
			}
		}
		return true
	})
	if checked == 0 {
		t.Fatal("no audited methods found")
	}
}

func validPath(m protoreflect.MessageDescriptor, path string) bool {
	names := strings.Split(path, ".")
	for i, n := range names {
		fd := m.Fields().ByName(protoreflect.Name(n))
		if fd == nil || fd.IsList() || fd.IsMap() {
			return false
		}
		if i < len(names)-1 {
			if fd.Kind() != protoreflect.MessageKind {
				return false
			}
			m = fd.Message()
			continue
		}
		switch fd.Kind() {
		case protoreflect.StringKind, protoreflect.Int32Kind, protoreflect.Int64Kind, protoreflect.Sint32Kind, protoreflect.Sint64Kind:
			return true
		}
	}
	return false
}
