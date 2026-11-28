package ui

import (
	"image"
	"image/color"
	"sync"
)

var (
	sharedLabelFont = NewPixelFont(1)
	sharedValueFont = NewPixelFont(2)
)

func drawTileCard(tile *image.RGBA, theme Theme, pressed bool, bgOverride, borderOverride *color.RGBA) {
	bg := theme.Surface
	if pressed {
		bg = theme.SurfacePressed
	}
	if bgOverride != nil {
		bg = *bgOverride
		if pressed {
			bg = lightenRGBA(bg, 28)
		}
	}
	border := theme.Border
	if borderOverride != nil {
		border = *borderOverride
	}
	b := tile.Bounds().Inset(2)
	FillRoundedRect(tile, b, 10, bg)
	StrokeRoundedRect(tile, b, 10, 1, border)
}

func lightenRGBA(c color.RGBA, delta uint8) color.RGBA {
	add := func(v uint8) uint8 {
		if int(v)+int(delta) > 255 {
			return 255
		}
		return v + delta
	}
	return color.RGBA{R: add(c.R), G: add(c.G), B: add(c.B), A: c.A}
}

func drawBadge(tile *image.RGBA, badge string, bg, fg color.RGBA) {
	if badge == "" {
		return
	}
	tw, th := sharedLabelFont.Measure(badge)
	bw := tw + 8
	bh := th + 4
	b := tile.Bounds()
	r := image.Rect(b.Max.X-bw-4, b.Min.Y+4, b.Max.X-4, b.Min.Y+4+bh)
	FillRoundedRect(tile, r, bh/2, bg)
	DrawTextCentered(tile, r, sharedLabelFont, badge, fg)
}

// ActionButton is a 1x1 tactile button supporting an icon, label, badge,
// tap callback, and long-press callback.
type ActionButton struct {
	mu          sync.RWMutex
	Icon        Icon
	Label       string
	Badge       string
	Font        Font
	BgColor     *color.RGBA
	FgColor     *color.RGBA
	OnTap       func()
	OnLongPress func()
	pressed     bool
}

// SetLabel updates the button's caption.
func (b *ActionButton) SetLabel(label string) {
	b.mu.Lock()
	b.Label = label
	b.mu.Unlock()
}

// SetBadge updates the button's corner badge text.
func (b *ActionButton) SetBadge(badge string) {
	b.mu.Lock()
	b.Badge = badge
	b.mu.Unlock()
}

// Render draws the button onto tiles[0].
func (b *ActionButton) Render(ctx RenderContext, rect Rect, tiles []*image.RGBA) {
	if len(tiles) == 0 {
		return
	}
	tile := tiles[0]

	b.mu.RLock()
	icon := b.Icon
	label := b.Label
	badge := b.Badge
	f := b.Font
	bg := b.BgColor
	fg := b.FgColor
	pressed := b.pressed
	b.mu.RUnlock()

	if f == nil {
		f = sharedLabelFont
	}
	textCol := ctx.Theme.Text
	if fg != nil {
		textCol = *fg
	}

	drawTileCard(tile, ctx.Theme, pressed, bg, nil)

	bounds := tile.Bounds()
	switch {
	case icon != IconNone && label != "":
		iconRect := image.Rect(bounds.Min.X+18, bounds.Min.Y+10, bounds.Max.X-18, bounds.Min.Y+46)
		DrawIcon(tile, iconRect, icon, textCol)
		labelRect := image.Rect(bounds.Min.X+4, bounds.Min.Y+48, bounds.Max.X-4, bounds.Max.Y-6)
		DrawTextCentered(tile, labelRect, f, label, textCol)
	case icon != IconNone:
		DrawIcon(tile, bounds.Inset(16), icon, textCol)
	case label != "":
		DrawTextCentered(tile, bounds.Inset(6), f, label, textCol)
	}

	drawBadge(tile, badge, ctx.Theme.Accent, ctx.Theme.Background)
}

// HandleGesture updates pressed highlight and triggers OnTap / OnLongPress.
func (b *ActionButton) HandleGesture(ev GestureEvent, localCol, localRow int) {
	var cb func()
	b.mu.Lock()
	switch ev.Kind {
	case GesturePress:
		b.pressed = true
	case GestureRelease:
		b.pressed = false
	case GestureTap:
		cb = b.OnTap
	case GestureLongPress:
		cb = b.OnLongPress
	}
	b.mu.Unlock()

	if cb != nil {
		cb()
	}
}

// ToggleButton is a 1x1 stateful on/off button with a bottom status indicator bar.
type ToggleButton struct {
	mu       sync.RWMutex
	Label    string
	OnLabel  string
	OffLabel string
	OnIcon   Icon
	OffIcon  Icon
	Font     Font
	OnColor  *color.RGBA
	OnChange func(on bool)
	on       bool
	pressed  bool
}

// NewToggleButton creates a ToggleButton with initial state.
func NewToggleButton(label string, initial bool, onChange func(bool)) *ToggleButton {
	return &ToggleButton{
		Label:    label,
		OnChange: onChange,
		on:       initial,
	}
}

// On reports the current toggle state.
func (t *ToggleButton) On() bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.on
}

// SetOn updates the toggle state programmatically.
func (t *ToggleButton) SetOn(on bool) {
	t.mu.Lock()
	t.on = on
	t.mu.Unlock()
}

