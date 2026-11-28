package streamdeck

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
)

const defaultJPEGQuality = 90

// SolidColorImage creates an RGBA image of size w x h filled with c.
func SolidColorImage(w, h int, c color.Color) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: c}, image.Point{}, draw.Src)
	return img
}

// EncodeKeyImage resizes img to the model's key dimensions, applies any required
// hardware rotation, and encodes it as a baseline JPEG ready for SetKeyJPEG.
func EncodeKeyImage(m Model, img image.Image, quality int) ([]byte, error) {
	if img == nil {
		return nil, errors.New("streamdeck: nil image")
	}
	if quality <= 0 || quality > 100 {
		quality = defaultJPEGQuality
	}

	prepared := prepareKeyRGBA(m, img)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, prepared, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func prepareKeyRGBA(m Model, src image.Image) *image.RGBA {
	sb := src.Bounds()
	w, h := m.KeyWidth, m.KeyHeight
	dst := image.NewRGBA(image.Rect(0, 0, w, h))

	if sb.Empty() {
		return dst
	}

	sw, sh := sb.Dx(), sb.Dy()
	if sw == w && sh == h {
		for y := 0; y < h; y++ {
			dy := y
			if m.Rotate180 {
				dy = h - 1 - y
			}
			for x := 0; x < w; x++ {
				dx := x
				if m.Rotate180 {
					dx = w - 1 - x
				}
				dst.Set(dx, dy, src.At(sb.Min.X+x, sb.Min.Y+y))
			}
		}
		return dst
	}

	// Bilinear resampling for arbitrary input image sizes.
	for y := 0; y < h; y++ {
		sy := (float64(y)+0.5)*float64(sh)/float64(h) - 0.5
		if sy < 0 {
			sy = 0
		}
		y0 := int(math.Floor(sy))
		y1 := y0 + 1
		if y1 >= sh {
			y1 = sh - 1
		}
		wy := sy - float64(y0)

		dy := y
		if m.Rotate180 {
			dy = h - 1 - y
		}

		for x := 0; x < w; x++ {
			sx := (float64(x)+0.5)*float64(sw)/float64(w) - 0.5
			if sx < 0 {
				sx = 0
			}
			x0 := int(math.Floor(sx))
			x1 := x0 + 1
			if x1 >= sw {
				x1 = sw - 1
			}
			wx := sx - float64(x0)

			c00 := color.NRGBAModel.Convert(src.At(sb.Min.X+x0, sb.Min.Y+y0)).(color.NRGBA)
			c10 := color.NRGBAModel.Convert(src.At(sb.Min.X+x1, sb.Min.Y+y0)).(color.NRGBA)
			c01 := color.NRGBAModel.Convert(src.At(sb.Min.X+x0, sb.Min.Y+y1)).(color.NRGBA)
			c11 := color.NRGBAModel.Convert(src.At(sb.Min.X+x1, sb.Min.Y+y1)).(color.NRGBA)

			dx := x
			if m.Rotate180 {
				dx = w - 1 - x
			}

			dst.Set(dx, dy, color.NRGBA{
				R: bilerp(c00.R, c10.R, c01.R, c11.R, wx, wy),
				G: bilerp(c00.G, c10.G, c01.G, c11.G, wx, wy),
				B: bilerp(c00.B, c10.B, c01.B, c11.B, wx, wy),
				A: bilerp(c00.A, c10.A, c01.A, c11.A, wx, wy),
			})
		}
	}
	return dst
}

func bilerp(c00, c10, c01, c11 uint8, wx, wy float64) uint8 {
	top := float64(c00)*(1-wx) + float64(c10)*wx
	bot := float64(c01)*(1-wx) + float64(c11)*wx
	v := top*(1-wy) + bot*wy + 0.5
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}
