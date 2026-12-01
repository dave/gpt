package vnxbuild

import (
	"regexp"
	"strings"
	"testing"

	"github.com/dave/vnx/go/pkg/vnx"
)

// keyNet is a network of arcs a1..aN, each walked by one highlight per
// records list in recs[i].
func keyNet(recs ...[][]vnx.Record) *vnx.Network {
	n := &vnx.Network{Name: "GPT99 test", Arcs: map[string]vnx.Arc{}}
	for i, hs := range recs {
		arc := "a" + string(rune('1'+i))
		n.Arcs[arc] = vnx.Arc{}
		for _, r := range hs {
			n.Highlights = append(n.Highlights, vnx.Highlight{Walk: []vnx.Pass{{Arc: arc}}, Data: r})
		}
	}
	return n
}

// keyRow is one row of a style key: `| [](viatrail-style:<kind>?<query>) | <label> |`.
var keyRow = regexp.MustCompile(`^\| \[\]\(viatrail-style:(line|marker)\?([^)]*)\) \| (.+) \|$`)

func terrain(t string) []vnx.Record {
	return []vnx.Record{rec(typeTerrain, map[string]any{"terrain": t})}
}

// TestNetworkMapKeyHasTheRowsOfItsLooks: a network's key has a row
// for each look its arcs draw, in key order, and no other; a look is
// predicted from all the records on an arc. The line rows come first, then
// a marker row for each custom type's marker (every custom type draws one),
// labelled by its type.
func TestNetworkMapKeyHasTheRowsOfItsLooks(t *testing.T) {
	approx := []vnx.Record{rec(gptVerificationType, map[string]any{"status": "approximate"})}
	for _, c := range []struct {
		name string
		net  *vnx.Network
		want []string // labels, in order
	}{
		{"a regular route", keyNet([][]vnx.Record{routeRecords("R")}), []string{"Regular route"}},
		{"an option on a lake, a regular route",
			keyNet([][]vnx.Record{routeRecords("O"), terrain("lake")}, [][]vnx.Record{routeRecords("R"), terrain("trail")}),
			[]string{"Regular route", "Option on water", "Option"}},
		{"an option over a regular route draws as the option",
			keyNet([][]vnx.Record{routeRecords("R"), routeRecords("O")}), []string{"Option", "Option"}},
		{"a regular route on a river", keyNet([][]vnx.Record{routeRecords("R"), terrain("river")}),
			[]string{"Paddling route"}},
		{"an approximate stretch draws dashes only",
			keyNet([][]vnx.Record{routeRecords("R"), approx}), []string{"Experimental, approximate or unverified", "Verification"}},
		{"an experimental stretch on a fjord",
			keyNet([][]vnx.Record{routeRecords("O"), terrain("fjord"), {rec(gptExperimentalType, nil)}}, [][]vnx.Record{routeRecords("O")}),
			[]string{"Option", "Experimental, approximate or unverified", "Experimental", "Option"}},
		{"a variant and an option share a row", keyNet([][]vnx.Record{routeRecords("O")}, [][]vnx.Record{{rec(gptVariantType, map[string]any{"mode": "both"})}}),
			[]string{"Option or variant", "Option", "Variant"}},
		{"a variant alone", keyNet([][]vnx.Record{{rec(gptVariantType, map[string]any{"mode": "both"})}}), []string{"Variant", "Variant"}},
		{"a one-way river draws dots over dashes",
			keyNet([][]vnx.Record{routeRecords("R"), terrain("river"), approx, {rec(gptOneWayType, nil)}}), []string{"One-way (downstream)", "One-way", "Verification"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			key, err := networkMapKey(c.net)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, line := range strings.Split(key, "\n") {
				if m := keyRow.FindStringSubmatch(line); m != nil {
					got = append(got, m[3])
				}
			}
			if strings.Join(got, "|") != strings.Join(c.want, "|") {
				t.Fatalf("rows %q, want %q\n%s", got, c.want, key)
			}
		})
	}
}

