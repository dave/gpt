package vnxbuild

import (
	"testing"

	"github.com/dave/vnx/go/pkg/vnx"
)

// TestWithNote: an item's notes become a Note record, first in its data;
// blank notes become none (spec 31).
func TestWithNote(t *testing.T) {
	got := withNote("Shop open", []vnx.Record{rec(typeSettlement, nil)})
	if len(got) != 2 || got[0].Type != typeNote || got[0].Body["text"] != "Shop open" || got[1].Type != typeSettlement {
		t.Errorf("records %+v, want a Note first, then the settlement", got)
	}
	if got := withNote("  ", nil); len(got) != 0 {
		t.Errorf("blank notes gave %+v, want no record", got)
	}
	if got := noteRecordTexts(withNote("Ford", nil)); len(got) != 1 || got[0] != "Ford" {
		t.Errorf("note texts %q, want [Ford]", got)
	}
}
