package vnxbuild

import (
	"fmt"
)

// The GPT style rule sets, "GPT lines" and "GPT waypoints", as
// `app.viatrail.rulesets` entries; each rule's action is the app's style
// records. Points not named here keep the built-in default
// rule set's marks: camps, water, shelters, hotels, shops, settlements and
// hazards.
//
// Lines: regular routes are bright red and options are thin red. Paddling
// overrides their hue on wet terrain. Experimental, approximate and
// investigation stretches are dashed. Terrain shows its name along the line.
// Hiker-report stretches add a secondary mark, not a line style.
//
// The app's built-in rules style every highlight line, so a GPT line rule
// cannot leave a value to them. The app's base line look gives a line intensity
// Normal, width 4, a dark casing, no stripe and show-name No.
// The default rule set gives a highlight no hue, a route highlight a card
// ("default.highlights-route-purple-card"), and a highlight with a hazard
// red and intense ("default.items-hazard"). Each arc's line is its
// network's line, then each line rule that a highlight on the arc matched,
// in rule order: the default rule set first, then the folders' sets, root
// first; a later rule wins on each property it sets. Highlight ids play no part. The route rules come after the default
// rule set, and only the later Paddling rule can override a route's red.
// The route rules set each value of the GPT design that the defaults would
// change. Viatrail's sample checks fold every route piece as the app's
// tiles do and fail on any other result.
//
// Points: each GPT waypoint type has its own marker (datatype.go
// gptTypeMarkers), and each kind of place's rule changes only what
// differs from it. Passes, rapids and borders get importance +1, and trailheads get +5, so they
// keep their labels when the map is crowded; the minor places (bridges,
// buildings, junctions, gates) get a lower one.

type look map[string]any

// gRule is a rule whose name is, for now, its match phrase; nameRules adds
// the effect. recs is its action: style records (lineRec, cardRec,
// dataMarkers; the tests' itemMarkers), in the app's order (line, card, marker.item,
// marker.data). No GPT rule sets a behaviour.
func gRule(name string, items []string, conds []cond, recs ...map[string]any) map[string]any {
	cs := make([]any, len(conds))
	for i, c := range conds {
		cs[i] = map[string]any(c)
	}
	is := make([]any, len(items))
	for i, t := range items {
		is[i] = t
	}
	// A rule's data types are its marker.data entries: no key.
	r := map[string]any{"name": name, "item-types": is, "conditions": cs}
	if len(recs) > 0 {
		style := make([]any, len(recs))
		for i, rec := range recs {
			style[i] = rec
		}
		r["style"] = style
	}
	return r
}

// lineRec is an app.viatrail.style.line record.
func lineRec(l look) map[string]any { return styleRec(typeStyleLine, l) }

// cardRec is an app.viatrail.style.card record.
func cardRec(l look) map[string]any { return styleRec(typeStyleCard, l) }

// dataMarkers is an app.viatrail.style.marker.data record with one entry:
// data type typ's marker, and its marker-type and boost when extra sets them.
func dataMarkers(typ string, marker, extra look) map[string]any {
	e := map[string]any{"type": typ}
	if marker != nil {
		e["marker"] = map[string]any(marker)
	}
	for k, v := range extra {
		if k != "marker-type" && k != "boost" {
			panic(fmt.Sprintf("data marker %s: key %q is not marker-type or boost", typ, k))
		}
		e[k] = v
	}
	return markersRec(typeStyleDataMarkers, []any{e})
}

// anyOf makes a rule match when any one of its conditions holds.
func anyOf(r map[string]any) map[string]any {
	r["match-any"] = true
	return r
}

// typeMark is a rule giving typ's records on a waypoint this marker and the
// waypoint this card importance. Its marker.data entry for typ writes only
// what differs from the app's type marker layer (typ's marker from gptTypeMarkers, marker type Primary,
// outline circle; intensity stays the floor's Normal): the icon and hue
// when they are not the type's, the intensity when it is not normal. A rule
// left with nothing writes no marker.data record. A typ with no type marker
// panics (typeMarkerOf).
func typeMark(name, typ string, conds []cond, icon string, hue int, intensity string, importance int) map[string]any {
	tm := typeMarkerOf(typ)
	m := look{}
	if icon != tm.icon {
		m["icon"] = icon
	}
	if hue != tm.hue {
		m["hue"] = hue
	}
	if intensity != "normal" {
		m["intensity"] = intensity
	}
	recs := []map[string]any{cardRec(look{"importance": importance})}
	if len(m) > 0 {
		recs = append(recs, dataMarkers(typ, m, nil))
	}
	return gRule(name, []string{"waypoint"}, conds, recs...)
}

// present is the condition that an item holds a record of typ.
func present(typ string) []cond { return []cond{dataCond(typ, "", "present", nil)} }

