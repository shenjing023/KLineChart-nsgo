// Package raster provides a pooled, pure-Go software rasterizer for gfx.Tape
// used by offscreen image and PNG export without depending on NSGo.
package raster

import (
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
	sysFontOnce sync.Once
	sysFont     *opentype.Font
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
	var f *opentype.Font
	if len(fontData) > 0 {
		f = parseFontBytes(fontData)
	}
	if f == nil {
		f = loadSystemFont()
	}
	e := &FontEngine{ot: f}
	e.pool.New = func() any {
		return &faceSet{faces: make(map[int]font.Face, 4)}
	}
	return e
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
