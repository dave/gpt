package vnxbuild

import (
	"strings"
	"testing"
)

// TestEveryCustomTypeHasAMarker: the app draws every custom type's marker,
// so each GPT custom type (the highlight types too) carries its own, with
// the icon and hue of gptTypeMarkers; an extended built-in carries none.
func TestEveryCustomTypeHasAMarker(t *testing.T) {
	want := map[string]map[string]any{
		gptOptionType:       {"icon": "lucide:git-branch", "hue": 250},
		gptVariantType:      {"icon": "lucide:git-fork", "hue": 320},
		gptExperimentalType: {"icon": "lucide:flask-conical", "hue": 175},
		gptOneWayType:       {"icon": "lucide:arrow-right", "hue": 95},
		gptVerificationType: {"icon": "lucide:badge-check", "hue": 345},
	}
	types, ok := gptDatatypeEntry(gptFolder)["types"].([]any)
	if !ok {
		t.Fatal("the entry has no types list")
	}
	custom := 0
	for _, x := range types {
		m, ok := x.(map[string]any)
		if !ok {
			t.Fatalf("type %T", x)
		}
		id, _ := m["datatype"].(string)
		mk, has := m["marker"].(map[string]any)
		if strings.HasPrefix(id, "app.viatrail.") {
			if has {
				t.Errorf("built-in %s carries a marker", id)
			}
			continue
		}
		custom++
		if !has {
			t.Errorf("custom type %s has no marker", id)
			continue
		}
		if w, ok := want[id]; ok && (mk["icon"] != w["icon"] || mk["hue"] != w["hue"]) {
			t.Errorf("%s marker %v, want %v", id, mk, w)
		}
	}
	if custom < len(want) {
		t.Errorf("%d custom types, want at least %d", custom, len(want))
	}
}