func kindIs(typ, v string) []cond { return []cond{dataCond(typ, mainField(typ), "is", v)} }

// gptRules is the GPT rule set, each rule named "<match> → <effect>"
// (nameRules), with the longest name for the build's log.
func gptRules() ([]any, string, error) {
	lines, waypoints, longest, err := gptRuleSets()
	return append(lines, waypoints...), longest, err
}

// gptRuleSets lists both sets in rule order. GPT lines includes the network
// card rule; GPT waypoints includes the hiker-report stretch marker rule.
func gptRuleSets() (lines, waypoints []any, longest string, err error) {
	hl := []string{"highlight"}
	line := func(name string, conds []cond, l look) map[string]any {
		return gRule(name, hl, conds, lineRec(l))
	}
	lines = []any{
		// No rule sets selectable: tapping is changing.
		// A highlight's line is folded with its network's and with every
		// other highlight on its arc, over the floor's line (intensity
		// Normal, width 4, dark casing, no stripe, show-name No) and the
		// default rules, so a value
		// a route must draw is set here, not left to a default: the default
		// rules and a higher-id highlight can change any value a route does
		// not set. A regular route's width, casing and stripe are not
		// set: they are the network line's, and the dashed stripe of an
		// experimental or unverified stretch must show through.
		gRule("Regular route", hl, []cond{dataCond(typeRoute, "", "present", nil)},
			// Its name is on its card, not along the line; an option's or
			// variant's is along the line and it has no card.
			lineRec(look{"hue": 0, "intensity": "intense", "show-name": "no"}),
			cardRec(look{"show-card": "yes"})),
		// Set Normal explicitly: a default hazard rule can set Intense.
		gRule("Option", hl, []cond{dataCond(gptOptionType, "", "present", nil)},
			lineRec(look{"hue": 0, "width": 2, "intensity": "normal", "show-name": "yes"}),
			cardRec(look{"show-card": "no"})),
		gRule("Variant", hl, []cond{dataCond(gptVariantType, "", "present", nil)},
			lineRec(look{"hue": 0, "width": 2, "intensity": "normal", "show-name": "yes"}),
			cardRec(look{"show-card": "no"})),
		anyOf(line("Experimental, approximate or unverified route", []cond{
			dataCond(gptVerificationType, "status", "one_of", []any{"approximate", "investigation"}),
			dataCond(gptExperimentalType, "", "present", nil),
		}, look{"stripe": "dashes"})),
		// One-way water: dots, after the dashes, so a
		// one-way stretch shows as one-way whatever else it is.
		line("One-way", []cond{dataCond(gptOneWayType, "", "present", nil)}, look{"stripe": "dots"}),
		// The terrain is the line's name. The app's base line has
		// show-name No, so this rule sets it.
		line("Terrain", []cond{dataCond(typeTerrain, "", "present", nil)}, look{"show-name": "yes"}),
		line("Paddling", []cond{dataCond(typeTerrain, "terrain", "one_of", []any{"fjord", "lake", "river"})}, look{"hue": 210}),
		// The Used by highlights are only for the Display options rules:
		// their type's marker is hidden, so the map draws nothing new.
		gRule("Used by", hl, present(gptUsedByType), dataMarkers(gptUsedByType, nil, look{"marker-type": "none"})),
		gRule("Networks", []string{"network"}, nil, cardRec(look{"importance": 5, "show-card": "yes"})),
	}
	lines = append(lines, displayRules()...)
	waypoints = []any{
		typeMark("Pass", gptPassType, []cond{dataCond(gptPassType, "", "present", nil)},
			"lucide:mountain-snow", 210, "intense", 1),
		typeMark("Ford", gptCrossingType, kindIs(gptCrossingType, "ford"), "lucide:waves", 210, "normal", 0),
		typeMark("Bridge", gptCrossingType, kindIs(gptCrossingType, "bridge"), "lucide:milestone", 30, "pale", -2),
		typeMark("Zipline", gptCrossingType, kindIs(gptCrossingType, "zipline"), "lucide:cable-car", 0, "normal", 0),
		typeMark("Settler", gptBuildingType, kindIs(gptBuildingType, "settler"), "lucide:warehouse", 30, "normal", 0),
		typeMark("Puesto", gptBuildingType, kindIs(gptBuildingType, "puesto"), "lucide:building", 30, "pale", -1),
		typeMark("Building", gptBuildingType, kindIs(gptBuildingType, "building"), "lucide:house", 30, "pale", -2),
		typeMark("Abandoned building", gptBuildingType, []cond{dataCond(gptBuildingType, "abandoned", "is_true", nil)},
			"lucide:building", 30, "pale", -2),
		typeMark("Put-in, take-out or river mouth", gptPaddleType, []cond{dataCond(gptPaddleType, "kind", "one_of", []any{"put_in", "take_out", "change"})},
			"lucide:kayak", 210, "normal", -1),
		typeMark("Rapids", gptPaddleType, []cond{dataCond(gptPaddleType, "kind", "one_of", []any{"rapid", "rapids_start", "rapids_end"})},
			"lucide:life-buoy", 0, "intense", 1),
		typeMark("Port", gptPaddleType, kindIs(gptPaddleType, "port"), "lucide:anchor", 210, "pale", -1),
		typeMark("Ferry crossing", gptPaddleType, kindIs(gptPaddleType, "ferry"), "lucide:ship", 210, "normal", 0),
		anyOf(gRule("Camp, shelter or hotel", []string{"waypoint"}, []cond{
			dataCond(typeCamp, "", "present", nil),
			dataCond(typeShelter, "", "present", nil),
			dataCond(typeHotel, "", "present", nil),
		}, cardRec(look{"importance": 0}))),

		typeMark("Junction", gptJunctionType, []cond{dataCond(gptJunctionType, "", "present", nil)},
			"lucide:split", 0, "pale", -2),
		typeMark("Summit", gptSummitType, present(gptSummitType), "lucide:mountain", 30, "normal", 0),
		typeMark("Viewpoint", gptViewpointType, present(gptViewpointType), "lucide:binoculars", 285, "normal", 0),
		typeMark("Landmark", gptLandmarkType, present(gptLandmarkType), "lucide:landmark", 285, "pale", -1),
		typeMark("Road end", gptRoadEndType, present(gptRoadEndType), "lucide:signpost", 30, "pale", -2),
		typeMark("Transport", gptTransportType, present(gptTransportType), "lucide:bus", 210, "normal", 0),
		typeMark("Airfield", gptAirfieldType, present(gptAirfieldType), "lucide:plane-takeoff", 210, "pale", -1),
		typeMark("Park ranger", gptRangerType, present(gptRangerType), "lucide:shield-check", 140, "normal", 0),
		typeMark("Police", gptPoliceType, present(gptPoliceType), "lucide:siren", 210, "normal", 0),
		typeMark("Border", gptBorderType, present(gptBorderType), "lucide:stamp", 0, "normal", 1),
		typeMark("Glacier", gptGlacierType, present(gptGlacierType), "lucide:snowflake", 210, "pale", -1),
		typeMark("Hot spring", gptHotSpringType, present(gptHotSpringType), "lucide:bath", 0, "normal", 0),
		typeMark("Gate", gptGateType, present(gptGateType), "lucide:door-open", 30, "pale", -2),
		typeMark("Fence", gptFenceType, present(gptFenceType), "lucide:fence", 30, "pale", -2),
		typeMark("Lake", gptLakeType, present(gptLakeType), "lucide:droplets", 210, "pale", -2),
		// River and fjord had no rule before and drew no marker: they
		// draw as Lake.
		typeMark("River", gptRiverType, present(gptRiverType), "lucide:droplets", 210, "pale", -2),
		typeMark("Fjord", gptFjordType, present(gptFjordType), "lucide:droplets", 210, "pale", -2),
		typeMark("Emergency exit", gptEmergencyExitType, present(gptEmergencyExitType), "lucide:circle-alert", 0, "intense", 0),
		// A hiker report is a secondary mark, so a reported
		// camp, water, shop or hotel keeps its own marker first. On a
		// waypoint it also lowers the card importance, as the tag rule did;
		// a hiker-report stretch keeps its importance (the tag rule did not
		// apply to highlights), so it has a rule of its own.
		gRule("Hiker report", []string{"waypoint"}, present(gptHikerReportType),
			cardRec(look{"importance": -1}),
			dataMarkers(gptHikerReportType, nil, look{"marker-type": "secondary"})),
		gRule("Hiker-report stretch", hl, present(gptHikerReportType),
			dataMarkers(gptHikerReportType, nil, look{"marker-type": "secondary"})),
		typeMark("Trailhead", gptTrailheadType, present(gptTrailheadType), "lucide:flag", 140, "normal", 5),
	}
	longest, err = nameRules(append(lines, waypoints...))
	if err != nil {
		return nil, nil, "", fmt.Errorf("the GPT style rules: %w", err)
	}
	return lines, waypoints, longest, nil
}

