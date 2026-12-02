package vnxbuild

import (
	"fmt"
	"strings"
)

// The app's built-in record types this tool writes. It writes no Tag: each
// GPT tag is a type of its own (gptTagTypes).
const (
	typeCamp       = "app.viatrail.camp"
	typeShelter    = "app.viatrail.shelter"
	typeHotel      = "app.viatrail.hotel"
	typeShop       = "app.viatrail.shop"
	typeSettlement = "app.viatrail.settlement"
	typeWater      = "app.viatrail.water"
	typeNote       = "app.viatrail.note"
	typeRoute      = "app.viatrail.route"
	typeTerrain    = "app.viatrail.terrain"
	typeHazard     = "app.viatrail.hazard"
)

// The custom data types the GPT file defines, beside its definitions of the
// built-in Route and Terrain. Their ids are
// in the wikiexplora.com domain.
const (
	gptExperimentalType = "com.wikiexplora.gpt.experimental"
	gptVerificationType = "com.wikiexplora.gpt.verification"
	gptPassType         = "com.wikiexplora.gpt.pass"
	gptCrossingType     = "com.wikiexplora.gpt.crossing"
	gptBuildingType     = "com.wikiexplora.gpt.building"
	gptPaddleType       = "com.wikiexplora.gpt.packrafting"
	gptJunctionType     = "com.wikiexplora.gpt.junction"
	gptOneWayType       = "com.wikiexplora.gpt.one_way"
	// gptUsedByType says who travels a stretch: hikers, packrafters or
	// both. The Display options rules close its highlights.
	gptUsedByType = "com.wikiexplora.gpt.used_by"
)

// The GPT's option and variant route types: each a UUID, as
// the app gives a type made in its settings. The regular route is the
// built-in Route.
const (
	gptOptionType  = "1ef6b4d6-2141-4b2f-b908-6661d5d450e0"
	gptVariantType = "c232d48d-8636-4c19-98c9-07f3bae4b120"
)

// The GPT's tag types: one fieldless type per tag value the GPT
// wrote as an app.viatrail.tag record before. Each has its marker in
// gptTypeMarkers and its rule in gptrules.go.
const (
	gptSummitType        = "com.wikiexplora.gpt.summit"
	gptViewpointType     = "com.wikiexplora.gpt.viewpoint"
	gptLandmarkType      = "com.wikiexplora.gpt.landmark"
	gptTrailheadType     = "com.wikiexplora.gpt.trailhead"
	gptRoadEndType       = "com.wikiexplora.gpt.road_end"
	gptTransportType     = "com.wikiexplora.gpt.transport"
	gptAirfieldType      = "com.wikiexplora.gpt.airfield"
	gptRangerType        = "com.wikiexplora.gpt.park_ranger"
	gptPoliceType        = "com.wikiexplora.gpt.police"
	gptBorderType        = "com.wikiexplora.gpt.border"
	gptGlacierType       = "com.wikiexplora.gpt.glacier"
	gptHotSpringType     = "com.wikiexplora.gpt.hot_spring"
	gptGateType          = "com.wikiexplora.gpt.gate"
	gptFenceType         = "com.wikiexplora.gpt.fence"
	gptLakeType          = "com.wikiexplora.gpt.lake"
	gptRiverType         = "com.wikiexplora.gpt.river"
	gptFjordType         = "com.wikiexplora.gpt.fjord"
	gptEmergencyExitType = "com.wikiexplora.gpt.emergency_exit"
	gptHikerReportType   = "com.wikiexplora.gpt.hiker_report"
)

// tagType is one GPT tag type: its id, its English and French labels, and
// the item kinds it applies to.
type tagType struct {
	id, en, fr string
	hosts      []string
}

