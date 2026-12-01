package vnxbuild

// The map key at the top of each network's note (#1262, plan
// features/samples/gpt-style-key-plan.md; Dave, B-518: at the top, and with
// the custom type markers): a table of the line looks the network's routes
// draw and the markers its custom types draw (markkey.go), one row per
// look, with a plain label. The builder writes only the rows of the looks
// the network draws (networkMapKey). Viatrail's sample checks hold each key
// to the map the app draws.

import (
	"fmt"
	"sort"
	"strings"

	"github.com/dave/vnx/go/pkg/vnx"
)

// keyLook is one look of the key, in key order.
type keyLook int

const (
	keyRegular keyLook = iota
	keyOption
	keyRegularWater
	keyOptionWater
	keyDashes
	keyDots
)

// keyRows is each look's row. The values are those the "GPT lines" rules
// fold (gptrules.go): a regular route red and intense on the network line's
// width 4, an option red and normal at width 2, blue (210) on fjord, lake or
// river terrain. Dashes stand for an experimental, approximate or unverified
// stretch on any route, dots for a one-way water stretch (Dave, Q-615): one
// thin red row each, which checkStyleKey matches by its stripe alone, both
// ways. "{alt}" is "Option", "Variant" or "Option or variant", as the
// network has them (an Option and a Variant draw alike).
//
// The viatrail-style: scheme (here and in markkey.go's markLook.row) is the
// Viatrail app's swatch link: the app draws each row's look as a sample.
// It is kept as data in the note text (N6, lead ruling 2026-12-02); vnx
// itself does not name it.
var keyRows = [...]string{
	keyRegular:      "| [](viatrail-style:line?hue=0&intensity=intense) | Regular route |",
	keyOption:       "| [](viatrail-style:line?hue=0&width=2) | {alt} |",
	keyRegularWater: "| [](viatrail-style:line?hue=210&intensity=intense) | Paddling route |",
	keyOptionWater:  "| [](viatrail-style:line?hue=210&width=2) | {alt} on water |",
	keyDashes:       "| [](viatrail-style:line?hue=0&width=2&stripe=dashes) | Experimental, approximate or unverified |",
	keyDots:         "| [](viatrail-style:line?hue=0&width=2&stripe=dots) | One-way (downstream) |",
}

// mapKeyNote is notes with key first, before the Wikiexplora link and
// every trail note (Dave, B-518). The key has no heading: its empty table
// header row is hidden by the apps.
func mapKeyNote(notes, key string) string {
	return key + "\n\n" + notes
}

// networkMapKey is the key table of the looks n's arcs draw, predicted from
// the records of every highlight on each arc, as the fold lays them
// (checkRouteLines): dots if any highlight there is one-way (the One-way
// rule is last); else dashes if any is experimental, approximate or
// unverified; else the option's look if an Option or Variant is there (their
// rules come after the Regular one, so they are on top), else the regular
// route's; blue if any highlight there is on water. The build's highlights
// walk whole arcs, so an arc is one piece. An arc with no route is an error:
// the key would miss its look.
func networkMapKey(n *vnx.Network) (string, error) {
	type arcData struct{ regular, option, variant, wet, dashed, dotted bool }
	arcs := map[string]*arcData{}
	for a := range n.Arcs {
		arcs[a] = &arcData{}
	}
	for _, h := range n.Highlights {
		var hd arcData
		for _, r := range h.Data {
			switch r.Type {
			case typeRoute:
				hd.regular = true
			case gptOptionType:
				hd.option = true
			case gptVariantType:
				hd.variant = true
			case gptOneWayType:
				hd.dotted = true
			case typeTerrain:
				t, err := bodyString(r, "terrain")
				if err != nil {
					return "", fmt.Errorf("network %q: highlight %q: %w", n.Name, h.Name, err)
				}
				hd.wet = hd.wet || t == "fjord" || t == "lake" || t == "river"
			case gptVerificationType:
				s, err := bodyString(r, "status")
				if err != nil {
					return "", fmt.Errorf("network %q: highlight %q: %w", n.Name, h.Name, err)
				}
				hd.dashed = hd.dashed || s == "approximate" || s == "investigation"
			case gptExperimentalType:
				hd.dashed = true
			}
		}
		for _, p := range h.Walk {
			a, ok := arcs[p.Arc]
			if !ok {
				return "", fmt.Errorf("network %q: highlight %q walks arc %q, which the network does not have", n.Name, h.Name, p.Arc)
			}
			a.regular = a.regular || hd.regular
			a.option = a.option || hd.option
			a.variant = a.variant || hd.variant
			a.wet = a.wet || hd.wet
			a.dashed = a.dashed || hd.dashed
			a.dotted = a.dotted || hd.dotted
		}
	}
	var names []string
	for a := range arcs {
		names = append(names, a)
	}
	sort.Strings(names)
	has := map[keyLook]bool{}
	var opt, vari bool // an option look drawn by an Option, by a Variant
	for _, name := range names {
		a := arcs[name]
		alt := a.option || a.variant
		switch {
		case !a.regular && !alt:
			return "", fmt.Errorf("network %q: arc %q: no route, so no map key row", n.Name, name)
		case a.dotted:
			has[keyDots] = true
		case a.dashed:
			has[keyDashes] = true
		case alt && a.wet:
			has[keyOptionWater] = true
			opt, vari = opt || a.option, vari || a.variant
		case alt:
			has[keyOption] = true
			opt, vari = opt || a.option, vari || a.variant
		case a.wet:
			has[keyRegularWater] = true
		default:
			has[keyRegular] = true
		}
	}
	altWord := "Option or variant"
	switch {
	case opt && !vari:
		altWord = "Option"
	case vari && !opt:
		altWord = "Variant"
	}
	rows := []string{"| | |", "|---|---|"}
	for k := range keyRows {
		if has[keyLook(k)] {
			rows = append(rows, strings.ReplaceAll(keyRows[k], "{alt}", altWord))
		}
	}
	marks, err := networkMarkRows(n)
	if err != nil {
		return "", err
	}
	return strings.Join(append(rows, marks...), "\n"), nil
}

// bodyString is record r's string field: a missing field, or one that is
// not a string, is an error naming the record type and field.
func bodyString(r vnx.Record, field string) (string, error) {
	v, ok := r.Body[field]
	if !ok {
		return "", fmt.Errorf("a %s record has no %q", r.Type, field)
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("a %s record's %q is %T, not a string", r.Type, field, v)
	}
	return s, nil
}
