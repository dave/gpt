package vnxbuild

import (
	"fmt"
	"strings"

	"github.com/dave/vnx/go/pkg/vnx"
)

// A section waypoint's records come from its designation, the comma-separated
// tags before its track group ("Water, Camp $ {06} [48.3/1837]"), and from a
// few local names that hold a warning ("(Fundo Carren, DO NOT CAMP HERE!)").
// Every tag in the pinned track files is in tagRecords; an unknown tag is an
// error, so a new one is classified rather than dropped. No field value is
// made up: a field is set only when the name says it.
//
// Overnight places and supplies use the built-in types, so the camps browser
// and the default marks know them. The GPT's own kinds of place are the GPT
// item's five types (datatype.go): Junction (the GPT's "X"), Pass, Crossing (ford, bridge, zipline),
// Building (settler's farm, puesto, building) and Packrafting (put-in,
// take-out, rapids, ports, ferries). What fits none of these has a fieldless
// type of its own (gptTagTypes, #1092: the GPT writes no Tag), which the rule
// set marks.

type tagSpec struct {
	typ   string         // the record type
	body  map[string]any // the record's fields
	extra []vnx.Record   // more records the tag implies
}

func kind(typ, v string) tagSpec { return tagSpec{typ: typ, body: map[string]any{mainField(typ): v}} }
func plain(typ string) tagSpec   { return tagSpec{typ: typ} }

func (t tagSpec) with(field string, v any) tagSpec {
	body := map[string]any{}
	for k, x := range t.body {
		body[k] = x
	}
	body[field] = v
	t.body = body
	return t
}

func (t tagSpec) note(text string) tagSpec {
	t.extra = append(append([]vnx.Record(nil), t.extra...), rec(typeNote, map[string]any{"text": text}))
	return t
}

func (t tagSpec) hazard(text string) tagSpec {
	t.extra = append(append([]vnx.Record(nil), t.extra...), rec(typeHazard, map[string]any{"description": text}))
	return t
}

const noWater = "No water here."

