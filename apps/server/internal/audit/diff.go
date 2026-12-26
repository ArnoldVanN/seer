package audit

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"github.com/ArnoldVanN/argus/apps/server/ent/schema"
)

// Diff lists the fields that differ between two definitions, by dotted path.
// Nested objects are compared field by field and lists as a whole. A nil
// definition has no fields, so creating or deleting an item lists every field
// it has. Fields matching a pattern of redact report only that they changed.
// A pattern's "*" matches any one path segment, and patterns ignore case.
//
// Versions hold, by path, what a field's value hides: the versions of the
// secrets it references, or the credentials stripped from its URL. A field
// whose hidden part changed counts as changed, and reports only that.
func Diff(before, after map[string]any, beforeVersions, afterVersions map[string]string, redact []string) []schema.AuditChange {
	old, cur := map[string]any{}, map[string]any{}
	flatten("", before, old)
	flatten("", after, cur)
	var paths []string
	for p := range old {
		paths = append(paths, p)
	}
	for p := range cur {
		if _, ok := old[p]; !ok {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	// A secret changes without its reference when the field keeps the same
	// value, so only fields in both definitions compare versions.
	resealed := func(p string) bool {
		_, inOld := old[p]
		_, inCur := cur[p]
		return inOld && inCur && beforeVersions[p] != afterVersions[p]
	}
	var out []schema.AuditChange
	for _, p := range paths {
		// A field a definition omits and one it sets to its zero value are
		// the same setting.
		if empty(old[p]) && empty(cur[p]) {
			continue
		}
		a, b := encode(zeroFor(old[p], cur[p])), encode(zeroFor(cur[p], old[p]))
		same := bytes.Equal(a, b)
		if same && !resealed(p) {
			continue
		}
		if same || redacted(p, redact) {
			out = append(out, schema.AuditChange{Field: p, Redacted: true})
			continue
		}
		out = append(out, schema.AuditChange{Field: p, Old: a, New: b})
	}
	return out
}

func flatten(prefix string, v any, out map[string]any) {
	if m, ok := v.(map[string]any); ok {
		for k, x := range m {
			p := k
			if prefix != "" {
				p = prefix + "." + k
			}
			flatten(p, x, out)
		}
		return
	}
	if prefix == "" || v == nil {
		return
	}
	out[prefix] = v
}

// zeroFor returns v, or for a field the definition omits, the zero value of
// the other side's type, since an omitted bool is false and not unset.
func zeroFor(v, other any) any {
	if v != nil {
		return v
	}
	switch other.(type) {
	case bool:
		return false
	case float64:
		return float64(0)
	}
	return nil
}

func empty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case bool:
		return !x
	case float64:
		return x == 0
	case []any:
		return len(x) == 0
	}
	return false
}

func encode(v any) json.RawMessage {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

func redacted(path string, patterns []string) bool {
	segs := strings.Split(strings.ToLower(path), ".")
	for _, p := range patterns {
		want := strings.Split(strings.ToLower(p), ".")
		if len(want) > len(segs) {
			continue
		}
		match := true
		for i, w := range want {
			if w != "*" && w != segs[i] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// toMap turns a definition into the generic form Diff compares.
func toMap(v any) (map[string]any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return rawMap(b)
}

func rawMap(b []byte) (map[string]any, error) {
	m := map[string]any{}
	if len(b) == 0 {
		return m, nil
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}
