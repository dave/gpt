package globals

import (
	"fmt"
	"net/http"
)

// Elevations looks up a height in metres. *geoelevations.Srtm is one; a
// caller may set its own (a wrapper that checks every reply, or a fake in a
// test).
type Elevations interface {
	GetElevation(client *http.Client, latitude, longitude float64) (float64, error)
}

var SrtmClient Elevations

const VERSION = "v0.3.4"
const DELTA = 0.075 // see https://docs.google.com/spreadsheets/d/1q610i2TkfUTHWvtqVAJ0V8zFtzPMQKBXEm7jiPyuDCQ/edit

var LOG, DEBUG bool
var HAS_SINGLE bool
var SINGLE SectionKey

type ModeType int

const HIKE ModeType = 0
const RAFT ModeType = 1

var MODES = []ModeType{HIKE, RAFT}

type RequiredType int

const REGULAR RequiredType = 0
const OPTIONAL RequiredType = 1

var REQUIRED_TYPES = []RequiredType{REGULAR, OPTIONAL}

type SectionKey struct {
	Number int
	Suffix string
}

func (k SectionKey) Code() string {
	return fmt.Sprintf("%02d%s", k.Number, k.Suffix)
}