// gptTagTypes is the GPT's tag types, in the order of the tag rules
// (gptrules.go). Each applies where its tag was written: a section waypoint
// or a start or end point; a hiker report also on a hiker-report stretch.
var gptTagTypes = []tagType{
	{gptSummitType, "Summit", "Sommet", waypointHost},
	{gptViewpointType, "Viewpoint", "Point de vue", waypointHost},
	{gptLandmarkType, "Landmark", "Repère", waypointHost},
	{gptTrailheadType, "Trailhead", "Départ de sentier", waypointHost},
	{gptRoadEndType, "Road end", "Fin de route", waypointHost},
	{gptTransportType, "Transport", "Transport", waypointHost},
	{gptAirfieldType, "Airfield", "Aérodrome", waypointHost},
	{gptRangerType, "Park ranger", "Garde forestier", waypointHost},
	{gptPoliceType, "Police", "Police", waypointHost},
	{gptBorderType, "Border", "Frontière", waypointHost},
	{gptGlacierType, "Glacier", "Glacier", waypointHost},
	{gptHotSpringType, "Hot spring", "Source chaude", waypointHost},
	{gptGateType, "Gate", "Portail", waypointHost},
	{gptFenceType, "Fence", "Clôture", waypointHost},
	{gptLakeType, "Lake", "Lac", waypointHost},
	{gptRiverType, "River", "Rivière", waypointHost},
	{gptFjordType, "Fjord", "Fjord", waypointHost},
	{gptEmergencyExitType, "Emergency exit", "Sortie de secours", waypointHost},
	{gptHikerReportType, "Hiker report", "Rapport de randonneur", []string{"waypoint", "highlight"}},
}

var waypointHost = []string{"waypoint"}

// tagTypeWords is each tag type's English label in lower case: a section
// waypoint named by one of these alone would repeat its card row (bareTags).
func tagTypeWords() map[string]bool {
	out := map[string]bool{}
	for _, t := range gptTagTypes {
		out[strings.ToLower(t.en)] = true
	}
	return out
}

// mainField is the field a built-in type's single value is under (each has its own name), and "kind" for this
// sample's own types.
func mainField(typ string) string {
	switch typ {
	case "app.viatrail.camp", "app.viatrail.shelter", "app.viatrail.hotel", "app.viatrail.water", "app.viatrail.route":
		return "rating"
	case "app.viatrail.shop":
		return "resupply"
	case "app.viatrail.terrain":
		return "terrain"
	case "app.viatrail.hazard":
		return "description"
	case "app.viatrail.note":
		return "text"
	}
	return "kind"
}

const datatypesKey = "app.viatrail.datatypes"

// modeField is a route's mode: the line is for hiking, packrafting or both.
func modeField() map[string]any {
	return map[string]any{
		"name": "mode", "kind": "enum", "label": label("Mode", "Mode"),
		"options": []any{
			option("hiking", "Hiking only", "Randonnée seulement"),
			option("packrafting", "Packrafting only", "Packraft seulement"),
			option("both", "Hiking and packrafting", "Randonnée et packraft"),
		},
	}
}

// altRouteEntry is the Option or Variant type: a highlight type with the
// mode field and the plan and list behaviours, so it is routable and has its own Overview list.
func altRouteEntry(typ string, l map[string]any) map[string]any {
	return map[string]any{
		"datatype":   typ,
		"marker":     typeMarkerOf(typ).wire(),
		"label":      l,
		"hosts":      []any{"highlight"},
		"behaviours": []any{"plan", "list"},
		"fields":     []any{modeField()},
		"summary":    `{{option "mode"}}`,
	}
}

func label(en, fr string) map[string]any {
	return map[string]any{"en": en, "fr": fr}
}

func option(value, en, fr string) map[string]any {
	return map[string]any{"value": value, "label": label(en, fr)}
}