// Both sets are enabled and scoped to the GPT folder. The app applies the
// folder's sets in name order (GPT lines first).
const (
	gptLinesSet     = "GPT lines"
	gptWaypointsSet = "GPT waypoints"
)

func gptRulesetEntry(name string, rules []any) map[string]any {
	return map[string]any{
		"name":    name,
		"enabled": true,
		"folder":  gptFolder,
		"rules":   rules,
	}
}

// behaviourRule is a rule whose action is a behaviour record (close), not a
// style.
func behaviourRule(name string, items []string, conds []cond, b look) map[string]any {
	r := gRule(name, items, conds)
	r["behaviour"] = styleRec(typeBehaviour, b)
	return r
}

// The Display options value: one pinned value in the GPT folder whose fields
// change the GPT lines' look. Line style is Plain (the default: today's
// look, land red and paddling blue) or Terrain (one colour per land
// terrain); Show hiking or Show packrafting set to No closes the stretches
// only that group uses (the Used by highlights), and both No closes the
// stretches both use too.
const (
	valuesKey         = "app.viatrail.values"
	displayValueName  = "Display options"
	fieldLineStyle    = "line_style"
	fieldShowHiking   = "show_hiking"
	fieldShowPackraft = "show_packrafting"
	stylePlain        = "plain"
	styleTerrain      = "terrain"
	// displayRulePrefix starts every Display options rule's name: in the
	// value's default state none of them matches.
	displayRulePrefix = "Display options: "
	// displayPinnedAt is when the value was pinned: a fixed time, so two
	// builds write the same bytes.
	displayPinnedAt = "2026-12-03T00:00:00Z"
)

