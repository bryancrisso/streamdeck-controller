package ui

import (
	"context"
	"hash/fnv"
	"image"
	"sync"
	"sync/atomic"
	"time"

	"streamdeck"
)

// DeckTarget abstracts *streamdeck.Deck so the UI renderer can be tested cleanly.
type DeckTarget interface {
	Model() streamdeck.Model
	SetKeyImage(key int, img image.Image) error
	SetBrightness(percent uint8) error
	ClearKey(key int) error
	ClearAll() error
	EventsWithOptions(ctx context.Context, opts streamdeck.EventOptions) (<-chan streamdeck.KeyEvent, <-chan error)
}

// AppConfig configures the Layer 2 UI runtime.
type AppConfig struct {
	Theme         Theme
	NightTheme    Theme
	FrameInterval time.Duration
	EventOptions  streamdeck.EventOptions
	Gestures      GestureConfig
	Power         PowerConfig
}

// App ties together a DeckTarget, PageStack, PowerController, dirty-key renderer,
// and gesture routing loop.
type App struct {
	deck  DeckTarget
	pages *PageStack
	cfg   AppConfig
	power *PowerController

	renderMu sync.Mutex
	theme    Theme
	night    Theme
	tiles    []*image.RGBA
	hashes   []uint64
	hasHash  []bool
	uploads  atomic.Uint64
}

// NewApp constructs a Layer 2 UI App for deck and pages.
func NewApp(deck DeckTarget, pages *PageStack, cfg AppConfig) *App {
	if cfg.Theme.isZero() {
		cfg.Theme = ThemeDark
	}
	if cfg.NightTheme.isZero() {
		cfg.NightTheme = ThemeNight
	}
	if cfg.FrameInterval <= 0 {
		cfg.FrameInterval = 100 * time.Millisecond
	}
	if cfg.Power == (PowerConfig{}) {
		cfg.Power = DefaultPowerConfig()
	}
	if pages == nil {
		pages = NewPageStack()
	}

	m := deck.Model()
	tiles := make([]*image.RGBA, m.Keys)
	for i := range tiles {
		tiles[i] = image.NewRGBA(image.Rect(0, 0, m.KeyWidth, m.KeyHeight))
	}

	return &App{
		deck:    deck,
		pages:   pages,
		cfg:     cfg,
		power:   NewPowerController(deck, cfg.Power),
		theme:   cfg.Theme,
		night:   cfg.NightTheme,
		tiles:   tiles,
		hashes:  make([]uint64, m.Keys),
		hasHash: make([]bool, m.Keys),
	}
}

// Power returns the App's display power / sleep controller.
func (a *App) Power() *PowerController {
	return a.power
}

// Pages returns the App's PageStack.
func (a *App) Pages() *PageStack {
	return a.pages
}

// SetTheme updates the active theme and invalidates the tile hash cache.
func (a *App) SetTheme(t Theme) {
	a.renderMu.Lock()
	a.theme = t
	for i := range a.hasHash {
		a.hasHash[i] = false
	}
	a.renderMu.Unlock()
}

// Invalidate forces the next RenderFrame to re-upload every tile.
func (a *App) Invalidate() {
	a.renderMu.Lock()
	for i := range a.hasHash {
		a.hasHash[i] = false
	}
	a.renderMu.Unlock()
}

// UploadCount returns the total number of key image uploads performed so far.
func (a *App) UploadCount() uint64 {
	return a.uploads.Load()
}

// TileSnapshot returns a thread-safe copy of the most recently rendered RGBA
// image for key, or nil if key is out of bounds.
func (a *App) TileSnapshot(key int) *image.RGBA {
	a.renderMu.Lock()
	defer a.renderMu.Unlock()
	if key < 0 || key >= len(a.tiles) {
		return nil
	}
	src := a.tiles[key]
	cp := image.NewRGBA(src.Bounds())
	copy(cp.Pix, src.Pix)
	return cp
}

// SimulateTap routes a synthetic tap gesture to the widget currently occupying key
// and triggers an immediate frame re-render.
func (a *App) SimulateTap(key int) error {
	m := a.deck.Model()
	if key < 0 || key >= m.Keys {
		return streamdeck.ErrInvalidKey
	}
	now := time.Now()
	if a.power.State() == PowerAsleep {
		if err := a.power.Wake(); err != nil {
			return err
		}
		a.Invalidate()
		_, err := a.RenderFrame(now)
		return err
	}
	if a.power.State() == PowerDimmed {
		_ = a.power.Wake()
		a.Invalidate()
	}
	if page := a.pages.Current(); page != nil {
		col, row := LocalPos(m.Cols, key)
		if pl, found := page.WidgetAt(col, row); found {
			pl.Widget.HandleGesture(GestureEvent{Key: key, Kind: GesturePress, Time: now}, col-pl.Rect.Col, row-pl.Rect.Row)
			pl.Widget.HandleGesture(GestureEvent{Key: key, Kind: GestureRelease, Time: now}, col-pl.Rect.Col, row-pl.Rect.Row)
			pl.Widget.HandleGesture(GestureEvent{Key: key, Kind: GestureTap, Time: now}, col-pl.Rect.Col, row-pl.Rect.Row)
		}
	}
	_, err := a.RenderFrame(time.Now())
	return err
}

