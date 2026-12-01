package vnxbuild

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTerrariumHeight: a pixel decodes as R*256 + G + B/256 - 32768.
func TestTerrariumHeight(t *testing.T) {
	for _, c := range []struct {
		r, g, b uint8
		want    float64
	}{
		{128, 0, 0, 0},
		{128, 100, 128, 100.5},
		{127, 255, 0, -1},
		{131, 42, 64, 810.25},
	} {
		if got := terrariumHeight(c.r, c.g, c.b); got != c.want {
			t.Errorf("(%d,%d,%d) is %v, want %v", c.r, c.g, c.b, got, c.want)
		}
	}
	// And through a PNG tile, as the build reads one.
	img := image.NewRGBA(image.Rect(0, 0, 256, 256))
	img.Set(3, 5, color.RGBA{131, 42, 64, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	g, err := decodeTerrarium(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if g.cols != 256 || g.rows != 256 || g.elev[5*256+3] != 810.25 || g.elev[0] != -32768 {
		t.Errorf("decoded %dx%d, pixel %v, corner %v", g.cols, g.rows, g.elev[5*256+3], g.elev[0])
	}
}

// fixtureGrid is the height of pixel (c, r) of fixture tile (x, y).
func fixtureGrid(x, y, c, r int) float32 {
	return float32(100 + 0.37*float64(c) + 1.3*float64(r) + 7*float64(x%5) - 3*float64(y%7) + float64((c*31+r*17)%11)/4)
}

// TestSampleBilinearMatchesTheOldSampler: on made-up 256-pixel tiles at
// zoom 12, the heights are the ones Viatrail's DEM sampler
// (pkg/demsample.SamplePoint, z12) gave for the same grid, two of them on a tile edge, where a tap reads the
// neighbouring tile.
func TestSampleBilinearMatchesTheOldSampler(t *testing.T) {
	tile := func(k tileXY) (*terrariumGrid, error) {
		g := &terrariumGrid{cols: 256, rows: 256, elev: make([]float32, 256*256)}
		for r := 0; r < 256; r++ {
			for c := 0; c < 256; c++ {
				g.elev[r*256+c] = fixtureGrid(k.x, k.y, c, r)
			}
		}
		return g, nil
	}
	for _, c := range []struct{ lat, lon, want float64 }{
		{-45.123456, -72.0654321, 293.62254738357416},
		{-45.1, -72, 238.17796520901072},
		{-44.99, -71.9999, 320.4976717202705},
		{-45.0809, -72.1582, 431.5024951628602},
		{-45.05, -71.98242, 280.74695987775436},
		{-45.05, -71.982425, 282.0241707055584},
	} {
		got, err := sampleBilinear(c.lat, c.lon, 12, tile)
		if err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Errorf("%v,%v: %v, want %v", c.lat, c.lon, got, c.want)
		}
	}
}

func flatTile(t *testing.T, r, g, b uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 256, 256))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = r, g, b, 255
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestTerrariumFetchCache: a tile is fetched once and then read from the
// disk cache; a reply other than 200, or a tile that does not decode, is an
// error naming the tile's URL, and nothing is cached for it.
func TestTerrariumFetchCache(t *testing.T) {
	hits := map[string]int{}
	mode := "ok"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits[r.URL.Path]++
		switch mode {
		case "404":
			http.NotFound(w, r)
		case "junk":
			w.Write([]byte("not a png"))
		default:
			w.Write(flatTile(t, 131, 42, 64))
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	h, tr, err := NewTerrarium(srv.URL, dir)
	if err != nil {
		t.Fatal(err)
	}
	const lat, lon = -45.1, -72.06 // well inside one tile
	for i := 0; i < 2; i++ {
		e, err := h.GetElevation(nil, lat, lon)
		if err != nil || e != 810.25 {
			t.Fatalf("height %v, %v, want 810.25", e, err)
		}
	}
	if tr.Fetched != 1 || len(hits) != 1 {
		t.Fatalf("%d fetched, requests %v, want one", tr.Fetched, hits)
	}
	// A new source over the same cache downloads nothing.
	h2, tr2, err := NewTerrarium(srv.URL, dir)
	if err != nil {
		t.Fatal(err)
	}
	if e, err := h2.GetElevation(nil, lat, lon); err != nil || e != 810.25 || tr2.Fetched != 0 {
		t.Fatalf("from the cache: %v, %v, %d fetched", e, err, tr2.Fetched)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "13", "*", "*.png"))
	if len(files) != 1 {
		t.Errorf("cache files %v, want one", files)
	}
	for _, c := range []struct{ mode, want string }{{"404", "404"}, {"junk", "does not decode"}} {
		mode = c.mode
		h, _, err := NewTerrarium(srv.URL, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		_, err = h.GetElevation(nil, lat, lon)
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), srv.URL+"/13/") {
			t.Errorf("%s: %v, want an error naming the tile URL with %q", c.mode, err, c.want)
		}
	}
	// A 404 leaves no cache file.
	mode = "404"
	empty := t.TempDir()
	h3, _, _ := NewTerrarium(srv.URL, empty)
	h3.GetElevation(nil, lat, lon)
	if files, _ := filepath.Glob(filepath.Join(empty, "13", "*", "*.png")); len(files) != 0 {
		t.Errorf("a failed fetch cached %v", files)
	}
	if _, err := os.Stat(empty); err != nil {
		t.Fatal(err)
	}
}

// globalPixel is a made-up height of pixel (gx, gy) on the grid that a
// 512-pixel tile at zoom 12 and a 256-pixel tile at zoom 13 share.
func globalPixel(gx, gy int) float32 {
	return float32(200 + 0.21*float64(gx%1000) + 0.9*float64(gy%700) + float64((gx*13+gy*7)%17)/8)
}

// TestZoom13MatchesTheOldZoom12Sample: a 256-pixel tile at zoom 13 is the
// pixel grid of the old 512-pixel tile at zoom 12, so sampling it at zoom 13
// gives exactly the heights Viatrail's DEM sampler (demsample.SamplePoint at
// z12 on 512-pixel tiles) gave on the same grid; two points are on a zoom 13
// tile edge inside a zoom 12 tile, two on a zoom 12 tile edge.
func TestZoom13MatchesTheOldZoom12Sample(t *testing.T) {
	if terrariumZoom != 13 {
		t.Fatalf("terrariumZoom is %d, want 13", terrariumZoom)
	}
	tile := func(k tileXY) (*terrariumGrid, error) {
		g := &terrariumGrid{cols: 256, rows: 256, elev: make([]float32, 256*256)}
		for r := 0; r < 256; r++ {
			for c := 0; c < 256; c++ {
				g.elev[r*256+c] = globalPixel(k.x*256+c, k.y*256+r)
			}
		}
		return g, nil
	}
	for _, c := range []struct{ lat, lon, want float64 }{
		{-45.123456, -72.0654321, 785.4186589869529},
		{-45.1, -72, 482.4581618259074},
		{-44.99, -71.9999, 295.10278456776996},
		{-45.0809, -72.1582, 356.5874819740051},
		{-45.05, -71.98242, 761.790244880033},
		{-45.05, -71.982425, 761.798692024609},
		{-45.05, -71.9912109, 751.1413386787963},
		{-45.05, -71.99121, 751.1398183588055},
	} {
		got, err := sampleBilinear(c.lat, c.lon, terrariumZoom, tile)
		if err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Errorf("%v,%v: %v, want %v", c.lat, c.lon, got, c.want)
		}
	}
}