// displayValueEntry is the "Display options" value: Line style (Plain),
// then Show hiking and Show packrafting (both Yes).
func displayValueEntry(folder string) map[string]any {
	return map[string]any{
		"name":   displayValueName,
		"folder": folder,
		"pinned": displayPinnedAt,
		"icon":   "lucide:sliders-horizontal",
		"fields": []any{
			map[string]any{"name": fieldLineStyle, "kind": "enum", "label": label("Line style", "Style de ligne"),
				"options": []any{
					option(stylePlain, "Plain", "Uni"),
					option(styleTerrain, "Terrain", "Terrain"),
				},
				"note": label("Plain: land red, paddling blue. Terrain: one colour per land terrain.",
					"Uni : terre en rouge, pagaie en bleu. Terrain : une couleur par terrain terrestre.")},
			map[string]any{"name": fieldShowHiking, "kind": "bool", "label": label("Show hiking", "Afficher la randonnée"),
				"note": label("No: close the stretches only hikers use.", "Non : fermer les tronçons des seuls randonneurs.")},
			map[string]any{"name": fieldShowPackraft, "kind": "bool", "label": label("Show packrafting", "Afficher le packraft"),
				"note": label("No: close the stretches only packrafters use.", "Non : fermer les tronçons des seuls packrafteurs.")},
		},
		"data": map[string]any{fieldLineStyle: stylePlain, fieldShowHiking: true, fieldShowPackraft: true},
	}
}

// valueCond is a condition on a field of the Display options value.
func valueCond(field, op string, operand ...any) cond {
	c := cond{"field": "value", "operator": op, "value-name": displayValueName, "data-field": field}
	if len(operand) == 1 {
		c["operand"] = operand[0]
	}
	return c
}

// terrainHues are the land terrains' colours under Line style Terrain, hue
// only (dots mean one-way water in the GPT): the colours of the Patagonia
// sample's Terrain style. Fjord, lake and river keep the Paddling blue;
// ferry and a stretch with no terrain stay red.
var terrainHues = []struct {
	name, terrain string
	hue           int
}{
	{"Trail", "trail", 140},
	{"Major road", "major_road", 30},
	{"Minor road", "minor_road", 55},
	{"Cross country", "cross_country", 330},
	{"Bush bash", "bush_bash", 285},
}

// displayRules are the Display options rules, at the end of "GPT lines":
// the Close rules on the Used by highlights, then the Terrain colours.
func displayRules() []any {
	hl := []string{"highlight"}
	closeIt := look{"close": "yes"}
	usedByIs := func(v string) cond { return dataCond(gptUsedByType, "used_by", "one_of", []any{v}) }
	rules := []any{
		behaviourRule(displayRulePrefix+"Show hiking No, Hikers", hl,
			[]cond{valueCond(fieldShowHiking, "is_false"), usedByIs(usedHikers)}, closeIt),
		behaviourRule(displayRulePrefix+"Show packrafting No, Packrafters", hl,
			[]cond{valueCond(fieldShowPackraft, "is_false"), usedByIs(usedPackrafters)}, closeIt),
		behaviourRule(displayRulePrefix+"both No, Both", hl,
			[]cond{valueCond(fieldShowHiking, "is_false"), valueCond(fieldShowPackraft, "is_false"), usedByIs(usedBoth)}, closeIt),
	}
	for _, t := range terrainHues {
		rules = append(rules, gRule(displayRulePrefix+"Line style Terrain, "+t.name, hl,
			[]cond{valueCond(fieldLineStyle, "one_of", []any{styleTerrain}), dataCond(typeTerrain, "terrain", "is", t.terrain)},
			lineRec(look{"hue": t.hue})))
	}
	return rules
}