// gptDatatypeEntry is one `app.viatrail.datatypes` entry (§3.10): a library item named "GPT" in the GPT folder, holding
// four types for network highlights and the
// point types below them. Labels are required on everything a definition
// writes, so the restated built-ins' are written too; the app keeps the
// built-in names.
//
// For network highlights:
//
//   - app.viatrail.route, the regular route only, gains mode
//     (hiking, packrafting or both: the line it walks, regularRoutes), and
//     keeps its rating. A route's name is its highlight's name, not a Route
//     key: Route has no name field. Its summary is the mode's label.
//   - Option (gptOptionType: "01" and its sub-routes "01C") and
//     Variant (gptVariantType: a regular route's lettered variant "A") have
//     the same mode field (from the segment code, modeOf) and the plan and
//     list behaviours, so each is routable and listed in its network's
//     Overview.
//   - com.wikiexplora.gpt.one_way has no fields: a highlight carrying it is
//     a one-way water stretch (the segment's Directional 1; information only: routing does not read it).
//   - app.viatrail.terrain's `terrain` is restated with the five land options
//     and the four water ones, which GPT's packrafting sections need.
//   - com.wikiexplora.gpt.experimental has no fields: a highlight carrying
//     it is an experimental stretch (the segment name's EXP- prefix).
//   - com.wikiexplora.gpt.verification has status approximate or
//     investigation (the segment's A or I; a verified stretch gets no
//     highlight), and its summary is the status's label.
//
// For network points and library waypoints:
//
//   - app.viatrail.camp and hotel gain paid (the GPT's "$"). Shelter and
//     packrafting places are never marked "$", so they have no paid field.
//   - com.wikiexplora.gpt.junction (an "X" waypoint), .pass, .crossing,
//     .building and .packrafting type the GPT's waypoint tags, each with its
//     marker (gptTypeMarkers).
//   - the tag types (gptTagTypes) have no fields: a record of one is
//     the tag, as .summit or .hiker_report.
//
// A point's GPT codes have no type: they are dropped.
//
// It is written as the VNX extensions guide teaches.
func gptDatatypeEntry(folder string) map[string]any {
	types := []any{
		map[string]any{
			"datatype": typeRoute,
			// An extended built-in type has no label or hosts on the
			// wire: the app shows the built-in ones.
			"fields":  []any{modeField()},
			"summary": `{{option "mode"}}`,
		},
		altRouteEntry(gptOptionType, label("Option", "Option")),
		altRouteEntry(gptVariantType, label("Variant", "Variante")),
		map[string]any{
			"datatype": typeTerrain,
			// An extended built-in type has no label or hosts on the
			// wire: the app shows the built-in ones.
			"fields": []any{
				map[string]any{
					// The built-in field, restated with the same kind: its
					// options replace the built-in five, and the type keeps
					// one field.
					"name": "terrain", "kind": "enum", "label": label("Type", "Type"),
					"options": []any{
						option("major_road", "Major Road", "Route principale"),
						option("minor_road", "Minor Road", "Route secondaire"),
						option("trail", "Trail", "Sentier"),
						option("cross_country", "Cross Country", "Hors sentier"),
						option("bush_bash", "Bush Bash", "Brousse"),
						option("fjord", "Fjord", "Fjord"),
						option("lake", "Lake", "Lac"),
						option("river", "River", "Rivière"),
						option("ferry", "Ferry", "Bac"),
					},
				},
			},
		},
		// No Shelter entry: no GPT refuge is marked "$", so its paid
		// field was in no record.
		paidField(typeCamp),
		paidField(typeHotel),
		map[string]any{
			"datatype": gptJunctionType,
			"marker":   typeMarkerOf(gptJunctionType).wire(),
			"label":    label("Junction", "Bifurcation"),
			"hosts":    []any{"waypoint"},
		},
		map[string]any{
			"datatype": gptPassType,
			"marker":   typeMarkerOf(gptPassType).wire(),
			"label":    label("Pass", "Col"),
			"hosts":    []any{"waypoint"},
		},
		map[string]any{
			"datatype": gptCrossingType,
			"marker":   typeMarkerOf(gptCrossingType).wire(),
			"label":    label("Crossing", "Traversée"),
			"hosts":    []any{"waypoint"},
			"fields": []any{
				map[string]any{
					"name": "kind", "kind": "enum", "label": label("Kind", "Type"),
					"options": []any{
						option("ford", "Ford", "Gué"),
						option("bridge", "Bridge", "Pont"),
						option("zipline", "Zipline", "Tyrolienne"),
					},
				},
			},
		},
		map[string]any{
			"datatype": gptBuildingType,
			"marker":   typeMarkerOf(gptBuildingType).wire(),
			"label":    label("Building", "Bâtiment"),
			"hosts":    []any{"waypoint"},
			"fields": []any{
				map[string]any{
					"name": "kind", "kind": "enum", "label": label("Kind", "Type"),
					"options": []any{
						option("settler", "Settler's farm", "Ferme de colon"),
						option("puesto", "Puesto (herder's hut)", "Puesto (cabane de berger)"),
						option("building", "Building", "Bâtiment"),
					},
				},
				map[string]any{"name": "abandoned", "kind": "bool", "label": label("Abandoned", "Abandonné")},
			},
			"summary": `{{option "kind"}}{{if .abandoned}}, abandoned{{end}}`,
		},
		map[string]any{
			"datatype": gptPaddleType,
			"marker":   typeMarkerOf(gptPaddleType).wire(),
			"label":    label("Packrafting", "Packraft"),
			"hosts":    []any{"waypoint"},
			"fields": []any{
				map[string]any{
					"name": "kind", "kind": "enum", "label": label("Kind", "Type"),
					"options": []any{
						option("put_in", "Put-in", "Mise à l'eau"),
						option("take_out", "Take-out", "Sortie de l'eau"),
						option("rapid", "Rapid", "Rapide"),
						option("rapids_start", "Start of rapids", "Début des rapides"),
						option("rapids_end", "End of rapids", "Fin des rapides"),
						option("change", "River meets lake or sea", "Rivière et lac ou mer"),
						option("port", "Port", "Port"),
						option("ferry", "Ferry", "Bac"),
					},
				},
			},
			// No paid field: no packrafting place is marked "$".
		},
	}
	for _, t := range gptTagTypes {
		hosts := make([]any, len(t.hosts))
		for i, h := range t.hosts {
			hosts[i] = h
		}
		types = append(types, map[string]any{
			"datatype": t.id,
			"marker":   typeMarkerOf(t.id).wire(),
			"label":    label(t.en, t.fr),
			"hosts":    hosts,
		})
	}
	types = append(types,
		map[string]any{
			"datatype": gptExperimentalType,
			"marker":   typeMarkerOf(gptExperimentalType).wire(),
			"label":    label("Experimental", "Expérimental"),
			"hosts":    []any{"highlight"},
		},
		map[string]any{
			"datatype": gptOneWayType,
			"marker":   typeMarkerOf(gptOneWayType).wire(),
			"label":    label("One-way", "Sens unique"),
			"hosts":    []any{"highlight"},
		},
		map[string]any{
			"datatype": gptVerificationType,
			"marker":   typeMarkerOf(gptVerificationType).wire(),
			"label":    label("Verification", "Vérification"),
			"hosts":    []any{"highlight"},
			"fields": []any{
				map[string]any{
					"name": "status", "kind": "enum", "label": label("Status", "Statut"),
					"options": []any{
						option("verified", "Verified", "Vérifié"),
						option("approximate", "Approximate", "Approximatif"),
						option("investigation", "Investigation", "À explorer"),
					},
				},
			},
			"summary": `{{option "status"}}`,
		},
		map[string]any{
			"datatype": gptUsedByType,
			"marker":   typeMarkerOf(gptUsedByType).wire(),
			"label":    label("Used by", "Emprunté par"),
			"hosts":    []any{"highlight"},
			"fields": []any{
				map[string]any{
					"name": "used_by", "kind": "enum", "label": label("Used by", "Emprunté par"),
					"options": []any{
						option(usedHikers, "Hikers", "Randonneurs"),
						option(usedPackrafters, "Packrafters", "Packrafteurs"),
						option(usedBoth, "Both", "Les deux"),
					},
				},
			},
			"summary": `{{option "used_by"}}`,
		},
	)
	return map[string]any{
		"name":   "GPT",
		"folder": folder,
		"types":  types,
	}
}