// RenderFrame renders the active page at now and uploads only keys whose
// pixel contents changed since the previous frame.
func (a *App) RenderFrame(now time.Time) (int, error) {
	state := a.power.State()
	if state == PowerAsleep {
		return 0, nil
	}

	a.renderMu.Lock()
	defer a.renderMu.Unlock()

	theme := a.theme
	dimmed := state == PowerDimmed
	if dimmed && !a.night.isZero() {
		theme = a.night
	}

	m := a.deck.Model()
	page := a.pages.Current()

	bg := theme.Background
	if page != nil {
		if pageBG, ok := page.Background(); ok && !dimmed {
			bg = pageBG
		}
	}
	for _, tile := range a.tiles {
		Fill(tile, bg)
	}

	if page != nil {
		rctx := RenderContext{
			Theme:     theme,
			Now:       now,
			KeyWidth:  m.KeyWidth,
			KeyHeight: m.KeyHeight,
			Cols:      m.Cols,
			Rows:      m.Rows,
			Dimmed:    dimmed,
		}
		for _, pl := range page.Placements() {
			sub := make([]*image.RGBA, 0, pl.Rect.W*pl.Rect.H)
			for r := 0; r < pl.Rect.H; r++ {
				for c := 0; c < pl.Rect.W; c++ {
					idx := KeyIndex(m.Cols, pl.Rect.Col+c, pl.Rect.Row+r)
					if idx >= 0 && idx < len(a.tiles) {
						sub = append(sub, a.tiles[idx])
					}
				}
			}
			pl.Widget.Render(rctx, pl.Rect, sub)
		}
	}

	uploaded := 0
	for k, tile := range a.tiles {
		h := hashRGBA(tile.Pix)
		if a.hasHash[k] && a.hashes[k] == h {
			continue
		}
		if err := a.deck.SetKeyImage(k, tile); err != nil {
			return uploaded, err
		}
		a.hashes[k] = h
		a.hasHash[k] = true
		a.uploads.Add(1)
		uploaded++
	}
	return uploaded, nil
}

// Run starts the UI event, gesture, idle power, and render loop until ctx is canceled.
func (a *App) Run(ctx context.Context) error {
	if err := a.power.Apply(); err != nil {
		return err
	}
	if _, err := a.RenderFrame(time.Now()); err != nil {
		return err
	}

	rawEvents, rawErrs := a.deck.EventsWithOptions(ctx, a.cfg.EventOptions)
	filteredEvents := make(chan streamdeck.KeyEvent, cap(rawEvents)+8)
	wakeCh := make(chan struct{}, 1)

	go func() {
		defer close(filteredEvents)
		for {
			select {
			case <-ctx.Done():
				return
			case ev, ok := <-rawEvents:
				if !ok {
					return
				}
				swallow := a.power.OnKeyEvent(ev)
				if a.power.ConsumeWakeNeeded() {
					select {
					case wakeCh <- struct{}{}:
					default:
					}
				}
				if swallow {
					continue
				}
				select {
				case filteredEvents <- ev:
				case <-ctx.Done():
					return
				}
			}
		}
	}()

	gestures := RecognizeGestures(ctx, filteredEvents, a.cfg.Gestures)
	ticker := time.NewTicker(a.cfg.FrameInterval)
	defer ticker.Stop()

	m := a.deck.Model()

	for {
		select {
		case <-ctx.Done():
			return nil

		case err, ok := <-rawErrs:
			if ok && err != nil {
				return err
			}

		case <-wakeCh:
			if err := a.power.Apply(); err != nil {
				return err
			}
			a.Invalidate()
			if _, err := a.RenderFrame(time.Now()); err != nil {
				return err
			}

		case gev, ok := <-gestures:
			if !ok {
				return nil
			}
			if page := a.pages.Current(); page != nil {
				col, row := LocalPos(m.Cols, gev.Key)
				if pl, found := page.WidgetAt(col, row); found {
					pl.Widget.HandleGesture(gev, col-pl.Rect.Col, row-pl.Rect.Row)
				}
			}
			if _, err := a.RenderFrame(time.Now()); err != nil {
				return err
			}

		case now := <-ticker.C:
			changed, err := a.power.Tick(now)
			if err != nil {
				return err
			}
			if changed && a.power.State() == PowerAsleep {
				a.Invalidate()
				continue
			}
			if _, err := a.RenderFrame(now); err != nil {
				return err
			}
		}
	}
}

func hashRGBA(pix []byte) uint64 {
	h := fnv.New64a()
	_, _ = h.Write(pix)
	return h.Sum64()
}
