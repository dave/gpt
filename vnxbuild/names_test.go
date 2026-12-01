package vnxbuild

import (
	"testing"

	"github.com/dave/gpt/globals"
	"github.com/dave/gpt/routedata"
)

// The short name and the notes (the marks in words only): the track group
// and kilometre are dropped, never written to the notes.
func TestSectionPointName(t *testing.T) {
	for _, tc := range []struct {
		raw, name, notes string
		ele              float64
	}{
		{"Water, Camp {06} [48.3/1837]", "Water, Camp", "", 1837},
		{"Puesto {06} [45.7/1887] (Don Victor)", "Puesto (Don Victor)", "", 1887},
		{"Camp $ {06-A} [0.1/647]", "Camp", "Camp: costs money", 647},
		{"Lodging $$$ {03-A} [6.3/746] (Hotel Termas de Cauquenes)", "Lodging (Hotel Termas de Cauquenes)",
			"Lodging: costs money, high price", 746},
		{"Camp $, River {17P-A} [2.7/208]", "Camp, River", "Camp: costs money", 208},
		{"Camp, Puesto ? {01-03C} [2.8/1424]", "Camp, Puesto", "Puesto: not confirmed", 1424},
		{"Buildings, Lodging ? {06} [77.0+0.2/916] (Los Cipreces, rarely used workers accomodation)",
			"Buildings, Lodging (Los Cipreces, rarely used workers accomodation)", "Lodging: not confirmed", 916},
		{"Pass {10} [#1/2251]", "Pass", "", 2251},
		{"Camp {37H-01A} [3.0/120]", "Camp", "", 120},
	} {
		name, notes, ele, err := sectionPointName(tc.raw)
		if err != nil {
			t.Errorf("%q: %v", tc.raw, err)
			continue
		}
		if name != tc.name || notes != tc.notes || ele != tc.ele {
			t.Errorf("%q: %q, %q, %v; want %q, %q, %v", tc.raw, name, notes, ele, tc.name, tc.notes, tc.ele)
		}
	}
	// A section waypoint with no track group or kilometre is not one the
	// source writes: an error, though the codes are dropped.
	for _, raw := range []string{"Camp", "Camp {06} [1.0/high]", "Camp $? {06} [1.0/100]", "$ {06} [1.0/100]",
		"Camp {} [1.0/100]", "Camp {06} [/100]", "Camp { } [ /100]"} {
		if _, _, _, err := sectionPointName(raw); err == nil {
			t.Errorf("%q: no error", raw)
		}
	}
}

func TestLibraryNames(t *testing.T) {
	for raw, want := range map[string]string{
		"GPT03-04 Sobo: Descent with faster access to water {03}":                       "Descent with faster access to water",
		"GPT08-05D: Nobo: Only traversable when lake level is low {08}":                 "Only traversable when lake level is low",
		"GPT42-03 Low Wind Route: Do NOT attempt when very windy. {42}":                 "Low Wind Route: Do NOT attempt when very windy.",
		"GPT70: Danger: Hydro power station causes sudden changes of river level. {70}": "Danger: Hydro power station causes sudden changes of river level.",
		"Sobo: Exit Only {18}":                    "Exit Only",
		"Agressive Pehuenche When Drunk {09, 10}": "Agressive Pehuenche When Drunk",
		"Dangerous River Crossing":                "Dangerous River Crossing",
		"Pehuenche Extortioner: Avoid! {10}":      "Pehuenche Extortioner: Avoid!",
	} {
		got, err := importantName(raw)
		if err != nil || got != want {
			t.Errorf("important %q: %q, %v; want %q", raw, got, err, want)
		}
	}
	if _, err := importantName("GPT02: {02}"); err == nil {
		t.Error("important information with no text: no error")
	}
	name, err := resupplyName("Cameron {60P, 61, 62}")
	if err != nil || name != "Cameron" {
		t.Errorf("resupply: %q, %v", name, err)
	}
	if _, err := resupplyName("Cameron"); err == nil {
		t.Error("resupply with no sections: no error")
	}
	if name, notes := geographicName("Laguna Tronador ?"); name != "Laguna Tronador" || notes != "Name not confirmed" {
		t.Errorf("geographic: %q, %q", name, notes)
	}
	if name, notes := geographicName("Rio Prat"); name != "Rio Prat" || notes != "" {
		t.Errorf("geographic: %q, %q", name, notes)
	}
}

func TestHighlightName(t *testing.T) {
	section := &routedata.Section{Key: globals.SectionKey{Number: 7}, Name: "Laguna Dial"}
	for _, tc := range []struct {
		key       routedata.RouteKey
		name, opt string
		want      string
	}{
		{routedata.RouteKey{Required: globals.REGULAR}, "", "", "Laguna Dial"},
		{routedata.RouteKey{Required: globals.REGULAR, Direction: "N"}, "", "", "Laguna Dial northbound"},
		{routedata.RouteKey{Required: globals.OPTIONAL, Option: 2, Variant: "G"}, "", "", "Option 2 G"},
		{routedata.RouteKey{Required: globals.OPTIONAL, Option: 5}, "", "Ferry", "Option 5 (Ferry)"},
		{routedata.RouteKey{Required: globals.OPTIONAL, Variant: "A"}, "Seno Ventisquiero", "", "Variant A (Seno Ventisquiero)"},
		{routedata.RouteKey{Required: globals.OPTIONAL, Alternatives: true, AlternativesIndex: 1}, "", "", "Hiking alternatives 1"},
		{routedata.RouteKey{Required: globals.OPTIONAL, Alternatives: true, Direction: "S", AlternativesIndex: 2}, "", "", "Southbound hiking alternatives 2"},
	} {
		r := &routedata.Route{Section: section, Key: tc.key, Name: tc.name, Option: tc.opt}
		if got := highlightName(r); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.key, got, tc.want)
		}
	}
}
