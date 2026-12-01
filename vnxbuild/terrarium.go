package vnxbuild

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Heights come from the Terrain Tiles on AWS (the Terrarium encoding of the
// Mapzen / Tilezen joerd terrain tiles): a 256-pixel PNG per web-mercator
// tile, each pixel's height R*256 + G + B/256 - 32768 metres. A point is
// sampled at terrariumZoom by bilinear interpolation between the four pixel
// centres around it, which may lie in up to four tiles. A 256-pixel tile at
// zoom 13 has the pixel grid of a 512-pixel tile at zoom 12: the grid
// Viatrail's own DEM sampled, so the heights match its samples where the
// data agree.

// TerrariumURL is the public tile set, read without a key.
const TerrariumURL = "https://s3.amazonaws.com/elevation-tiles-prod/terrarium"

// terrariumZoom is the zoom every point is sampled at.
const terrariumZoom = 13

// terrariumTimeout bounds one tile download.
const terrariumTimeout = 2 * time.Minute

// maxHeldTiles is how many decoded tiles stay in memory; the scan walks the
// trail, so it needs few at a time.
const maxHeldTiles = 256

// tileXY is a tile at terrariumZoom.
type tileXY struct{ x, y int }

// terrariumGrid is one decoded tile: its heights, row by row.
type terrariumGrid struct {
	elev       []float32
	cols, rows int
}

// Terrarium is a height source over the Terrarium tiles, each tile cached on
// disk in dir. It is not safe for concurrent use.
type Terrarium struct {
	base   string
	dir    string
	client *http.Client
	held   map[tileXY]*terrariumGrid
	// Fetched counts the tiles downloaded (not read from the cache).
	Fetched int
}

// NewTerrarium is Heights over the Terrarium tiles at base (TerrariumURL),
// cached in dir.
func NewTerrarium(base, dir string) (*Heights, *Terrarium, error) {
	if dir == "" {
		return nil, nil, fmt.Errorf("no terrain tile cache directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, err
	}
	t := &Terrarium{base: base, dir: dir, client: &http.Client{Timeout: terrariumTimeout}, held: map[tileXY]*terrariumGrid{}}
	return &Heights{src: t}, t, nil
}

// GetElevation is the height at a point. Every failure is an error naming
// the point or the tile; there is no missing-height value.
func (t *Terrarium) GetElevation(_ *http.Client, lat, lon float64) (float64, error) {
	if math.IsNaN(lat) || math.IsNaN(lon) || lat < -85.0511 || lat > 85.0511 || lon < -180 || lon > 180 {
		return 0, fmt.Errorf("%v,%v is outside the terrain tiles", lat, lon)
	}
	return sampleBilinear(lat, lon, terrariumZoom, t.tile)
}

// project is a point's fractional web-mercator tile coordinates at zoom z.
func project(lat, lon float64, z int) (xf, yf float64) {
	n := float64(int(1) << z)
	xf = (lon + 180.0) / 360.0 * n
	latRad := lat * math.Pi / 180.0
	yf = (0.5 - math.Asinh(math.Tan(latRad))/(2*math.Pi)) * n
	return xf, yf
}

// resolveAxis maps a pixel index along one axis of tile t, in [-1, size], to
// the tile and local pixel that hold it: -1 is the previous tile's last
// pixel, size the next tile's first. At the world's edge the tile is clamped
// and the pixel with it.
func resolveAxis(idx, size, t, z int) (tile, local int) {
	tile, local = t, idx
	switch {
	case idx < 0:
		tile, local = t-1, size+idx
	case idx >= size:
		tile, local = t+1, idx-size
	}
	if tile < 0 {
		return 0, 0
	}
	if n := 1 << z; tile >= n {
		return n - 1, size - 1
	}
	return tile, local
}

// sampleBilinear is the height at a point by pixel-centre bilinear
// interpolation at zoom z, from the grids tile gives.
func sampleBilinear(lat, lon float64, z int, tile func(tileXY) (*terrariumGrid, error)) (float64, error) {
	xf, yf := project(lat, lon, z)
	tx, ty := int(math.Floor(xf)), int(math.Floor(yf))
	n := 1 << z
	tx, ty = min(max(tx, 0), n-1), min(max(ty, 0), n-1)
	primary, err := tile(tileXY{tx, ty})
	if err != nil {
		return 0, err
	}
	cols, rows := primary.cols, primary.rows
	// A pixel at integer index i is sampled at its centre: take half a
	// pixel off before flooring.
	px := (xf-float64(tx))*float64(cols) - 0.5
	py := (yf-float64(ty))*float64(rows) - 0.5
	ix0, iy0 := int(math.Floor(px)), int(math.Floor(py))
	wx, wy := px-float64(ix0), py-float64(iy0)
	tap := func(ix, iy int) (float64, error) {
		tileX, col := resolveAxis(ix, cols, tx, z)
		tileY, row := resolveAxis(iy, rows, ty, z)
		g, err := tile(tileXY{tileX, tileY})
		if err != nil {
			return 0, err
		}
		if g.cols != cols || g.rows != rows {
			return 0, fmt.Errorf("terrain tile %d/%d/%d is %dx%d, its neighbour %dx%d", z, tileX, tileY, g.cols, g.rows, cols, rows)
		}
		return float64(g.elev[row*cols+col]), nil
	}
	v00, err := tap(ix0, iy0)
	if err != nil {
		return 0, err
	}
	v10, err := tap(ix0+1, iy0)
	if err != nil {
		return 0, err
	}
	v01, err := tap(ix0, iy0+1)
	if err != nil {
		return 0, err
	}
	v11, err := tap(ix0+1, iy0+1)
	if err != nil {
		return 0, err
	}
	// Two lerps along x, then one along y; each product is converted to
	// float64 so a fused multiply-add rounds as a plain one does.
	top := v00 + float64(wx*(v10-v00))
	bottom := v01 + float64(wx*(v11-v01))
	return top + float64(wy*(bottom-top)), nil
}

// terrariumHeight is one Terrarium pixel's height in metres.
func terrariumHeight(r, g, b uint8) float64 {
	return float64(r)*256 + float64(g) + float64(b)/256 - 32768
}

// decodeTerrarium decodes a tile's PNG bytes into heights.
func decodeTerrarium(data []byte) (*terrariumGrid, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var pix []uint8
	var stride int
	switch m := img.(type) {
	case *image.RGBA:
		pix, stride = m.Pix, m.Stride
	case *image.NRGBA:
		pix, stride = m.Pix, m.Stride
	default:
		return nil, fmt.Errorf("a %T image, want RGB", img)
	}
	b := img.Bounds()
	g := &terrariumGrid{cols: b.Dx(), rows: b.Dy()}
	if g.cols <= 0 || g.rows <= 0 {
		return nil, fmt.Errorf("an empty %dx%d image", g.cols, g.rows)
	}
	g.elev = make([]float32, g.cols*g.rows)
	for y := 0; y < g.rows; y++ {
		row := pix[y*stride : y*stride+g.cols*4]
		for x := 0; x < g.cols; x++ {
			p := row[x*4 : x*4+4]
			g.elev[y*g.cols+x] = float32(terrariumHeight(p[0], p[1], p[2]))
		}
	}
	return g, nil
}

// tileURL is tile t's URL.
func (t *Terrarium) tileURL(k tileXY) string {
	return fmt.Sprintf("%s/%d/%d/%d.png", t.base, terrariumZoom, k.x, k.y)
}

// tile is tile k decoded: held, else from the disk cache, else downloaded
// and cached.
func (t *Terrarium) tile(k tileXY) (*terrariumGrid, error) {
	if g, ok := t.held[k]; ok {
		return g, nil
	}
	u := t.tileURL(k)
	path := filepath.Join(t.dir, strconv.Itoa(terrariumZoom), strconv.Itoa(k.x), strconv.Itoa(k.y)+".png")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if data, err = t.fetch(u); err != nil {
			return nil, err
		}
		if err := writeFileAtomic(path, data); err != nil {
			return nil, fmt.Errorf("caching %s: %w", u, err)
		}
		t.Fetched++
	} else if err != nil {
		return nil, err
	}
	g, err := decodeTerrarium(data)
	if err != nil {
		return nil, fmt.Errorf("terrain tile %s (cached at %s) does not decode: %w", u, path, err)
	}
	if len(t.held) >= maxHeldTiles {
		clear(t.held)
	}
	t.held[k] = g
	return g, nil
}

// fetch downloads a tile; a reply other than 200 is an error naming the URL.
func (t *Terrarium) fetch(u string) ([]byte, error) {
	resp, err := t.client.Get(u)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", u, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", u, resp.Status)
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", u, err)
	}
	return b, nil
}
