package vnxbuild

// Photos from the Wikiexplora GPT section pages (#783, spec
// features/samples/gpt-wiki-photos-spec.md). This file finds a page's content
// images, fetches pages and files through a cache, and prepares each file by
// the app's photo rules (go/pkg/core/photostore), so the store accepts it.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // PNG sources decode through image.Decode
	"math"
	"net/url"
	"path"
	"strings"

	"golang.org/x/image/draw"
	"golang.org/x/net/html"
)

// wikiPhoto is one content image of a page: the URL of the original file
// (never a thumbnail).
type wikiPhoto struct {
	URL string
}

// keepWikiPhoto chooses which content images become photos: JPEG originals
// only, so PNG map screenshots and elevation profiles are left out (Dave,
// 2026-11-13). To take every image, make this
// `func(wikiPhoto) bool { return true }`.
var keepWikiPhoto = isJPEGOriginal

// isJPEGOriginal reports whether the original file is a JPEG, by its name.
func isJPEGOriginal(p wikiPhoto) bool {
	switch strings.ToLower(path.Ext(p.URL)) {
	case ".jpg", ".jpeg":
		return true
	}
	return false
}

// wikiPhotos returns the page's content images that keepWikiPhoto keeps.
func wikiPhotos(page []byte) ([]wikiPhoto, error) {
	all, err := wikiImages(page)
	if err != nil {
		return nil, err
	}
	var kept []wikiPhoto
	for _, p := range all {
		if keepWikiPhoto(p) {
			kept = append(kept, p)
		}
	}
	return kept, nil
}

// wikiImages returns every content image of a MediaWiki page: each
// <img class="mw-file-element"> inside #mw-content-text whose src is under
// /images/, as the URL of the original file, in page order, with no repeats.
// The site logo (in the site notice) and the footer badges are outside
// #mw-content-text. A page with no #mw-content-text, or a content image
// whose src does not map to an original file, is an error: the page is not
// the shape this code reads.
func wikiImages(page []byte) ([]wikiPhoto, error) {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return nil, fmt.Errorf("parse wiki page: %w", err)
	}
	content := findByID(doc, "mw-content-text")
	if content == nil {
		return nil, errors.New("wiki page has no #mw-content-text")
	}
	var out []wikiPhoto
	seen := map[string]bool{}
	var walk func(n *html.Node) error
	walk = func(n *html.Node) error {
		if n.Type == html.ElementNode && n.Data == "img" && hasClass(n, "mw-file-element") {
			orig, err := originalImagePath(attr(n, "src"))
			if err != nil {
				return err
			}
			if !seen[orig] {
				seen[orig] = true
				out = append(out, wikiPhoto{URL: wikiBase + orig})
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if err := walk(c); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(content); err != nil {
		return nil, err
	}
	return out, nil
}

// originalImagePath maps an image src to the path of the original file.
// A thumbnail /images/thumb/a/ab/X.jpg/238px-X.jpg (also
// /images/thumb/a/ab/X.png/450px-X.png.jpeg) maps to /images/a/ab/X.jpg; an
// original /images/a/ab/X.jpg stays as it is. A src that does not parse, is
// not under /images/, or is a malformed thumbnail path is an error naming it.
func originalImagePath(src string) (string, error) {
	u, err := url.Parse(src)
	if err != nil {
		return "", fmt.Errorf("content image src %q: %w", src, err)
	}
	p := u.EscapedPath()
	if rest, ok := strings.CutPrefix(p, "/images/thumb/"); ok {
		parts := strings.Split(rest, "/")
		if len(parts) != 4 || parts[0] == "" || parts[1] == "" || parts[2] == "" || parts[3] == "" {
			return "", fmt.Errorf("content image src %q: not a thumbnail path /images/thumb/a/ab/X/<size>-X", src)
		}
		return "/images/" + parts[0] + "/" + parts[1] + "/" + parts[2], nil
	}
	if strings.HasPrefix(p, "/images/") && len(p) > len("/images/") {
		return p, nil
	}
	return "", fmt.Errorf("content image src %q: not a file under /images/", src)
}

// The app's photo rules, as constants (the Viatrail app's photo store keeps
// the same numbers): a JPEG whose long edge is at most photoMaxLongEdge,
// encoded at photoJPEGQuality (0 to 1).
const (
	photoMaxLongEdge = 2560
	photoJPEGQuality = 0.85
)

// preparePhoto applies the app's photo rules ( a JPEG, long edge at
// most MaxLongEdge, EXIF orientation 1). A JPEG that already meets them keeps
// its bytes. Any other file is decoded, drawn on white (a PNG's transparent
// parts), turned upright by its EXIF orientation, scaled so its long edge is
// at most MaxLongEdge, and encoded as a JPEG at the apps' quality.
func preparePhoto(data []byte) ([]byte, error) {
	if storeKeeps(data) {
		return data, nil
	}
	src, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode photo: %w", err)
	}
	img := flattenOnWhite(src)
	if format == "jpeg" {
		o, err := exifOrientation(data)
		if err != nil {
			return nil, fmt.Errorf("photo orientation: %w", err)
		}
		if img, err = orient(img, o); err != nil {
			return nil, err
		}
	}
	img = scaleToLongEdge(img, photoMaxLongEdge)
	var buf bytes.Buffer
	q := int(math.Round(photoJPEGQuality * 100))
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err != nil {
		return nil, fmt.Errorf("encode photo: %w", err)
	}
	out := buf.Bytes()
	if !storeKeeps(out) {
		return nil, fmt.Errorf("prepared photo (%d×%d) still breaks the photo rules", img.Bounds().Dx(), img.Bounds().Dy())
	}
	return out, nil
}

// storeKeeps is the app's photo store rule: a whole, decodable JPEG within MaxLongEdge whose
// EXIF orientation reads as 1.
func storeKeeps(data []byte) bool {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || format != "jpeg" {
		return false
	}
	if cfg.Width > photoMaxLongEdge || cfg.Height > photoMaxLongEdge {
		return false
	}
	if o, err := exifOrientation(data); err != nil || o != 1 {
		return false
	}
	_, err = jpeg.Decode(bytes.NewReader(data))
	return err == nil
}

// flattenOnWhite draws src over opaque white into a new RGBA at the origin.
func flattenOnWhite(src image.Image) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Over)
	return dst
}

