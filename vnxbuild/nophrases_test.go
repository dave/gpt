package vnxbuild

import (
	"encoding/json"
	"strings"
	"testing"
)

func phrasesDoc(t *testing.T, typ map[string]any) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{datatypesKey: []any{map[string]any{"types": []any{typ}}}})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestNoTypePhrases (#1241): a summary that calls t, in any of the
// template's forms, or a strings table, is refused; the GPT entry passes.
func TestNoTypePhrases(t *testing.T) {
	for _, c := range []struct {
		name string
		typ  map[string]any
		want string
	}{
		{"a plain summary", map[string]any{"datatype": "x.a", "summary": `{{option "mode"}}`}, ""},
		{"a word with a t in it", map[string]any{"datatype": "x.a", "summary": `{{if .tent}}tent{{end}}`}, ""},
		{"t called", map[string]any{"datatype": "x.a", "summary": `{{t "k"}}`}, "calls t"},
		{"t piped", map[string]any{"datatype": "x.a", "summary": `{{"k" | t}}`}, "calls t"},
		{"t in brackets", map[string]any{"datatype": "x.a", "summary": `{{printf "%s" (t "k")}}`}, "calls t"},
		{"a strings table", map[string]any{"datatype": "x.a", "strings": map[string]any{}}, "strings table"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := checkNoTypePhrases(phrasesDoc(t, c.typ))
			if c.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("%v, want %q", err, c.want)
			}
		})
	}
	b, err := json.Marshal(map[string]any{datatypesKey: []any{gptDatatypeEntry(gptFolder)}})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := checkNoTypePhrases(b); err != nil || n == 0 {
		t.Fatalf("the GPT entry: %d types, %v", n, err)
	}
}
