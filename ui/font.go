package ui

import (
	"image"
	"image/color"
	"image/draw"
	"os"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Align specifies horizontal or vertical alignment within a rectangle.
type Align int

const (
	AlignStart Align = iota
	AlignCenter
	AlignEnd
)

// Font renders and measures single-line text onto a destination image.
type Font interface {
	Measure(text string) (width, height int)
	Draw(dst draw.Image, x, y int, text string, col color.Color)
}

// DrawTextCentered draws text centered both horizontally and vertically inside r.
func DrawTextCentered(dst draw.Image, r image.Rectangle, f Font, text string, col color.Color) {
	DrawTextAligned(dst, r, f, text, col, AlignCenter, AlignCenter)
}

// DrawTextAligned draws text aligned inside r according to hAlign and vAlign.
func DrawTextAligned(dst draw.Image, r image.Rectangle, f Font, text string, col color.Color, hAlign, vAlign Align) {
	if dst == nil || f == nil || text == "" || r.Empty() {
		return
	}
	w, h := f.Measure(text)
	var x, y int
	switch hAlign {
	case AlignStart:
		x = r.Min.X
	case AlignCenter:
		x = r.Min.X + (r.Dx()-w)/2
	case AlignEnd:
		x = r.Max.X - w
	}
	switch vAlign {
	case AlignStart:
		y = r.Min.Y
	case AlignCenter:
		y = r.Min.Y + (r.Dy()-h)/2
	case AlignEnd:
		y = r.Max.Y - h
	}
	f.Draw(dst, x, y, text, col)
}

// PixelFont is a crisp built-in 5x7 bitmap font scaled by an integer factor.
type PixelFont struct {
	Scale   int
	Spacing int
}

// NewPixelFont creates a built-in 5x7 bitmap font with integer pixel scaling.
func NewPixelFont(scale int) *PixelFont {
	if scale < 1 {
		scale = 1
	}
	return &PixelFont{
		Scale:   scale,
		Spacing: scale,
	}
}

// Measure returns the bounding width and height of text in pixels.
func (f *PixelFont) Measure(text string) (int, int) {
	runes := []rune(text)
	if len(runes) == 0 {
		return 0, 0
	}
	scale := maxInt(1, f.Scale)
	spacing := f.Spacing
	if spacing < 0 {
		spacing = 0
	}
	glyphW := 5 * scale
	return len(runes)*glyphW + (len(runes)-1)*spacing, 7 * scale
}

// Draw renders text onto dst with top-left corner at (x, y).
func (f *PixelFont) Draw(dst draw.Image, x, y int, text string, col color.Color) {
	if dst == nil || text == "" {
		return
	}
	scale := maxInt(1, f.Scale)
	spacing := f.Spacing
	if spacing < 0 {
		spacing = 0
	}
	glyphW := 5 * scale
	rgba := color.RGBAModel.Convert(col).(color.RGBA)
	bounds := dst.Bounds()

	cx := x
	for _, r := range text {
		glyph, ok := lookupPixelGlyph(r)
		if !ok {
			glyph = pixelGlyphFallback
		}
		for row := 0; row < 7; row++ {
			bits := glyph[row]
			for colIdx := 0; colIdx < 5; colIdx++ {
				if bits&(1<<(4-colIdx)) == 0 {
					continue
				}
				px0 := cx + colIdx*scale
				py0 := y + row*scale
				for sy := 0; sy < scale; sy++ {
					py := py0 + sy
					if py < bounds.Min.Y || py >= bounds.Max.Y {
						continue
					}
					for sx := 0; sx < scale; sx++ {
						px := px0 + sx
						if px < bounds.Min.X || px >= bounds.Max.X {
							continue
						}
						if dstRGBA, ok := dst.(*image.RGBA); ok {
							blendPixel(dstRGBA, px, py, rgba)
						} else {
							dst.Set(px, py, rgba)
						}
					}
				}
			}
		}
		cx += glyphW + spacing
	}
}

var pixelGlyphFallback = [7]uint8{0x1F, 0x11, 0x11, 0x11, 0x11, 0x11, 0x1F}

func lookupPixelGlyph(r rune) ([7]uint8, bool) {
	if r >= 'a' && r <= 'z' {
		r = r - 'a' + 'A'
	}
	g, ok := pixelGlyphs[r]
	return g, ok
}

var pixelGlyphs = map[rune][7]uint8{
	' ':  {0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
	'0':  {0x0E, 0x11, 0x13, 0x15, 0x19, 0x11, 0x0E},
	'1':  {0x04, 0x0C, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'2':  {0x0E, 0x11, 0x01, 0x02, 0x04, 0x08, 0x1F},
	'3':  {0x1F, 0x02, 0x04, 0x02, 0x01, 0x11, 0x0E},
	'4':  {0x02, 0x06, 0x0A, 0x12, 0x1F, 0x02, 0x02},
	'5':  {0x1F, 0x10, 0x1E, 0x01, 0x01, 0x11, 0x0E},
	'6':  {0x06, 0x08, 0x10, 0x1E, 0x11, 0x11, 0x0E},
	'7':  {0x1F, 0x01, 0x02, 0x04, 0x08, 0x08, 0x08},
	'8':  {0x0E, 0x11, 0x11, 0x0E, 0x11, 0x11, 0x0E},
	'9':  {0x0E, 0x11, 0x11, 0x0F, 0x01, 0x02, 0x0C},
	'A':  {0x0E, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'B':  {0x1E, 0x11, 0x11, 0x1E, 0x11, 0x11, 0x1E},
	'C':  {0x0E, 0x11, 0x10, 0x10, 0x10, 0x11, 0x0E},
	'D':  {0x1C, 0x12, 0x11, 0x11, 0x11, 0x12, 0x1C},
	'E':  {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x1F},
	'F':  {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x10},
	'G':  {0x0E, 0x11, 0x10, 0x17, 0x11, 0x11, 0x0F},
	'H':  {0x11, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'I':  {0x0E, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'J':  {0x07, 0x02, 0x02, 0x02, 0x02, 0x12, 0x0C},
	'K':  {0x11, 0x12, 0x14, 0x18, 0x14, 0x12, 0x11},
	'L':  {0x10, 0x10, 0x10, 0x10, 0x10, 0x10, 0x1F},
	'M':  {0x11, 0x1B, 0x15, 0x15, 0x11, 0x11, 0x11},
	'N':  {0x11, 0x19, 0x15, 0x13, 0x11, 0x11, 0x11},
	'O':  {0x0E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'P':  {0x1E, 0x11, 0x11, 0x1E, 0x10, 0x10, 0x10},
	'Q':  {0x0E, 0x11, 0x11, 0x11, 0x15, 0x12, 0x0D},
	'R':  {0x1E, 0x11, 0x11, 0x1E, 0x14, 0x12, 0x11},
	'S':  {0x0E, 0x11, 0x10, 0x0E, 0x01, 0x11, 0x0E},
	'T':  {0x1F, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04},
	'U':  {0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'V':  {0x11, 0x11, 0x11, 0x11, 0x11, 0x0A, 0x04},
	'W':  {0x11, 0x11, 0x11, 0x15, 0x15, 0x1B, 0x11},
	'X':  {0x11, 0x11, 0x0A, 0x04, 0x0A, 0x11, 0x11},
	'Y':  {0x11, 0x11, 0x0A, 0x04, 0x04, 0x04, 0x04},
	'Z':  {0x1F, 0x01, 0x02, 0x04, 0x08, 0x10, 0x1F},
	':':  {0x00, 0x04, 0x04, 0x00, 0x04, 0x04, 0x00},
	'.':  {0x00, 0x00, 0x00, 0x00, 0x00, 0x0C, 0x0C},
	',':  {0x00, 0x00, 0x00, 0x00, 0x04, 0x04, 0x08},
	'-':  {0x00, 0x00, 0x00, 0x1F, 0x00, 0x00, 0x00},
	'+':  {0x00, 0x04, 0x04, 0x1F, 0x04, 0x04, 0x00},
	'/':  {0x01, 0x02, 0x02, 0x04, 0x08, 0x08, 0x10},
	'%':  {0x18, 0x19, 0x02, 0x04, 0x08, 0x13, 0x03},
	'!':  {0x04, 0x04, 0x04, 0x04, 0x04, 0x00, 0x04},
	'?':  {0x0E, 0x11, 0x01, 0x02, 0x04, 0x00, 0x04},
	'°':  {0x06, 0x09, 0x09, 0x06, 0x00, 0x00, 0x00},
	'(':  {0x02, 0x04, 0x08, 0x08, 0x08, 0x04, 0x02},
	')':  {0x08, 0x04, 0x02, 0x02, 0x02, 0x04, 0x08},
	'[':  {0x0E, 0x08, 0x08, 0x08, 0x08, 0x08, 0x0E},
	']':  {0x0E, 0x02, 0x02, 0x02, 0x02, 0x02, 0x0E},
	'_':  {0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x1F},
	'\'': {0x04, 0x04, 0x08, 0x00, 0x00, 0x00, 0x00},
	'"':  {0x0A, 0x0A, 0x14, 0x00, 0x00, 0x00, 0x00},
	'|':  {0x04, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04},
	'*':  {0x00, 0x15, 0x0E, 0x1F, 0x0E, 0x15, 0x00},
	'#':  {0x0A, 0x1F, 0x0A, 0x0A, 0x1F, 0x0A, 0x00},
}

// SevenSegFont renders geometric 7-segment digits ideal for alarm clocks and timers.
type SevenSegFont struct {
	DigitWidth  int
	DigitHeight int
	Thickness   int
	Spacing     int
	GhostColor  *color.RGBA
}

// NewSevenSegFont creates a geometric 7-segment display renderer.
func NewSevenSegFont(digitW, digitH, thickness int) *SevenSegFont {
	if digitW < 8 {
		digitW = 8
	}
	if digitH < 14 {
		digitH = 14
	}
	if thickness < 2 {
		thickness = 2
	}
	return &SevenSegFont{
		DigitWidth:  digitW,
		DigitHeight: digitH,
		Thickness:   thickness,
		Spacing:     maxInt(2, thickness),
	}
}

func (f *SevenSegFont) charWidth(r rune) int {
	switch r {
	case ':', '.':
		return maxInt(4, f.Thickness+2)
	default:
		return f.DigitWidth
	}
}

// Measure returns the bounding width and height of text in pixels.
func (f *SevenSegFont) Measure(text string) (int, int) {
	runes := []rune(text)
	if len(runes) == 0 {
		return 0, 0
	}
	totalW := 0
	for i, r := range runes {
		totalW += f.charWidth(r)
		if i > 0 {
			totalW += f.Spacing
		}
	}
	return totalW, f.DigitHeight
}

// Draw renders 7-segment text onto dst with top-left corner at (x, y).
func (f *SevenSegFont) Draw(dst draw.Image, x, y int, text string, col color.Color) {
	dstRGBA, ok := dst.(*image.RGBA)
	if !ok {
		return
	}
	rgba := color.RGBAModel.Convert(col).(color.RGBA)
	cx := x
	for _, r := range text {
		switch r {
		case ':':
			dotR := maxInt(2, f.Thickness)
			dotX := cx + (f.charWidth(r)-dotR)/2
			FillRoundedRect(dstRGBA, image.Rect(dotX, y+f.DigitHeight/3-dotR/2, dotX+dotR, y+f.DigitHeight/3+dotR-dotR/2), dotR/2, rgba)
			FillRoundedRect(dstRGBA, image.Rect(dotX, y+2*f.DigitHeight/3-dotR/2, dotX+dotR, y+2*f.DigitHeight/3+dotR-dotR/2), dotR/2, rgba)
		case '.':
			dotR := maxInt(2, f.Thickness)
			dotX := cx + (f.charWidth(r)-dotR)/2
			FillRoundedRect(dstRGBA, image.Rect(dotX, y+f.DigitHeight-dotR, dotX+dotR, y+f.DigitHeight), dotR/2, rgba)
		case ' ':
		default:
			mask, known := sevenSegMask(r)
			if !known {
				mask = 0
			}
			f.drawDigit(dstRGBA, cx, y, mask, rgba)
		}
		cx += f.charWidth(r) + f.Spacing
	}
}

// Segment bit positions: bit 0=A (top), 1=B (top-right), 2=C (bot-right),
// 3=D (bottom), 4=E (bot-left), 5=F (top-left), 6=G (middle).
func sevenSegMask(r rune) (uint8, bool) {
	switch r {
	case '0':
		return 0b0111111, true
	case '1':
		return 0b0000110, true
	case '2':
		return 0b1011011, true
	case '3':
		return 0b1001111, true
	case '4':
		return 0b1100110, true
	case '5':
		return 0b1101101, true
	case '6':
		return 0b1111101, true
	case '7':
		return 0b0000111, true
	case '8':
		return 0b1111111, true
	case '9':
		return 0b1101111, true
	case '-':
		return 0b1000000, true
	case 'A', 'a':
		return 0b1110111, true
	case 'P', 'p':
		return 0b1110011, true
	case 'M', 'm':
		return 0b0110111, true
	default:
		return 0, false
	}
}

func (f *SevenSegFont) drawDigit(dst *image.RGBA, x, y int, mask uint8, onCol color.RGBA) {
	w, h, t := f.DigitWidth, f.DigitHeight, f.Thickness
	gap := maxInt(1, t/4)
	midY := h / 2
	rad := maxInt(1, t/3)

	segs := [7]image.Rectangle{
		image.Rect(x+t/2+gap, y, x+w-t/2-gap, y+t),                       // A
		image.Rect(x+w-t, y+t/2+gap, x+w, y+midY-gap),                    // B
		image.Rect(x+w-t, y+midY+gap, x+w, y+h-t/2-gap),                  // C
		image.Rect(x+t/2+gap, y+h-t, x+w-t/2-gap, y+h),                   // D
		image.Rect(x, y+midY+gap, x+t, y+h-t/2-gap),                      // E
		image.Rect(x, y+t/2+gap, x+t, y+midY-gap),                        // F
		image.Rect(x+t/2+gap, y+midY-t/2, x+w-t/2-gap, y+midY+t-t/2),     // G
	}

	for i, r := range segs {
		lit := mask&(1<<i) != 0
		if lit {
			FillRoundedRect(dst, r, rad, onCol)
		} else if f.GhostColor != nil {
			FillRoundedRect(dst, r, rad, *f.GhostColor)
		}
	}
}

// VectorFont wraps a golang.org/x/image/font.Face with synchronization so it is
// safe for concurrent Measure and Draw calls across widgets.
type VectorFont struct {
	mu      sync.Mutex
	face    font.Face
	ascent  int
	height  int
}

// NewFaceFont wraps an existing golang.org/x/image/font.Face.
func NewFaceFont(face font.Face) Font {
	m := face.Metrics()
	ascent := m.Ascent.Ceil()
	height := (m.Ascent + m.Descent).Ceil()
	if height <= 0 {
		height = ascent
	}
	return &VectorFont{
		face:   face,
		ascent: ascent,
		height: height,
	}
}

// NewBasicFont returns golang.org/x/image/font/basicfont.Face7x13 wrapped as a Font.
func NewBasicFont() Font {
	return NewFaceFont(basicfont.Face7x13)
}

// LoadOpenType parses TTF/OTF bytes and creates a rasterized vector Font at sizePt.
func LoadOpenType(ttfBytes []byte, sizePt float64) (Font, error) {
	parsed, err := opentype.Parse(ttfBytes)
	if err != nil {
		return nil, err
	}
	face, err := opentype.NewFace(parsed, &opentype.FaceOptions{
		Size:    sizePt,
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return nil, err
	}
	return NewFaceFont(face), nil
}

// LoadOpenTypeFile reads a TTF/OTF file from disk and creates a Font at sizePt.
func LoadOpenTypeFile(path string, sizePt float64) (Font, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return LoadOpenType(data, sizePt)
}

// NewGoRegular creates an embedded Go Regular vector font at sizePt.
func NewGoRegular(sizePt float64) (Font, error) {
	return LoadOpenType(goregular.TTF, sizePt)
}

// NewGoBold creates an embedded Go Bold vector font at sizePt.
func NewGoBold(sizePt float64) (Font, error) {
	return LoadOpenType(gobold.TTF, sizePt)
}

// NewGoMono creates an embedded Go Mono vector font at sizePt.
func NewGoMono(sizePt float64) (Font, error) {
	return LoadOpenType(gomono.TTF, sizePt)
}

// NewGoMonoBold creates an embedded Go Mono Bold vector font at sizePt.
func NewGoMonoBold(sizePt float64) (Font, error) {
	return LoadOpenType(gomonobold.TTF, sizePt)
}

// Measure returns the bounding width and height of text in pixels.
func (f *VectorFont) Measure(text string) (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if text == "" {
		return 0, 0
	}
	adv := font.MeasureString(f.face, text)
	w := adv.Ceil()
	if w < 1 {
		w = 1
	}
	return w, f.height
}

// Draw renders text onto dst with top-left corner at (x, y).
func (f *VectorFont) Draw(dst draw.Image, x, y int, text string, col color.Color) {
	if dst == nil || text == "" {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()

	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(col),
		Face: f.face,
		Dot:  fixed.P(x, y+f.ascent),
	}
	d.DrawString(text)
}