// Render draws the toggle button onto tiles[0].
func (t *ToggleButton) Render(ctx RenderContext, rect Rect, tiles []*image.RGBA) {
	if len(tiles) == 0 {
		return
	}
	tile := tiles[0]

	t.mu.RLock()
	on := t.on
	pressed := t.pressed
	label := t.Label
	if on && t.OnLabel != "" {
		label = t.OnLabel
	} else if !on && t.OffLabel != "" {
		label = t.OffLabel
	}
	icon := t.OffIcon
	if on && t.OnIcon != IconNone {
		icon = t.OnIcon
	}
	f := t.Font
	onCol := t.OnColor
	t.mu.RUnlock()

	if f == nil {
		f = sharedLabelFont
	}

	accent := ctx.Theme.Success
	if onCol != nil {
		accent = *onCol
	}
	border := ctx.Theme.Border
	fg := ctx.Theme.TextMuted
	barCol := ctx.Theme.Border
	if on {
		border = accent
		fg = ctx.Theme.Text
		barCol = accent
	}

	drawTileCard(tile, ctx.Theme, pressed, nil, &border)

	b := tile.Bounds()
	if icon != IconNone {
		DrawIcon(tile, image.Rect(b.Min.X+20, b.Min.Y+8, b.Max.X-20, b.Min.Y+40), icon, fg)
		if label != "" {
			DrawTextCentered(tile, image.Rect(b.Min.X+4, b.Min.Y+40, b.Max.X-4, b.Min.Y+58), f, label, fg)
		}
	} else if label != "" {
		DrawTextCentered(tile, image.Rect(b.Min.X+4, b.Min.Y+10, b.Max.X-4, b.Min.Y+54), f, label, fg)
	}

	bar := image.Rect(b.Min.X+12, b.Max.Y-11, b.Max.X-12, b.Max.Y-6)
	FillRoundedRect(tile, bar, 2, barCol)
}

// HandleGesture flips state on tap and invokes OnChange.
func (t *ToggleButton) HandleGesture(ev GestureEvent, localCol, localRow int) {
	var (
		cb      func(bool)
		nextVal bool
		fire    bool
	)
	t.mu.Lock()
	switch ev.Kind {
	case GesturePress:
		t.pressed = true
	case GestureRelease:
		t.pressed = false
	case GestureTap:
		t.on = !t.on
		nextVal = t.on
		cb = t.OnChange
		fire = true
	}
	t.mu.Unlock()

	if fire && cb != nil {
		cb(nextVal)
	}
}

// NavAction specifies the page stack navigation operation performed by NavButton.
type NavAction int

const (
	NavNext NavAction = iota
	NavPrev
	NavHome
	NavBack
	NavSwitch
)

// NavButton is a 1x1 page navigation control with optional page-indicator dots.
type NavButton struct {
	mu         sync.RWMutex
	Action     NavAction
	TargetPage string
	Pages      *PageStack
	Label      string
	Icon       Icon
	Font       Font
	ShowDots   bool
	pressed    bool
}

// Render draws the navigation button and optional page indicator dots.
func (n *NavButton) Render(ctx RenderContext, rect Rect, tiles []*image.RGBA) {
	if len(tiles) == 0 {
		return
	}
	tile := tiles[0]

	n.mu.RLock()
	action := n.Action
	pages := n.Pages
	label := n.Label
	icon := n.Icon
	f := n.Font
	showDots := n.ShowDots
	pressed := n.pressed
	n.mu.RUnlock()

	if f == nil {
		f = sharedLabelFont
	}
	if icon == IconNone {
		switch action {
		case NavNext:
			icon = IconRight
		case NavPrev:
			icon = IconLeft
		case NavHome:
			icon = IconHome
		case NavBack:
			icon = IconBack
		case NavSwitch:
			icon = IconRight
		}
	}

	drawTileCard(tile, ctx.Theme, pressed, nil, nil)
	b := tile.Bounds()

	iconBottom := b.Min.Y + 46
	if label == "" && !showDots {
		DrawIcon(tile, b.Inset(18), icon, ctx.Theme.Accent)
		return
	}
	DrawIcon(tile, image.Rect(b.Min.X+20, b.Min.Y+8, b.Max.X-20, iconBottom-4), icon, ctx.Theme.Accent)
	if label != "" {
		DrawTextCentered(tile, image.Rect(b.Min.X+4, iconBottom-4, b.Max.X-4, b.Max.Y-14), f, label, ctx.Theme.Text)
	}

	if showDots && pages != nil {
		count := pages.Count()
		idx := pages.Index()
		if count > 1 && count <= 6 {
			dotR := 3
			gap := 9
			totalW := (count - 1) * gap
			cx0 := b.Min.X + (b.Dx()-totalW)/2
			cy := b.Max.Y - 9
			for i := 0; i < count; i++ {
				col := ctx.Theme.TextMuted
				if i == idx {
					col = ctx.Theme.Accent
				}
				fillCircle(tile, cx0+i*gap, cy, dotR, col)
			}
		}
	}
}

// HandleGesture executes the configured PageStack transition on tap.
func (n *NavButton) HandleGesture(ev GestureEvent, localCol, localRow int) {
	var (
		action NavAction
		target string
		pages  *PageStack
		fire   bool
	)
	n.mu.Lock()
	switch ev.Kind {
	case GesturePress:
		n.pressed = true
	case GestureRelease:
		n.pressed = false
	case GestureTap:
		action = n.Action
		target = n.TargetPage
		pages = n.Pages
		fire = pages != nil
	}
	n.mu.Unlock()

	if !fire {
		return
	}
	switch action {
	case NavNext:
		pages.Next()
	case NavPrev:
		pages.Prev()
	case NavHome:
		if pages.Count() > 0 {
			for pages.Pop() {
			}
		}
	case NavBack:
		pages.Pop()
	case NavSwitch:
		if target != "" {
			_ = pages.Switch(target)
		}
	}
}
