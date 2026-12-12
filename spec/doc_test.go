package spec

import (
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// TestReferenceDocumentsEveryField keeps the spec reference honest: every JSON
// field name declared by a spec struct must appear in the reference page in
// backticks. The struct tags are the source of truth, so a new field fails the
// test until the page documents it.
func TestReferenceDocumentsEveryField(t *testing.T) {
	doc, err := os.ReadFile("../site/content/docs/specs/reference.md")
	if err != nil {
		t.Fatalf("read reference.md: %v", err)
	}
	text := string(doc)

	var fields []string
	seenFields := map[string]bool{}
	seenTypes := map[reflect.Type]bool{}
	var walk func(reflect.Type)
	walk = func(typ reflect.Type) {
		for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Map {
			typ = typ.Elem()
		}
		if typ.Kind() != reflect.Struct || seenTypes[typ] {
			return
		}
		seenTypes[typ] = true
		for i := 0; i < typ.NumField(); i++ {
			field := typ.Field(i)
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			if name != "" && name != "-" && !seenFields[name] {
				seenFields[name] = true
				fields = append(fields, name)
			}
			walk(field.Type)
		}
	}
	walk(reflect.TypeOf(Spec{}))

	sort.Strings(fields)
	for _, name := range fields {
		if !strings.Contains(text, "`"+name+"`") {
			t.Errorf("reference.md does not document JSON field %q in backticks", name)
		}
	}
}
