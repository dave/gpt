package vnxbuild

import (
	"strings"

	"github.com/dave/vnx/go/pkg/vnx"
)

// withNote is recs with text first, as a Note record; blank text adds none.
// Viatrail items have no notes field: a description is a Note record (spec
// 31), and the core has none since vnx a9eadff. The build gives an item its
// own notes (a point's marks in words, a section's notes) when it makes the
// item; placeNotes then adds each hiker's note on a point, route or town as
// a Note record of its own, after the item's records, so the item's own notes
// stay first.
func withNote(text string, recs []vnx.Record) []vnx.Record {
	if strings.TrimSpace(text) == "" {
		return recs
	}
	return append([]vnx.Record{rec(typeNote, map[string]any{"text": text})}, recs...)
}