// tagRecords is every tag of the pinned track files, lower case, without its
// "$" and "?" marks.
var tagRecords = map[string]tagSpec{
	"camp":                 plain(typeCamp),
	"camping":              plain(typeCamp),
	"camp without water":   plain(typeCamp).note(noWater),
	"camp no water":        plain(typeCamp).note(noWater),
	"emergency camp":       plain(typeCamp).note("An emergency camp: use it only when you must."),
	"no camp":              plain(typeHazard).with("description", "No camping."),
	"water":                plain(typeWater),
	"refuge":               plain(typeShelter),
	"refuge without water": plain(typeShelter).note(noWater),
	"lodging":              plain(typeHotel),
	"accomodation":         plain(typeHotel),
	"shop":                 plain(typeShop),
	"shops":                plain(typeShop),
	"food":                 plain(typeShop).note("Meals for sale."),
	"settlement":           plain(typeSettlement),
	"settler":              kind(gptBuildingType, "settler"),
	"settler abandoned":    kind(gptBuildingType, "settler").with("abandoned", true),
	"puesto":               kind(gptBuildingType, "puesto"),
	"puesto abandoned":     kind(gptBuildingType, "puesto").with("abandoned", true),
	"puesto without water": kind(gptBuildingType, "puesto").note(noWater),
	"building":             kind(gptBuildingType, "building"),
	"buildings":            kind(gptBuildingType, "building"),
	"building abandoned":   kind(gptBuildingType, "building").with("abandoned", true),
	"pass":                 plain(gptPassType),
	"ford":                 kind(gptCrossingType, "ford"),
	"fords":                kind(gptCrossingType, "ford").note("Several fords."),
	"fords start":          kind(gptCrossingType, "ford").note("Start of a stretch with several fords."),
	"fords end":            kind(gptCrossingType, "ford").note("End of a stretch with several fords."),
	"fords start/end":      kind(gptCrossingType, "ford").note("Start or end of a stretch with several fords."),
	"bridge":               kind(gptCrossingType, "bridge"),
	"zipline":              kind(gptCrossingType, "zipline"),
	"river in":             kind(gptPaddleType, "put_in"),
	"river out":            kind(gptPaddleType, "take_out"),
	"rapid":                kind(gptPaddleType, "rapid"),
	"rapids":               kind(gptPaddleType, "rapid"),
	"rapids start":         kind(gptPaddleType, "rapids_start"),
	"rapids end":           kind(gptPaddleType, "rapids_end"),
	"river/lake":           kind(gptPaddleType, "change"),
	"lake/river":           kind(gptPaddleType, "change"),
	"river/fjord":          kind(gptPaddleType, "change"),
	"fjord/river":          kind(gptPaddleType, "change"),
	"river/river":          kind(gptPaddleType, "change"),
	"lake/lake":            kind(gptPaddleType, "change"),
	"port":                 kind(gptPaddleType, "port"),
	"ferry":                kind(gptPaddleType, "ferry"),
	"danger":               plain(typeHazard).with("description", "Danger."),
	"x":                    plain(gptJunctionType),
	"summit":               plain(gptSummitType),
	"viewpoint":            plain(gptViewpointType),
	"landmark":             plain(gptLandmarkType),
	"trailhead":            plain(gptTrailheadType),
	"trail":                plain(gptTrailheadType),
	"road end":             plain(gptRoadEndType),
	"road":                 plain(gptRoadEndType),
	"bus":                  plain(gptTransportType),
	"transport":            plain(gptTransportType),
	"airfield":             plain(gptAirfieldType),
	"airfield abandoned":   plain(gptAirfieldType),
	"airport":              plain(gptAirfieldType),
	"park ranger":          plain(gptRangerType),
	"conaf":                plain(gptRangerType),
	"police":               plain(gptPoliceType),
	"gendarmeria":          plain(gptPoliceType),
	"border":               plain(gptBorderType),
	"border control cl":    plain(gptBorderType).note("Chilean border control."),
	"border control ar":    plain(gptBorderType).note("Argentine border control."),
	"border control ar/cl": plain(gptBorderType).note("Argentine and Chilean border control."),
	"border cl/ar":         plain(gptBorderType),
	"border ar/cl":         plain(gptBorderType),
	"borderar/cl":          plain(gptBorderType),
	"glacier":              plain(gptGlacierType),
	"hot spring":           plain(gptHotSpringType),
	"gate":                 plain(gptGateType),
	"fence":                plain(gptFenceType),
	"lake":                 plain(gptLakeType),
	"river":                plain(gptRiverType),
	"fjord":                plain(gptFjordType),
	"emergency exit":       plain(gptEmergencyExitType),
}

// localNameWarnings are the local names that hold a warning, read by Claude
// (2026-10-31) from the 976 local names in the pinned track files. The hazard
// text never repeats the name, which the point already shows.
var localNameWarnings = map[string]string{
	"Fundo Carren, DO NOT CAMP HERE!":                   "Do not camp here.",
	"La Picota, often not fordable":                     "Often too deep to ford.",
	"Rio Cuacua, Packraft required":                     "A packraft is needed to cross.",
	"Rio Gabriel Quiroz, zipline probably damaged":      "The zipline is probably damaged.",
	"Rio Lontue, destroyed in 2023, unclear if rebuild": "Destroyed in 2023; it may not have been rebuilt.",
	"Gate locked and access to bridge well fenced off":  "Locked, and the bridge is fenced off.",
	"Locked Gate Fundo Carren, Rio Chilcoco":            "Locked.",
	"Locked, No Entry, Only Emergency Exit":             "Locked: no entry, emergency exit only.",
	"Guarded, Not open for public":                      "Guarded: not open to the public.",
	"Class III, Scouting Highly Recommended":            "Class III: scout it first.",
	"Difficult trail section \"Paso Malo\"":             "A difficult stretch of trail.",
	"Banos de Pelehue, Poorly Maintained":               "Poorly kept.",
	"Refugio El Cajon, precise location unknown":        "Its exact place is not known.",
	"precise border on icefield undefined":              "The border on the icefield is not marked.",
	"Rio Manso, Valle El Leon, Cable Car Crossing ?":    "A cable car crossing that nobody has confirmed.",
	"Estancia Ventisquiero Chico, abandoned ?":          "Probably abandoned.",
	"Refugio Nico y Misael, abandoned":                  "Abandoned.",
	"abandoned, Aserradero La Paciencia":                "Abandoned.",
	"abandoned military compound":                       "Abandoned.",
	"Los Cipreces, rarely used workers accomodation":    "Workers' lodging, rarely used.",
	"Limited operation evenings and weekends":           "Open only on some evenings and weekends.",
	"Banos del Blanquillo, lukewarm, only 20 C":         "Lukewarm: only about 20 °C.",
}

