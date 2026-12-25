// Package raster provides a pooled, pure-Go software rasterizer for gfx.Tape
// used by offscreen image and PNG export without depending on NSGo.
package raster

import (
	"bytes"
	"crypto/sha256"
	"golang.org/x/image/math/fixed"
	"image"
	"image/draw"
	"math"
	"os"
	"runtime"
	"strings"
	"sync"

	"github.com/shenjing023/KLineChart-nsgo/internal/gfx"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/opentype"
)

var (
	sysFontOnce       sync.Once
	sysFont           *opentype.Font
	defaultEngineOnce sync.Once
	defaultEngine     *FontEngine
	fontCacheMu       sync.Mutex
	fontCache         map[[32]byte]*FontEngine
)

func parseFontBytes(data []byte) *opentype.Font {
	if len(data) == 0 {
		return nil
	}
	if f, err := opentype.Parse(data); err == nil {
		return f
	}
	if col, err := opentype.ParseCollection(data); err == nil && col.NumFonts() > 0 {
		if f, err := col.Font(0); err == nil {
			return f
		}
	}
	return nil
}

func loadSystemFont() *opentype.Font {
	sysFontOnce.Do(func() {
		var paths []string
		switch runtime.GOOS {
		case "windows":
			paths = []string{
				`C:\Windows\Fonts\msyh.ttc`,
				`C:\Windows\Fonts\simhei.ttf`,
				`C:\Windows\Fonts\segoeui.ttf`,
				`C:\Windows\Fonts\arial.ttf`,
			}
		case "darwin":
			paths = []string{
				"/System/Library/Fonts/PingFang.ttc",
				"/System/Library/Fonts/Helvetica.ttc",
				"/Library/Fonts/Arial.ttf",
			}
		default:
			paths = []string{
				"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
				"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
				"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
				"/usr/share/fonts/TTF/DejaVuSans.ttf",
			}
		}
		for _, p := range paths {
			raw, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			if f := parseFontBytes(raw); f != nil {
				sysFont = f
				return
			}
		}
	})
	return sysFont
}

// FontEngine resolves opentype faces and implements gfx.TextMeasurer for offscreen export.
// Safe for concurrent use across background PreparePNG goroutines via pooled per-session face sets.
type FontEngine struct {
	ot   *opentype.Font
	pool sync.Pool
}

type faceSet struct {
	faces map[int]font.Face
}

// NewFontEngine creates an export font engine from optional TTF/OTF/TTC bytes.
// When fontData is nil or unparseable, it falls back to a platform font and then basicfont.
func NewFontEngine(fontData []byte) *FontEngine {
	if len(fontData) == 0 {
		defaultEngineOnce.Do(func() { defaultEngine = newEngine(loadSystemFont()) })
		return defaultEngine
	}
	// The font parser retains input bytes. Own a clone before parsing; a caller
	// can mutate its options once the call returns without corrupting replay.
	owned := bytes.Clone(fontData)
	if len(owned) > 4*1024*1024 {
		return parseEngine(owned)
	}
	key := sha256.Sum256(owned)
	fontCacheMu.Lock()
	defer fontCacheMu.Unlock()
	if e := fontCache[key]; e != nil {
		return e
	}
	e := parseEngine(owned)
	if fontCache == nil || len(fontCache) >= 4 {
		fontCache = make(map[[32]byte]*FontEngine, 4)
	}
	fontCache[key] = e
	return e
}
func parseEngine(owned []byte) *FontEngine {
	f := parseFontBytes(owned)
	if f == nil {
		return NewFontEngine(nil)
	}
	return newEngine(f)
}
func newEngine(f *opentype.Font) *FontEngine {
	e := &FontEngine{ot: f}
	e.pool.New = func() any { return &faceSet{faces: make(map[int]font.Face, 4)} }
	return e
}

type cachedGlyph struct {
	ready   bool
	rect    image.Rectangle
	mask    *image.Alpha
	advance fixed.Int26_6
}

// The cache only covers ASCII glyphs at integer physical origins. Fractional
// origins and all other runes use the original Face to preserve hinting.
type asciiFace struct {
	font.Face
	glyphs [96]cachedGlyph
}

func (f *asciiFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	if r < 32 || r > 127 || dot.X%64 != 0 || dot.Y%64 != 0 {
		return f.Face.Glyph(dot, r)
	}
	entry := &f.glyphs[r-32]
	if !entry.ready {
		dr, mask, mp, adv, ok := f.Face.Glyph(fixed.Point26_6{}, r)
		if !ok || dr.Dx()*dr.Dy() > 4096 || mask == nil {
			return f.Face.Glyph(dot, r)
		}
		img := image.NewAlpha(image.Rect(0, 0, dr.Dx(), dr.Dy()))
		draw.Draw(img, img.Bounds(), mask, mp, draw.Src)
		*entry = cachedGlyph{true, dr, img, adv}
	}
	return entry.rect.Add(image.Pt(dot.X.Floor(), dot.Y.Floor())), entry.mask, image.Point{}, entry.advance, true
}

func (e *FontEngine) acquireFaceSet() *faceSet {
	if e == nil {
		return nil
	}
	return e.pool.Get().(*faceSet)
}

func (e *FontEngine) releaseFaceSet(fs *faceSet) {
	if e == nil || fs == nil {
		return
	}
	e.pool.Put(fs)
}

func (e *FontEngine) faceFrom(fs *faceSet, sizePx float64) (font.Face, bool) {
	if e == nil || e.ot == nil {
		return basicfont.Face7x13, true
	}
	if sizePx < 6 {
		sizePx = 6
	}
	key := int(math.Round(sizePx * 2))
	if fs != nil {
		if face, ok := fs.faces[key]; ok {
			return face, false
		}
	}
	face, err := opentype.NewFace(e.ot, &opentype.FaceOptions{
		Size:    float64(key) / 2.0,
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return basicfont.Face7x13, true
	}
	if fs != nil {
		// Bounded per-session faces; do not retain arbitrary host-requested sizes.
		if len(fs.faces) >= 8 {
			for k, f := range fs.faces {
				_ = f.Close()
				delete(fs.faces, k)
			}
		}
		if sizePx <= 64 {
			face = &asciiFace{Face: face}
		}
		fs.faces[key] = face
	}
	return face, false
}

func normalizeBasicText(s string) string {
	return strings.NewReplacer("—", "-", "…", "...", "·", ".").Replace(s)
}

// MeasureText implements gfx.TextMeasurer in logical points.
func (e *FontEngine) MeasureText(text string, spec gfx.FontSpec) gfx.TextMetrics {
	size := spec.Size
	if size <= 0 {
		size = 11
	}
	fs := e.acquireFaceSet()
	defer e.releaseFaceSet(fs)
	face, isBasic := e.faceFrom(fs, size)
	if isBasic {
		text = normalizeBasicText(text)
	}
	adv := float64(font.MeasureString(face, text)) / 64.0
	m := face.Metrics()
	ascent := float64(m.Ascent) / 64.0
	descent := float64(m.Descent) / 64.0
	h := ascent + descent
	if h <= 0 {
		h = size * 1.2
	}
	return gfx.TextMetrics{
		Width:   adv,
		Height:  h,
		Ascent:  ascent,
		Descent: descent,
	}
}
