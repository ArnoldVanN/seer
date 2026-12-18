package config

import (
	"reflect"
	"strings"
	"time"
)

// OmitDefaults zeroes the fields of v that apply would fill in with the same
// value anyway, so a file holds only what differs from the defaults. A field
// that prev sets is kept, since its file spells it out. Fields of structs in
// slices, like an endpoint's alerts, are checked one by one.
func OmitDefaults[T any](v *T, prev *T, apply func(*T)) {
	if apply == nil {
		return
	}
	rv := reflect.ValueOf(v).Elem()
	var pv reflect.Value
	if prev != nil {
		pv = reflect.ValueOf(prev).Elem()
	}
	// matters reports whether zeroing the field at path changes what apply
	// produces.
	matters := func(path func(reflect.Value) reflect.Value) bool {
		c := deepCopy(rv)
		f := path(c)
		want := deepCopy(f)
		f.SetZero()
		applied := c.Addr().Interface().(*T)
		apply(applied)
		return !reflect.DeepEqual(path(c).Interface(), want.Interface())
	}
	setInPrev := func(path func(reflect.Value) reflect.Value) bool {
		if !pv.IsValid() {
			return false
		}
		defer func() { _ = recover() }() // prev may have fewer slice elements
		return !path(pv).IsZero()
	}
	for i := range rv.NumField() {
		if !rv.Type().Field(i).IsExported() {
			continue
		}
		f := rv.Field(i)
		if f.Kind() == reflect.Slice && f.Type().Elem().Kind() == reflect.Struct {
			for j := range f.Len() {
				for k := range f.Index(j).NumField() {
					if !f.Type().Elem().Field(k).IsExported() || f.Index(j).Field(k).IsZero() {
						continue
					}
					path := func(s reflect.Value) reflect.Value { return s.Field(i).Index(j).Field(k) }
					if !matters(path) && !setInPrev(path) {
						f.Index(j).Field(k).SetZero()
					}
				}
			}
			continue
		}
		if f.IsZero() {
			continue
		}
		path := func(s reflect.Value) reflect.Value { return s.Field(i) }
		if !matters(path) && !setInPrev(path) {
			f.SetZero()
		}
	}
}

// deepCopy returns an addressable copy of v that shares no slices, maps or
// pointers with it.
func deepCopy(v reflect.Value) reflect.Value {
	out := reflect.New(v.Type()).Elem()
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				out.Field(i).Set(deepCopy(v.Field(i)))
			}
		}
	case reflect.Slice:
		if v.IsNil() {
			return out
		}
		out.Set(reflect.MakeSlice(v.Type(), v.Len(), v.Len()))
		for i := range v.Len() {
			out.Index(i).Set(deepCopy(v.Index(i)))
		}
	case reflect.Map:
		if v.IsNil() {
			return out
		}
		out.Set(reflect.MakeMapWithSize(v.Type(), v.Len()))
		for _, k := range v.MapKeys() {
			out.SetMapIndex(k, deepCopy(v.MapIndex(k)))
		}
	case reflect.Pointer:
		if v.IsNil() {
			return out
		}
		p := reflect.New(v.Type().Elem())
		p.Elem().Set(deepCopy(v.Elem()))
		out.Set(p)
	default:
		out.Set(v)
	}
	return out
}

// formatDuration writes d without trailing zero units: 1m, not 1m0s.
func formatDuration(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}
