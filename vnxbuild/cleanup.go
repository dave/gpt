package vnxbuild

import (
	"regexp"
	"strings"

	"github.com/dave/vnx/go/pkg/vnx"
)

// The GPT codes of a point (its track group and kilometre, a town's section
// list, an Important Information point's leading codes) are dropped (#889,
// Dave 2026-11-16). They stay out of the notes (#161, Dave 2026-11-02): notes
// that held only "GPT06, km 48.3" showed as empty note rows, for example on
// the Timeline. The build counts such notes; there must be none.

// importantCodeRe is a leading track code of an Important Information name:
// "GPT03-04", "GPT37H-01A", "GPT02".
var importantCodeRe = regexp.MustCompile(`^GPT([0-9]{2}[HP]?(?:-[0-9A-Z]+)?)`)

// cleanupCounts are #161's counts over a build: section points and library
// waypoints whose own notes hold only codes (want 0), and the highlights. A
// highlight carries records and, on a route, its name (#172, #895): the
// format has no notes or style for one to carry.
//
// The own notes are counted as each point is made (ownNotes): once they are
// a Note record, nothing tells them from the other Note records a point
// holds, such as an Important Information note, which names its route
// ("GPT02 regular route").
type cleanupCounts struct {
	CodeOnlyNotes int
	Highlights    int
}

// ownNotes is withNote for a point's own notes, counted in c when they hold
// only codes.
func (c *cleanupCounts) ownNotes(notes string, recs []vnx.Record) []vnx.Record {
	if codeOnlyNotes(notes) {
		c.CodeOnlyNotes++
	}
	return withNote(notes, recs)
}

func countHighlights(doc *vnx.Document) int {
	n := 0
	for _, net := range doc.Networks {
		n += len(net.Highlights)
	}
	return n
}

// codeLineRe is notes that are only a section point's old code line:
// "GPT06, km 48.3" or "GPT10, #1".
var codeLineRe = regexp.MustCompile(`^GPT[0-9A-Z-]+, (?:km [0-9.+]+|#[0-9]+)$`)

// codeOnlyNotes reports whether notes hold nothing but GPT codes, in any
// form the sample used to write: "GPTxx, km N", "GPTxx, #n", "Resupply for
// GPTxx, …", or an Important Information point's raw name, with its braces
// ("GPT02: Emergency Exit {02}") or with only a leading code ("GPT02:
// Emergency Exit"). The build counts them; there must be none.
func codeOnlyNotes(notes string) bool {
	n := strings.TrimSpace(notes)
	switch {
	case n == "":
		return false
	case strings.HasPrefix(n, "Resupply for "): // its own line, with or without trail notes after
		return true
	case strings.Contains(n, "\n"):
		return false
	case codeLineRe.MatchString(n):
		return true
	}
	return trailingGroupsRe.MatchString(n) || importantCodeRe.MatchString(n)
}
