package vnxbuild

import (
	"strings"

	"github.com/dave/vnx/go/pkg/vnx"
)

// withNote is recs with a Note record of text first; empty text adds none.
func withNote(text string, recs []vnx.Record) []vnx.Record {
	if strings.TrimSpace(text) == "" {
		return recs
	}
	return append([]vnx.Record{rec(typeNote, map[string]any{"text": text})}, recs...)
}
