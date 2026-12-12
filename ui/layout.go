package ui

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"sync"
	"time"
)

// Rect defines a widget's grid position and span in key coordinates.
type Rect struct {
	Col int
	Row int
	W   int
	H   int
}

// Contains reports whether grid coordinate (col, row) lies inside r.
func (r Rect) Contains(col, row int) bool {
	return col >= r.Col && col < r.Col+r.W && row >= r.Row && row < r.Row+r.H
}

// Overlaps reports whether r and other share at least one grid cell.
func (r Rect) Overlaps(other Rect) bool {
	return r.Col < other.Col+other.W &&
		r.Col+r.W > other.Col &&
		r.Row < other.Row+other.H &&
		r.Row+r.H > other.Row
}

// KeyIndex converts (col, row) into a linear Stream Deck key index.
func KeyIndex(cols, col, row int) int {
	return row*cols + col
}

// LocalPos converts a linear Stream Deck key index into (col, row).
func LocalPos(cols, key int) (col, row int) {
	if cols <= 0 {
		return 0, 0
	}
	return key % cols, key / cols
}

// RenderContext provides frame-wide state to widgets during rendering.
type RenderContext struct {
	Theme     Theme
	Now       time.Time
	KeyWidth  int
	KeyHeight int
	Cols      int
	Rows      int
	Dimmed    bool
}

// Widget renders onto one or more key tiles and handles physical button gestures.
type Widget interface {
	Render(ctx RenderContext, rect Rect, tiles []*image.RGBA)
	HandleGesture(ev GestureEvent, localCol, localRow int)
}

// Placement binds a Widget to a Rect on a Page.
type Placement struct {
	Rect   Rect
	Widget Widget
}

// Page holds a non-overlapping layout of widgets on a Stream Deck grid.
type Page struct {
	mu         sync.RWMutex
	name       string
	cols       int
	rows       int
	bg         color.RGBA
	hasBg      bool
	placements []Placement
}

// NewPage creates a new Page for a cols x rows Stream Deck grid.
func NewPage(name string, cols, rows int) *Page {
	return &Page{
		name: name,
		cols: cols,
		rows: rows,
	}
}

// Name returns the page identifier.
func (p *Page) Name() string {
	return p.name
}

// Cols returns the grid column count.
func (p *Page) Cols() int {
	return p.cols
}

// Rows returns the grid row count.
func (p *Page) Rows() int {
	return p.rows
}

// SetBackground overrides the theme background color for this page.
func (p *Page) SetBackground(c color.RGBA) {
	p.mu.Lock()
	p.bg = c
	p.hasBg = true
	p.mu.Unlock()
}

// Background returns the page-specific background override if set.
func (p *Page) Background() (color.RGBA, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.bg, p.hasBg
}

