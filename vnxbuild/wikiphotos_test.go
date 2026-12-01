package vnxbuild

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
)

func photoURLs(ps []wikiPhoto) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.URL)
	}
	return out
}

// checkContentFiles: every entry is an original under /images/ (no
// thumbnail, logo or footer badge), and none repeats.
func checkContentFiles(t *testing.T, ps []wikiPhoto) {
	t.Helper()
	seen := map[string]bool{}
	for _, p := range ps {
		if !strings.HasPrefix(p.URL, wikiBase+"/images/") {
			t.Errorf("not a content file: %s", p.URL)
		}
		for _, bad := range []string{"/thumb/", "Logo_Patagonia", "/resources/", "/extensions/", "px-"} {
			if strings.Contains(p.URL, bad) {
				t.Errorf("%s contains %q", p.URL, bad)
			}
		}
		if seen[p.URL] {
			t.Errorf("repeated: %s", p.URL)
		}
		seen[p.URL] = true
	}
}

// TestWikiPhotosFromAPage reads a made-up section page: an original, a
// framed thumbnail of another file, the same original again, and the site
// logo outside the content.
func TestWikiPhotosFromAPage(t *testing.T) {
	page := `<html><body><img src="/images/Logo_Patagonia.png">
<div id="mw-content-text">
<p><img class="mw-file-element" src="/images/a/ab/Pass.jpg"></p>
<figure><img class="mw-file-element" src="/images/thumb/c/cd/Lake.jpg/300px-Lake.jpg"></figure>
<p><img class="mw-file-element" src="/images/a/ab/Pass.jpg"></p>
</div><footer><img src="/w/resources/assets/poweredby.png"></footer></body></html>`
	ps, err := wikiPhotos([]byte(page))
	if err != nil {
		t.Fatal(err)
	}
	checkContentFiles(t, ps)
	want := []string{wikiBase + "/images/a/ab/Pass.jpg", wikiBase + "/images/c/cd/Lake.jpg"}
	if got := photoURLs(ps); !slices.Equal(got, want) {
		t.Errorf("photos %q, want %q", got, want)
	}
}

// testJPEGImage encodes img, adding an Exif APP1 segment with the given
// orientation when it is not 0.
func testJPEGImage(t *testing.T, img image.Image, orientation uint16) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	if orientation == 0 {
		return buf.Bytes()
	}
	return insertTestAPP1(buf.Bytes(), testExifPayload("II", orientation))
}

func gradient(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	return img
}

// testExifPayload is "Exif\0\0" plus a little-endian TIFF with one IFD0
// entry, the orientation (as the app's photo store tests build it). A byte
// order other than "II" makes the EXIF unreadable.
func testExifPayload(order string, orientation uint16) []byte {
	le := binary.LittleEndian
	var tiff bytes.Buffer
	tiff.WriteString(order)
	_ = binary.Write(&tiff, le, uint16(42))
	_ = binary.Write(&tiff, le, uint32(8)) // IFD0 offset
	_ = binary.Write(&tiff, le, uint16(1)) // entry count
	_ = binary.Write(&tiff, le, uint16(0x0112))
	_ = binary.Write(&tiff, le, uint16(3))
	_ = binary.Write(&tiff, le, uint32(1))
	_ = binary.Write(&tiff, le, orientation)
	_ = binary.Write(&tiff, le, uint16(0))
	_ = binary.Write(&tiff, le, uint32(0)) // no IFD1
	return append([]byte("Exif\x00\x00"), tiff.Bytes()...)
}

func insertTestAPP1(jpg, payload []byte) []byte {
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	out := append([]byte{}, jpg[:2]...)
	out = append(out, seg...)
	out = append(out, payload...)
	return append(out, jpg[2:]...)
}

// storeAccepts checks the photo by the app's photo rules (storeKeeps).
func storeAccepts(t *testing.T, data []byte) {
	t.Helper()
	if !storeKeeps(data) {
		t.Errorf("the prepared photo breaks the photo rules")
	}
}

func decodeJPEG(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if format != "jpeg" {
		t.Fatalf("format %q, want jpeg", format)
	}
	return img
}

// near: each channel of the pixel at (x, y) is within 40 of want.
func near(t *testing.T, img image.Image, x, y int, want color.RGBA, what string) {
	t.Helper()
	r, g, b, _ := img.At(x, y).RGBA()
	got := [3]int{int(r >> 8), int(g >> 8), int(b >> 8)}
	exp := [3]int{int(want.R), int(want.G), int(want.B)}
	for i := range got {
		if d := got[i] - exp[i]; d < -40 || d > 40 {
			t.Errorf("%s at (%d,%d): got rgb%v, want about rgb%v", what, x, y, got, exp)
			return
		}
	}
}

