package providers

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
)

// checkExactKeys reports the first key of fields (in sorted order, so the
// error is deterministic) that is not exactly the json name of a field of
// the struct dst points to. encoding/json matches object keys to fields
// case-insensitively, so without this check {"baseURL":…} would silently
// set BaseURL and "unknown keys are an error" (Account.Config) would not
// hold. dst values that are not a pointer to a struct (a map, any) accept
// every key; the decoder then decides.
func checkExactKeys(fields map[string]json.RawMessage, dst any) error {
	t := reflect.TypeOf(dst)
	if t == nil || t.Kind() != reflect.Pointer || t.Elem().Kind() != reflect.Struct {
		return nil
	}
	names := jsonNames(t.Elem())
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		if _, ok := names[key]; ok {
			continue
		}
		var match []string
		for name := range names {
			if strings.EqualFold(name, key) {
				match = append(match, name)
			}
		}
		if len(match) > 0 {
			return fmt.Errorf("unknown field %q (keys are case-sensitive: did you mean %q?)", key, slices.Min(match))
		}
		return fmt.Errorf("unknown field %q", key)
	}
	return nil
}

// jsonNameCache maps a struct reflect.Type to its json names (map[string]struct{}).
var jsonNameCache sync.Map

// jsonNames returns the object keys encoding/json decodes into the fields of
// struct type t: the tag name, or the Go name of an untagged exported field;
// fields of untagged embedded structs are promoted; fields tagged "-" and
// unexported fields are skipped.
func jsonNames(t reflect.Type) map[string]struct{} {
	if v, ok := jsonNameCache.Load(t); ok {
		return v.(map[string]struct{})
	}
	names := map[string]struct{}{}
	collectJSONNames(t, names, map[reflect.Type]bool{})
	jsonNameCache.Store(t, names)
	return names
}

func collectJSONNames(t reflect.Type, names map[string]struct{}, seen map[reflect.Type]bool) {
	if seen[t] {
		return
	}
	seen[t] = true
	for i := range t.NumField() {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if f.Anonymous && name == "" {
			ft := f.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				collectJSONNames(ft, names, seen)
				continue
			}
		}
		if !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		names[name] = struct{}{}
	}
}