// Add places widget w at rect after validating grid bounds and overlap.
func (p *Page) Add(rect Rect, w Widget) error {
	if w == nil {
		return errors.New("ui: nil widget")
	}
	if rect.W <= 0 || rect.H <= 0 || rect.Col < 0 || rect.Row < 0 ||
		rect.Col+rect.W > p.cols || rect.Row+rect.H > p.rows {
		return fmt.Errorf("ui: rect %+v out of bounds for %dx%d page %q", rect, p.cols, p.rows, p.name)
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	for _, existing := range p.placements {
		if existing.Rect.Overlaps(rect) {
			return fmt.Errorf("ui: rect %+v overlaps %+v on page %q", rect, existing.Rect, p.name)
		}
	}
	p.placements = append(p.placements, Placement{Rect: rect, Widget: w})
	return nil
}

// WidgetAt finds the widget occupying (col, row).
func (p *Page) WidgetAt(col, row int) (Placement, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, pl := range p.placements {
		if pl.Rect.Contains(col, row) {
			return pl, true
		}
	}
	return Placement{}, false
}

// Placements returns a snapshot slice of all placements on the page.
func (p *Page) Placements() []Placement {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make([]Placement, len(p.placements))
	copy(out, p.placements)
	return out
}

// PageStack manages registered pages, navigation history, and modal overlays.
type PageStack struct {
	mu      sync.RWMutex
	pages   map[string]*Page
	order   []string
	stack   []string
	overlay *Page
}

// NewPageStack creates an empty PageStack.
func NewPageStack() *PageStack {
	return &PageStack{
		pages: make(map[string]*Page),
	}
}

// Register adds or updates a Page in the stack registry. The first registered
// page automatically becomes the initial root if no root has been set.
func (ps *PageStack) Register(p *Page) {
	if p == nil {
		return
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()

	if _, exists := ps.pages[p.name]; !exists {
		ps.order = append(ps.order, p.name)
	}
	ps.pages[p.name] = p
	if len(ps.stack) == 0 {
		ps.stack = []string{p.name}
	}
}

// ReplaceAll atomically replaces all registered pages while preserving the
// active page name if it still exists (and preserving any active overlay).
func (ps *PageStack) ReplaceAll(pages []*Page) {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	prevTop := ""
	if len(ps.stack) > 0 {
		prevTop = ps.stack[len(ps.stack)-1]
	}

	ps.pages = make(map[string]*Page, len(pages))
	ps.order = make([]string, 0, len(pages))
	for _, p := range pages {
		if p == nil {
			continue
		}
		if _, exists := ps.pages[p.name]; !exists {
			ps.order = append(ps.order, p.name)
		}
		ps.pages[p.name] = p
	}

	if prevTop != "" {
		if _, ok := ps.pages[prevTop]; ok {
			ps.stack = []string{prevTop}
			return
		}
	}
	if len(ps.order) > 0 {
		ps.stack = []string{ps.order[0]}
	} else {
		ps.stack = nil
	}
}

// SetRoot resets the navigation stack to the named page.
func (ps *PageStack) SetRoot(name string) error {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if _, ok := ps.pages[name]; !ok {
		return fmt.Errorf("ui: unknown page %q", name)
	}
	ps.stack = []string{name}
	return nil
}

// Push pushes the named page onto the navigation stack.
func (ps *PageStack) Push(name string) error {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if _, ok := ps.pages[name]; !ok {
		return fmt.Errorf("ui: unknown page %q", name)
	}
	ps.stack = append(ps.stack, name)
	return nil
}

// Pop removes the top page if there is a parent page underneath.
func (ps *PageStack) Pop() bool {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if len(ps.stack) <= 1 {
		return false
	}
	ps.stack = ps.stack[:len(ps.stack)-1]
	return true
}

// Switch replaces the current top page with name.
func (ps *PageStack) Switch(name string) error {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if _, ok := ps.pages[name]; !ok {
		return fmt.Errorf("ui: unknown page %q", name)
	}
	if len(ps.stack) == 0 {
		ps.stack = []string{name}
	} else {
		ps.stack[len(ps.stack)-1] = name
	}
	return nil
}

// Next switches the active top page to the next registered page (wrapping).
func (ps *PageStack) Next() bool {
	return ps.step(1)
}

// Prev switches the active top page to the previous registered page (wrapping).
func (ps *PageStack) Prev() bool {
	return ps.step(-1)
}

func (ps *PageStack) step(delta int) bool {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if len(ps.order) <= 1 {
		return false
	}
	idx := ps.indexLocked()
	if idx < 0 {
		idx = 0
	}
	nextIdx := (idx + delta + len(ps.order)) % len(ps.order)
	name := ps.order[nextIdx]
	if len(ps.stack) == 0 {
		ps.stack = []string{name}
	} else {
		ps.stack[len(ps.stack)-1] = name
	}
	return true
}

// SetOverlay activates a modal overlay page that takes precedence over the stack.
func (ps *PageStack) SetOverlay(p *Page) {
	ps.mu.Lock()
	ps.overlay = p
	ps.mu.Unlock()
}

// ClearOverlay dismisses any active modal overlay.
func (ps *PageStack) ClearOverlay() {
	ps.mu.Lock()
	ps.overlay = nil
	ps.mu.Unlock()
}

// HasOverlay reports whether a modal overlay is currently active.
func (ps *PageStack) HasOverlay() bool {
	ps.mu.RLock()
	defer ps.mu.RUnlock()
	return ps.overlay != nil
}

// Current returns the active overlay if present, otherwise the top stack page.
func (ps *PageStack) Current() *Page {
	ps.mu.RLock()
	defer ps.mu.RUnlock()
	if ps.overlay != nil {
		return ps.overlay
	}
	if len(ps.stack) == 0 {
		return nil
	}
	return ps.pages[ps.stack[len(ps.stack)-1]]
}

// Index returns the 0-based registration index of the active non-overlay page.
func (ps *PageStack) Index() int {
	ps.mu.RLock()
	defer ps.mu.RUnlock()
	return ps.indexLocked()
}

// Count returns the total number of registered pages.
func (ps *PageStack) Count() int {
	ps.mu.RLock()
	defer ps.mu.RUnlock()
	return len(ps.order)
}

func (ps *PageStack) indexLocked() int {
	if len(ps.stack) == 0 {
		return -1
	}
	cur := ps.stack[len(ps.stack)-1]
	for i, name := range ps.order {
		if name == cur {
			return i
		}
	}
	return -1
}