func TestPreparePhoto(t *testing.T) {
	t.Run("small JPEG keeps its bytes", func(t *testing.T) {
		for _, o := range []uint16{0, 1} {
			in := testJPEGImage(t, gradient(64, 48), o)
			out, err := preparePhoto(in)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(out, in) {
				t.Errorf("orientation %d: bytes changed (%d -> %d bytes)", o, len(in), len(out))
			}
			storeAccepts(t, out)
		}
	})

	t.Run("wide JPEG is scaled to 2560", func(t *testing.T) {
		in := testJPEGImage(t, gradient(3000, 1000), 0)
		out, err := preparePhoto(in)
		if err != nil {
			t.Fatal(err)
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(out))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Width != photoMaxLongEdge || cfg.Height != 853 {
			t.Errorf("size %d×%d, want 2560×853", cfg.Width, cfg.Height)
		}
		storeAccepts(t, out)
	})

	t.Run("PNG with transparency becomes a JPEG on white", func(t *testing.T) {
		src := image.NewNRGBA(image.Rect(0, 0, 40, 20))
		for y := 0; y < 20; y++ {
			for x := 20; x < 40; x++ {
				src.Set(x, y, color.NRGBA{200, 0, 0, 255})
			}
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, src); err != nil {
			t.Fatal(err)
		}
		out, err := preparePhoto(buf.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		img := decodeJPEG(t, out)
		if b := img.Bounds(); b.Dx() != 40 || b.Dy() != 20 {
			t.Errorf("size %v, want 40×20", b)
		}
		near(t, img, 5, 10, color.RGBA{255, 255, 255, 255}, "transparent part")
		near(t, img, 32, 10, color.RGBA{200, 0, 0, 255}, "opaque part")
		storeAccepts(t, out)
	})

	t.Run("rotated JPEG comes out upright with orientation 1", func(t *testing.T) {
		// Stored 80×40 with the top-left quarter red; orientation 6 says
		// "turn 90° clockwise", so upright it is 40×80 with the top-right
		// quarter red.
		src := image.NewRGBA(image.Rect(0, 0, 80, 40))
		for y := 0; y < 40; y++ {
			for x := 0; x < 80; x++ {
				c := color.RGBA{0, 0, 200, 255}
				if x < 40 && y < 20 {
					c = color.RGBA{200, 0, 0, 255}
				}
				src.Set(x, y, c)
			}
		}
		in := testJPEGImage(t, src, 6)
		out, err := preparePhoto(in)
		if err != nil {
			t.Fatal(err)
		}
		if o, err := exifOrientation(out); err != nil || o != 1 {
			t.Errorf("orientation %d (err %v), want 1", o, err)
		}
		img := decodeJPEG(t, out)
		if b := img.Bounds(); b.Dx() != 40 || b.Dy() != 80 {
			t.Fatalf("size %v, want 40×80", b)
		}
		near(t, img, 30, 10, color.RGBA{200, 0, 0, 255}, "top right")
		near(t, img, 10, 10, color.RGBA{0, 0, 200, 255}, "top left")
		near(t, img, 10, 60, color.RGBA{0, 0, 200, 255}, "bottom left")
		storeAccepts(t, out)
	})

	t.Run("unreadable EXIF is an error", func(t *testing.T) {
		in := insertTestAPP1(testJPEGImage(t, gradient(64, 48), 0), testExifPayload("XX", 1))
		_, err := preparePhoto(in)
		if err == nil || !strings.Contains(err.Error(), "byte order") {
			t.Errorf("err %v, want an error naming the EXIF byte order", err)
		}
	})

	t.Run("orientation outside 1..8 is an error", func(t *testing.T) {
		in := testJPEGImage(t, gradient(64, 48), 9)
		_, err := preparePhoto(in)
		if err == nil || !strings.Contains(err.Error(), "orientation 9") {
			t.Errorf("err %v, want an error naming orientation 9", err)
		}
	})
}

// TestWikiPhotosBadImageSrc: a content image whose src this code cannot map
// to an original file is an error, not a skip.
func TestWikiPhotosBadImageSrc(t *testing.T) {
	for _, src := range []string{
		"/w/resources/x.png",               // not under /images/
		"/images/thumb/a/ab/X.jpg",         // a thumb path with no size part
		"/images/thumb/a//X.jpg/1px-X.jpg", // an empty part
		"/images/",                         // no file
		"%zz",                              // does not parse
	} {
		page := `<html><body><div id="mw-content-text"><img class="mw-file-element" src="` + src + `"></div></body></html>`
		if _, err := wikiImages([]byte(page)); err == nil || !strings.Contains(err.Error(), src) {
			t.Errorf("src %q: err %v, want an error naming the src", src, err)
		}
	}
}

// TestFetchCached uses a local server through the fetcher's client, with no
// gap between requests.
func TestFetchCached(t *testing.T) {
	var hits int
	var agent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		agent = r.Header.Get("User-Agent")
		if r.URL.Path == "/missing.jpg" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("body " + r.URL.Path))
	}))
	defer srv.Close()
	newF := func() *wikiFetcher {
		f := newWikiFetcher(t.TempDir())
		f.client = srv.Client()
		f.gap = 0
		return f
	}

	t.Run("fetch then cache hit", func(t *testing.T) {
		f := newF()
		hits = 0
		for i := 0; i < 2; i++ {
			b, err := f.fetchCached(srv.URL + "/a.jpg")
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != "body /a.jpg" {
				t.Errorf("body %q", b)
			}
		}
		if hits != 1 {
			t.Errorf("%d requests, want 1 (the second read is from the cache)", hits)
		}
		if agent != wikiUserAgent {
			t.Errorf("User-Agent %q, want %q", agent, wikiUserAgent)
		}
	})

	t.Run("non-200 is an error naming the URL", func(t *testing.T) {
		f := newF()
		u := srv.URL + "/missing.jpg"
		_, err := f.fetchCached(u)
		if err == nil || !strings.Contains(err.Error(), u) || !strings.Contains(err.Error(), "404") {
			t.Errorf("err %v, want an HTTP 404 error naming %s", err, u)
		}
		cp, _ := f.cachePath(u)
		if _, err := os.Stat(cp); err == nil {
			t.Error("a failed fetch wrote a cache file")
		}
	})
}
