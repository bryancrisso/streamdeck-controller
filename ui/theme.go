package ui

import "image/color"

// Theme defines the color palette used across Layer 2 widgets and pages.
type Theme struct {
	Background     color.RGBA
	Surface        color.RGBA
	SurfacePressed color.RGBA
	Border         color.RGBA
	Text           color.RGBA
	TextMuted      color.RGBA
	Accent         color.RGBA
	Success        color.RGBA
	Warning        color.RGBA
	Danger         color.RGBA
}

// ThemeDark is a high-contrast dark dashboard palette.
var ThemeDark = Theme{
	Background:     color.RGBA{R: 12, G: 14, B: 18, A: 255},
	Surface:        color.RGBA{R: 28, G: 32, B: 42, A: 255},
	SurfacePressed: color.RGBA{R: 56, G: 64, B: 84, A: 255},
	Border:         color.RGBA{R: 60, G: 68, B: 86, A: 255},
	Text:           color.RGBA{R: 242, G: 245, B: 250, A: 255},
	TextMuted:      color.RGBA{R: 150, G: 160, B: 178, A: 255},
	Accent:         color.RGBA{R: 56, G: 189, B: 248, A: 255},
	Success:        color.RGBA{R: 52, G: 211, B: 153, A: 255},
	Warning:        color.RGBA{R: 251, G: 191, B: 36, A: 255},
	Danger:         color.RGBA{R: 244, G: 63, B: 94, A: 255},
}

// ThemeNight is a low-glare bedside palette for dimmed night mode.
var ThemeNight = Theme{
	Background:     color.RGBA{R: 0, G: 0, B: 0, A: 255},
	Surface:        color.RGBA{R: 16, G: 4, B: 4, A: 255},
	SurfacePressed: color.RGBA{R: 48, G: 12, B: 12, A: 255},
	Border:         color.RGBA{R: 64, G: 18, B: 18, A: 255},
	Text:           color.RGBA{R: 210, G: 55, B: 45, A: 255},
	TextMuted:      color.RGBA{R: 128, G: 36, B: 30, A: 255},
	Accent:         color.RGBA{R: 220, G: 95, B: 40, A: 255},
	Success:        color.RGBA{R: 150, G: 90, B: 40, A: 255},
	Warning:        color.RGBA{R: 220, G: 110, B: 30, A: 255},
	Danger:         color.RGBA{R: 235, G: 45, B: 45, A: 255},
}

func (t Theme) isZero() bool {
	return t == (Theme{})
}