// orient turns an image stored with EXIF orientation o upright. Orientation
// 1 leaves it as stored; a value outside 1..8 is an error.
func orient(src *image.RGBA, o uint16) (*image.RGBA, error) {
	if o < 1 || o > 8 {
		return nil, fmt.Errorf("photo has EXIF orientation %d, want 1..8", o)
	}
	if o == 1 {
		return src, nil
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch o {
			case 2: // mirrored left to right
				dx, dy = w-1-x, y
			case 3: // turned 180°
				dx, dy = w-1-x, h-1-y
			case 4: // mirrored top to bottom
				dx, dy = x, h-1-y
			case 5: // transposed
				dx, dy = y, x
			case 6: // needs 90° clockwise
				dx, dy = h-1-y, x
			case 7: // transversed
				dx, dy = h-1-y, w-1-x
			case 8: // needs 90° anticlockwise
				dx, dy = y, w-1-x
			}
			si := src.PixOffset(x, y)
			di := dst.PixOffset(dx, dy)
			copy(dst.Pix[di:di+4], src.Pix[si:si+4])
		}
	}
	return dst, nil
}

// scaleToLongEdge scales img down so its long edge is at most limit.
func scaleToLongEdge(img *image.RGBA, limit int) *image.RGBA {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	long := max(w, h)
	if long <= limit {
		return img
	}
	nw := max(1, int(math.Round(float64(w)*float64(limit)/float64(long))))
	nh := max(1, int(math.Round(float64(h)*float64(limit)/float64(long))))
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
	return dst
}

// exifOrientation is a copy of photostore's reader (jpeg.go: "func
// exifOrientation"), which is not exported. It reads tag 0x0112 from IFD0 of
// the first Exif APP1 segment. No Exif segment, or no orientation tag, is
// orientation 1. data must start with a JPEG header.
func exifOrientation(data []byte) (uint16, error) {
	if len(data) < 2 || data[0] != 0xFF || data[1] != 0xD8 {
		return 0, errors.New("exif: not a jpeg")
	}
	i := 2 // past SOI
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			return 0, fmt.Errorf("exif: no marker at offset %d", i)
		}
		marker := data[i+1]
		switch {
		case marker == 0xFF: // fill byte
			i++
			continue
		case marker == 0xDA || marker == 0xD9: // SOS or EOI: no Exif before the image data
			return 1, nil
		case marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7): // no length
			i += 2
			continue
		}
		n := int(binary.BigEndian.Uint16(data[i+2:]))
		if n < 2 || i+2+n > len(data) {
			return 0, fmt.Errorf("exif: segment 0x%02X overruns the file", marker)
		}
		payload := data[i+4 : i+2+n]
		if marker == 0xE1 && bytes.HasPrefix(payload, []byte("Exif\x00\x00")) {
			return tiffOrientation(payload[6:])
		}
		i += 2 + n
	}
	return 0, errors.New("exif: header ends before the image data")
}

func tiffOrientation(t []byte) (uint16, error) {
	if len(t) < 8 {
		return 0, errors.New("exif: short tiff header")
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 0, fmt.Errorf("exif: byte order %q", t[:2])
	}
	if bo.Uint16(t[2:]) != 42 {
		return 0, errors.New("exif: tiff magic")
	}
	ifd := int(bo.Uint32(t[4:]))
	if ifd < 8 || ifd+2 > len(t) {
		return 0, fmt.Errorf("exif: IFD0 offset %d", ifd)
	}
	count := int(bo.Uint16(t[ifd:]))
	if ifd+2+12*count > len(t) {
		return 0, errors.New("exif: IFD0 overruns the segment")
	}
	for k := 0; k < count; k++ {
		e := t[ifd+2+12*k:]
		if bo.Uint16(e) != 0x0112 {
			continue
		}
		if typ, n := bo.Uint16(e[2:]), bo.Uint32(e[4:]); typ != 3 || n != 1 {
			return 0, fmt.Errorf("exif: orientation type %d count %d", typ, n)
		}
		return bo.Uint16(e[8:]), nil
	}
	return 1, nil
}
