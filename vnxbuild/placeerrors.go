package vnxbuild

import (
	"fmt"
	"sort"
)

// The build reports each placement error and does not fail on one (audit
// C1): the notes are placed where the reading allows, and Viatrail's own
// checks hold the list to the errors they know about.

// placeError is a note placement could not put where its reading says.
type placeError struct {
	Codes  string // the unit's sections, "07", "05/06"
	Unit   string // the unit's key
	Title  string // the note's title
	Kind   string // the cause: "unknown route", "far place", "no stretch: …"
	Detail string // the cause with its numbers, and where the note went
}

func (e placeError) String() string {
	return fmt.Sprintf("GPT%s unit %s note %q: %s: %s", e.Codes, e.Unit, e.Title, e.Kind, e.Detail)
}

// line is the error as one tab-separated line: the section, the note's title
// and the cause.
func (e placeError) line() string {
	return "GPT" + e.Codes + "\t" + e.Title + "\t" + e.Kind
}

// placeErrorLines is errs as lines, sorted, one each.
func placeErrorLines(errs []placeError) []string {
	out := make([]string, 0, len(errs))
	for _, e := range errs {
		out = append(out, e.line())
	}
	sort.Strings(out)
	return out
}