// TestNetworkMapKeyRefusesAnArcItCannotKey: an arc with no route,
// or a route class the key has no row for, is an error, not a missing row.
func TestNetworkMapKeyRefusesAnArcItCannotKey(t *testing.T) {
	for _, c := range []struct {
		name string
		net  *vnx.Network
		want string
	}{
		{"no route", keyNet([][]vnx.Record{terrain("trail")}), `arc "a1": no route`},
		// A field of the wrong type is an error, not a silent "".
		{"a terrain that is not a string", keyNet([][]vnx.Record{routeRecords("R"), {rec(typeTerrain, map[string]any{"terrain": 3})}}),
			`app.viatrail.terrain record's "terrain" is int`},
		{"a verification with no status", keyNet([][]vnx.Record{routeRecords("R"), {rec(gptVerificationType, nil)}}),
			`record has no "status"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := networkMapKey(c.net); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("%v, want an error with %q", err, c.want)
			}
		})
	}
}

// summitPoint is a network point with a summit tag: it draws the Summit
// type marker.
func summitPoint() vnx.Point {
	ele := 1200.0
	return vnx.Point{Name: "Cerro 99", At: vnx.Position{Lat: -45.605, Lon: -72.1, Ele: &ele},
		Data: []vnx.Record{rec(gptSummitType, nil)}}
}

// TestNetworkMarkRows: one row per marker look, the look a
// rule gives (Ford keeps the Crossing marker, Bridge changes it), labelled
// by the rule, looks two rules share joined, a type no rule changes by its
// label; in rule order.
func TestNetworkMarkRows(t *testing.T) {
	pt := func(recs ...vnx.Record) vnx.Point { return vnx.Point{Data: recs} }
	n := &vnx.Network{Name: "GPT99 test", Points: []vnx.Point{
		pt(rec(gptCrossingType, map[string]any{"kind": "bridge"})),
		pt(rec(gptCrossingType, map[string]any{"kind": "ford"})),
		pt(rec(gptRiverType, nil)),
		pt(rec(gptLakeType, nil)),
		pt(rec(gptSummitType, nil)),
		pt(rec(typeCamp, nil)),
	}}
	got, err := networkMarkRows(n)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"| [](viatrail-style:marker?icon=lucide:waves&hue=210&outline=circle) | Ford |",
		"| [](viatrail-style:marker?icon=lucide:milestone&hue=30&intensity=pale&outline=circle) | Bridge |",
		"| [](viatrail-style:marker?icon=lucide:mountain&hue=30&outline=circle) | Summit |",
		"| [](viatrail-style:marker?icon=lucide:droplets&hue=210&intensity=pale&outline=circle) | Lake or river |",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestMapKeyNoteStartsWithTheKey: the key is the top of the note,
// and the photo pass still finds the Wikiexplora link after it.
func TestMapKeyNoteStartsWithTheKey(t *testing.T) {
	key := "| | |\n|---|---|\n| [](viatrail-style:line?hue=0&intensity=intense) | Regular route |"
	notes := "Wikiexplora: [GPT07](" + wikiBase + "/GPT07)\n\nFrom the page."
	got := mapKeyNote(notes, key)
	if !strings.HasPrefix(got, key+"\n\n") {
		t.Fatalf("the note does not start with the key:\n%s", got)
	}
	if !strings.HasSuffix(got, notes) {
		t.Fatalf("the notes do not follow the key:\n%s", got)
	}
	if m := sectionLinkRe.FindStringSubmatch(got); m == nil || m[2] != "07" {
		t.Fatalf("sectionLinkRe does not find GPT07 below the key:\n%s", got)
	}
}

// TestMarkLookApplyRefusesWhatItCannotKey: a marker value of the
// wrong type or an unknown key is an error; darkness and outline are kept.
func TestMarkLookApplyRefusesWhatItCannotKey(t *testing.T) {
	var m markLook
	if err := m.apply(map[string]any{"darkness": "dark", "outline": "square"}); err != nil || m.Darkness != "dark" || m.Outline != "square" {
		t.Fatalf("%v %+v", err, m)
	}
	for _, mk := range []map[string]any{{"hue": "30"}, {"icon": 1}, {"boost": 1}} {
		if err := (&markLook{}).apply(mk); err == nil {
			t.Errorf("%v: no error", mk)
		}
	}
}
