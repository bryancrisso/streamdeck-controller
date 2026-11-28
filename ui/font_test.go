package ui

import (
	"image"
	"image/color"
	"sync"
	"testing"
)

func countNonBlackPixels(img *image.RGBA) int {
	n := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if c.R > 0 || c.G > 0 || c.B > 0 {
				n++
			}
		}
	}
	return n
}

func TestBuiltinAndVectorFonts(t *testing.T) {
	goReg, err := NewGoRegular(14)
	if err != nil {
		t.Fatalf("NewGoRegular: %v", err)
	}
	goBold, err := NewGoBold(16)
	if err != nil {
		t.Fatalf("NewGoBold: %v", err)
	}
	goMono, err := NewGoMono(12)
	if err != nil {
		t.Fatalf("NewGoMono: %v", err)
	}

	fonts := []struct {
		name string
		font Font
		text string
	}{
		{"PixelFont(1)", NewPixelFont(1), "12:34 AM"},
		{"PixelFont(2)", NewPixelFont(2), "OK!"},
		{"SevenSegFont", NewSevenSegFont(24, 40, 4), "08:45"},
		{"BasicFont", NewBasicFont(), "CPU 42C"},
		{"GoRegular", goReg, "Alarm"},
		{"GoBold", goBold, "07:00"},
		{"GoMono", goMono, "12:34"},
	}

	for _, tc := range fonts {
		t.Run(tc.name, func(t *testing.T) {
			w, h := tc.font.Measure(tc.text)
			if w <= 0 || h <= 0 {
				t.Fatalf("Measure(%q) = (%d, %d), want > 0", tc.text, w, h)
			}
			dst := image.NewRGBA(image.Rect(0, 0, 144, 72))
			DrawTextCentered(dst, dst.Bounds(), tc.font, tc.text, color.White)
			if px := countNonBlackPixels(dst); px == 0 {
				t.Fatalf("DrawTextCentered(%q) produced 0 lit pixels", tc.text)
			}
		})
	}
}

func TestVectorFontConcurrentUse(t *testing.T) {
	f, err := NewGoBold(14)
	if err != nil {
		t.Fatalf("NewGoBold: %v", err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dst := image.NewRGBA(image.Rect(0, 0, 72, 72))
			for j := 0; j < 20; j++ {
				w, h := f.Measure("12:34")
				if w <= 0 || h <= 0 {
					t.Errorf("unexpected measure (%d, %d)", w, h)
				}
				DrawTextCentered(dst, dst.Bounds(), f, "12:34", color.White)
			}
		}()
	}
	wg.Wait()
}