// typeMarker is a GPT type's marker: its icon and hue.
type typeMarker struct {
	icon string
	hue  int
}

// gptTypeMarkers is each GPT custom type's marker. The app's type marker
// layer gives a custom type's records this icon and hue, with marker type
// Primary and outline circle; intensity and darkness stay the floor's
// Normal. gptDatatypeEntry writes it as each type's `marker`, and the rules
// (gptrules.go typeMark) write only what differs from it, so the type and
// its rules cannot drift. Every custom type has one, the highlight types
// too: the app draws every custom type's marker, so each GPT type gets a
// fitting icon of its own, in a hue no other GPT key row uses. An extended
// built-in cannot carry one.
var gptTypeMarkers = map[string]typeMarker{
	gptPassType:     {"lucide:mountain-snow", 210},
	gptJunctionType: {"lucide:split", 0},
	gptBuildingType: {"lucide:house", 30},
	gptCrossingType: {"lucide:waves", 210},
	gptPaddleType:   {"lucide:kayak", 210},
	// The tag types: each tag rule's icon, and the hue its item
	// marker drew. Summit, road end, gate and fence drew the floor's hue 0
	// (their rules left out hue 30 as the waypoint default, which the floor
	// is not); they are orange, 30, as the rules meant.
	gptSummitType:    {"lucide:mountain", 30},
	gptViewpointType: {"lucide:binoculars", 285},
	gptLandmarkType:  {"lucide:landmark", 285},
	gptTrailheadType: {"lucide:flag-triangle-right", 140},
	gptRoadEndType:   {"lucide:signpost", 30},
	gptTransportType: {"lucide:bus", 210},
	gptAirfieldType:  {"lucide:plane-takeoff", 210},
	gptRangerType:    {"lucide:shield-check", 140},
	gptPoliceType:    {"lucide:siren", 210},
	gptBorderType:    {"lucide:stamp", 0},
	gptGlacierType:   {"lucide:snowflake", 210},
	gptHotSpringType: {"lucide:bath", 0},
	gptGateType:      {"lucide:door-open", 30},
	gptFenceType:     {"lucide:fence", 30},
	gptLakeType:      {"lucide:droplets", 210},
	// River and fjord had no rule and drew no marker; they take Lake's.
	gptRiverType:         {"lucide:droplets", 210},
	gptFjordType:         {"lucide:droplets", 210},
	gptEmergencyExitType: {"lucide:circle-alert", 0},
	gptHikerReportType:   {"lucide:message-circle", 55},
	// The highlight types: hues 95, 175, 250, 320 and 345, which no other
	// GPT type uses.
	gptOptionType:       {"lucide:git-branch", 250},
	gptVariantType:      {"lucide:git-fork", 320},
	gptExperimentalType: {"lucide:flask-conical", 175},
	gptOneWayType:       {"lucide:arrow-right", 95},
	gptVerificationType: {"lucide:badge-check", 345},
	// Used by: hue 195, which no other GPT type uses.
	gptUsedByType: {"lucide:users", 195},
}

// typeMarkerOf is typ's marker. A type with none is a bug in this module.
func typeMarkerOf(typ string) typeMarker {
	m, ok := gptTypeMarkers[typ]
	if !ok {
		panic(fmt.Sprintf("GPT type %s has no type marker", typ))
	}
	return m
}

// wire is the marker as a definition's `marker`.
func (m typeMarker) wire() map[string]any {
	return map[string]any{"icon": m.icon, "hue": m.hue}
}

// paidField restates a built-in overnight type with one more field, `paid`:
// the GPT marks a place that charges with "$" ("Camp $").
func paidField(typ string) map[string]any {
	// An extended built-in type has no label or hosts on the wire.
	return map[string]any{
		"datatype": typ,
		"fields": []any{
			map[string]any{"name": "paid", "kind": "bool", "label": label("Costs money", "Payant")},
		},
	}
}
