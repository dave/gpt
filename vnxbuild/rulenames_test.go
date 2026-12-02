package vnxbuild

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// itemMarkers is an app.viatrail.style.marker.item record with one entry:
// item kind kind's marker. No GPT rule sets an item marker since (its
// tag rules became type rules); the rule-name and sample-check tests still
// build one.
func itemMarkers(kind string, marker look) map[string]any {
	return markersRec(typeStyleItemMarkers, []any{map[string]any{"type": kind, "marker": map[string]any(marker)}})
}

// The effect is every value a rule's style records set, in short words,
// line then card then markers; a value with no word is an error, never a
// fallback word.
func TestRuleEffect(t *testing.T) {
	r := func(recs ...map[string]any) map[string]any { return gRule("x", nil, nil, recs...) }
	crossing := look{"icon": "lucide:waves", "hue": 210, "intensity": "normal", "outline": "circle"}
	for _, c := range []struct {
		name string
		rule map[string]any
		want string
	}{
		{"line only", r(lineRec(look{"hue": 285})), "purple line"},
		{"line and card", r(
			lineRec(look{"hue": 0, "intensity": "intense", "width": 4, "casing": "dark", "stripe": "none", "show-name": "no"}),
			cardRec(look{"show-card": "yes"}),
		), "bright red line, no stripe, dark casing, no name, card"},
		{"marker and importance", r(
			cardRec(look{"importance": 3}),
			dataMarkers("com.wikiexplora.gpt.crossing", crossing, look{"marker-type": "primary"}),
		), "importance +3, blue wading icon"},
		{"item marker", r(itemMarkers("waypoint", look{"icon": "lucide:bus"})), "bus icon"},
		{"stripe only", r(lineRec(look{"stripe": "dots"})), "dotted line"},
		{"name only", r(lineRec(look{"show-name": "yes"})), "name"},
		{"thin", r(lineRec(look{"width": 2})), "thin line"},
		{"thick", r(lineRec(look{"width": 6})), "thick line"},
		{"hidden marker with a boost", r(dataMarkers("com.wikiexplora.gpt.crossing", look{}, look{"marker-type": "none", "boost": 2})), "no marker, +2 boost"},
		// a data mark with no icon keeps its type's marker, so it is
		// named by what it changes.
		{"data mark, intensity only", r(
			cardRec(look{"importance": -2}),
			dataMarkers("com.wikiexplora.gpt.junction", look{"intensity": "pale"}, nil),
		), "importance -2, pale marker"},
		{"data mark, bright", r(dataMarkers("com.wikiexplora.gpt.pass", look{"intensity": "intense"}, nil)), "bright marker"},
		{"negative boost", r(dataMarkers("com.wikiexplora.gpt.crossing", look{}, look{"marker-type": "none", "boost": -1})), "no marker, -1 boost"},
	} {
		got, err := ruleEffect(c.rule)
		if err != nil || got != c.want {
			t.Errorf("%s: %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	markerType := markersRec(typeStyleItemMarkers, []any{map[string]any{"type": "waypoint", "marker-type": "none"}})
	behaviour := r(cardRec(look{"importance": 1}))
	behaviour["behaviour"] = styleRec(typeBehaviour, map[string]any{"selectable": "yes"})
	for name, rule := range map[string]map[string]any{
		"unknown hue":                   r(lineRec(look{"hue": 99})),
		"unknown line key":              r(lineRec(look{"opacity": 0.5})),
		"a line priority":               r(lineRec(look{"priority": 1})),
		"unknown card key":              r(cardRec(look{"halo": "yes"})),
		"a behaviour":                   behaviour,
		"unknown icon":                  r(itemMarkers("waypoint", look{"icon": "lucide:unicorn", "hue": 0})),
		"marker-type on an item marker": r(markerType),
		"a fill record":                 r(styleRec(typeStyleFill, map[string]any{"hue": 0})),
		"two line records":              r(lineRec(look{"hue": 0}), lineRec(look{"width": 2})),
		"a rule setting nil":            r(),
		"an item mark, no icon":         r(itemMarkers("waypoint", look{"intensity": "pale"})),
		"a data mark, no change":        r(dataMarkers("com.wikiexplora.gpt.crossing", look{"outline": "circle"}, nil)),
	} {
		if got, err := ruleEffect(rule); err == nil {
			t.Errorf("%s: %q, no error", name, got)
		}
	}
}

// Every shipped GPT rule name, set by set, as the lead reviewed them:
// testdata/gpt_line_rule_names.txt and gpt_waypoint_rule_names.txt. A change
// to a rule's style changes its name, so the list changes with it, on purpose.
func TestGPTRuleNamesGolden(t *testing.T) {
	lines, waypoints, _, err := gptRuleSets()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, set := range []struct {
		file  string
		rules []any
	}{{"testdata/gpt_line_rule_names.txt", lines}, {"testdata/gpt_waypoint_rule_names.txt", waypoints}} {
		b, err := os.ReadFile(set.file)
		if err != nil {
			t.Fatal(err)
		}
		want := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
		var got []string
		for _, r := range set.rules {
			name := r.(map[string]any)["name"].(string)
			if seen[name] {
				t.Errorf("duplicate name %q", name)
			}
			seen[name] = true
			got = append(got, name)
		}
		if len(got) != len(want) {
			t.Errorf("%s: %d rules, golden has %d", set.file, len(got), len(want))
		}
		for i := 0; i < len(got) && i < len(want); i++ {
			if got[i] != want[i] {
				t.Errorf("%s rule %d: %q, golden %q", set.file, i+1, got[i], want[i])
			}
		}
	}
}

// Each GPT line property has one owner, except that the later Paddling rule
// overrides route hue on wet terrain, the later One-way rule overrides the
// dashes' stripe, and the Display options Terrain rules, last, override the
// hue when Line style is Terrain (each on its own land terrain, so
// disjoint from each other). Two rules are disjoint only when each
// tests the same data field "is" a different value, or each tests a
// different route type present (Regular route, Option and Variant: a route
// highlight has one route type).
func TestGPTLineRulesOwnOnePropertyEach(t *testing.T) {
	rules, _, err := gptRules()
	if err != nil {
		t.Fatal(err)
	}
	type lineRule struct {
		name  string
		items map[string]bool
		conds []any
		line  map[string]any
	}
	var lines []lineRule
	for _, x := range rules {
		r := x.(map[string]any)
		l, ok, err := ruleRecord(r, typeStyleLine)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			continue
		}
		items := map[string]bool{}
		for _, it := range r["item-types"].([]any) {
			items[it.(string)] = true
		}
		conds, _ := r["conditions"].([]any)
		lines = append(lines, lineRule{r["name"].(string), items, conds, l})
	}
	isValue := func(conds []any) (string, any, bool) {
		// A Display options condition (on the value, not on the item) does
		// not tell two rules apart: leave it out.
		var own []any
		for _, x := range conds {
			if x.(map[string]any)["field"] != "value" {
				own = append(own, x)
			}
		}
		conds = own
		if len(conds) != 1 {
			return "", nil, false
		}
		c := conds[0].(map[string]any)
		if c["operator"] != "is" {
			return "", nil, false
		}
		return fmt.Sprint(c["type"], "/", c["data-field"]), c["operand"], true
	}
	disjoint := func(a, b lineRule) bool {
		shared := false
		for it := range a.items {
			if b.items[it] {
				shared = true
			}
		}
		if !shared {
			return true
		}
		if ta, tb := routeTypeOf(a.conds), routeTypeOf(b.conds); ta != "" && tb != "" && ta != tb {
			return true
		}
		fa, va, oka := isValue(a.conds)
		fb, vb, okb := isValue(b.conds)
		return oka && okb && fa == fb && va != vb
	}
	for i := range lines {
		for j := i + 1; j < len(lines); j++ {
			a, b := lines[i], lines[j]
			if disjoint(a, b) {
				continue
			}
			for _, k := range []string{"hue", "width", "intensity", "stripe"} {
				_, inA := a.line[k]
				_, inB := b.line[k]
				if k == "hue" && strings.HasPrefix(b.name, "Paddling → ") && routeTypeOf(a.conds) != "" {
					continue
				}
				// Line style Terrain outranks the route hue and Paddling, on
				// purpose, only when the value says Terrain: it is last.
				if k == "hue" && strings.HasPrefix(b.name, "Display options: Line style Terrain, ") &&
					!strings.HasPrefix(a.name, "Display options: ") {
					continue
				}
				if k == "stripe" && strings.HasPrefix(b.name, "One-way → ") &&
					strings.HasPrefix(a.name, "Experimental, approximate or unverified route → ") {
					continue
				}
				if inA && inB {
					t.Errorf("%q and %q both set the line's %s", a.name, b.name, k)
				}
			}
		}
	}
	if len(lines) == 0 {
		t.Fatal("no line rules found")
	}
}

// routeTypeOf is the route type a rule's one condition tests present, or "".
func routeTypeOf(conds []any) string {
	if len(conds) != 1 {
		return ""
	}
	c := conds[0].(map[string]any)
	t, _ := c["type"].(string)
	if c["operator"] != "present" || !slices.Contains(routeClasses, t) {
		return ""
	}
	return t
}
