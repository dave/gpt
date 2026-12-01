package vnxbuild

import (
	"encoding/json"
	"fmt"
	"regexp"
)

// phraseCallRe finds a call of the summary template's phrase function t:
// `{{t "key"}}`, `(t "key")` or `| t`.
var phraseCallRe = regexp.MustCompile(`(\{\{-?|\(|\|)\s*t(\s|-?\}\}|\))`)

// checkNoTypePhrases (#1241) refuses a data type that uses phrases: a
// `strings` table or a `t` call in its summary. A beta tester can neither
// make phrases in the app nor learn them from viatrail.app/vnx, so a sample
// must not use them (Dave, 2026-11-24). It reads the encoded bytes, the bytes
// written, and returns how many types it checked. A document with no
// app.viatrail.datatypes key passes (test fixtures, the synthetic documents);
// a key of the wrong shape is an error.
func checkNoTypePhrases(encoded []byte) (int, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &top); err != nil {
		return 0, fmt.Errorf("reading the document for the phrases check (#1241): %w", err)
	}
	raw, ok := top[datatypesKey]
	if !ok {
		return 0, nil
	}
	var entries []struct {
		Types []map[string]json.RawMessage `json:"types"`
	}
	if err := json.Unmarshal(raw, &entries); err != nil {
		return 0, fmt.Errorf("%s is not a list of entries with types (#1241): %w", datatypesKey, err)
	}
	n := 0
	for i, e := range entries {
		for j, typ := range e.Types {
			var name string
			if err := json.Unmarshal(typ["datatype"], &name); err != nil || name == "" {
				return n, fmt.Errorf("%s entry %d type %d has no datatype (#1241)", datatypesKey, i, j)
			}
			if s, ok := typ["summary"]; ok {
				var src string
				if err := json.Unmarshal(s, &src); err != nil {
					return n, fmt.Errorf("the data type %s has a summary that is not a string (#1241): %w", name, err)
				}
				// The app compiles the summary (Viatrail's sample checks do
				// too); this checks only that it calls no phrase.
				if phraseCallRe.MatchString(src) {
					return n, fmt.Errorf("the data type %s has a summary that calls t: a sample uses no phrases (#1241)", name)
				}
			}
			if _, ok := typ["strings"]; ok {
				return n, fmt.Errorf("the data type %s has a strings table: a sample uses no phrases (#1241)", name)
			}
			n++
		}
	}
	return n, nil
}