// sectionRecords is a section waypoint's records, from its raw name. Tags of
// one type merge into one record.
func sectionRecords(raw string) ([]vnx.Record, error) {
	m := pointNameRe.FindStringSubmatch(raw)
	if m == nil {
		return nil, fmt.Errorf("section waypoint %q does not match \"<tags> {<group>} [<km>/<elevation>] (<name>)\"", raw)
	}
	var out []vnx.Record
	byType := map[string]int{}
	add := func(r vnx.Record) {
		if r.Type == typeNote || r.Type == typeHazard {
			for _, have := range out {
				if have.Type == r.Type && fmt.Sprint(have.Body) == fmt.Sprint(r.Body) {
					return
				}
			}
			out = append(out, r)
			return
		}
		if i, ok := byType[r.Type]; ok {
			for k, v := range r.Body {
				if _, set := out[i].Body[k]; !set {
					out[i].Body[k] = v
				}
			}
			return
		}
		byType[r.Type] = len(out)
		out = append(out, r)
	}
	for _, tag := range strings.Split(m[1], ",") {
		words := strings.Fields(tag)
		var marks string
		for len(words) > 0 && strings.Trim(words[len(words)-1], "$?") == "" {
			marks += words[len(words)-1]
			words = words[:len(words)-1]
		}
		t := strings.ToLower(strings.Join(words, " "))
		spec, ok := tagRecords[t]
		if !ok {
			return nil, fmt.Errorf("section waypoint %q: tag %q is not in tagRecords", raw, t)
		}
		body := map[string]any{}
		for k, v := range spec.body {
			body[k] = v
		}
		if strings.Contains(marks, "$") && paidTypes[spec.typ] {
			body["paid"] = true
		}
		add(rec(spec.typ, body))
		for _, x := range spec.extra {
			add(rec(x.Type, x.Body))
		}
	}
	if w, ok := localNameWarnings[strings.TrimSpace(m[5])]; ok {
		switch {
		case strings.HasPrefix(w, "Abandoned") || strings.HasPrefix(w, "Probably abandoned"):
			if i, ok := byType[gptBuildingType]; ok {
				out[i].Body["abandoned"] = true
			} else {
				add(rec(typeNote, map[string]any{"text": w}))
			}
		case strings.HasPrefix(w, "Its exact") || strings.HasPrefix(w, "Lukewarm") || strings.HasPrefix(w, "Workers") ||
			strings.HasPrefix(w, "Open only") || strings.HasPrefix(w, "The border"):
			add(rec(typeNote, map[string]any{"text": w}))
		default:
			add(rec(typeHazard, map[string]any{"description": w}))
		}
	}
	return out, nil
}

// paidTypes are the types whose "$" mark sets `paid`: the types the GPT item
// gives a paid field (datatype.go). Shelter and Packrafting have none, as no
// such place in the track files is marked "$" (#895), so a "$" on one sets
// nothing.
var paidTypes = map[string]bool{typeCamp: true, typeHotel: true}
