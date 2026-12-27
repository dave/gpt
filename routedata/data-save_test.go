package routedata

import (
	"path/filepath"
	"testing"

	"github.com/dave/gpt/kml"
)

func TestKMZStamp(t *testing.T) {
	for stamp, suffix := range map[string]string{"": "", "20241114": " (20241114)"} {
		dir := t.TempDir()
		var data Data
		if err := data.SaveKmlTracks(dir, stamp); err != nil {
			t.Fatal(err)
		}
		if err := data.SaveKmlWaypoints(dir, stamp); err != nil {
			t.Fatal(err)
		}

		for folder, names := range map[string][]string{
			"Tracks": {"All Tracks", "Regular Tracks", "Optional Tracks"},
			"Waypoints": {
				"All Points", "Important Information", "Resupply Locations",
				"Section Start Points (regular)", "Section Start Points (optional)", "Waypoints",
			},
		} {
			for _, name := range names {
				path := filepath.Join(dir, "KMZ File (For Google Earth and Smartphones)", folder, name+suffix+".kmz")
				root, err := kml.Load(path)
				if err != nil {
					t.Fatal(err)
				}
				if root.Document.Name != name+".kmz" {
					t.Errorf("%s: unexpected document name %q", path, root.Document.Name)
				}
			}
		}
	}
}
