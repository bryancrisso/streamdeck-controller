package web

import (
	"bytes"
	"encoding/json"
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"streamdeck/alarm"
	"streamdeck/config"
	"streamdeck/statusapi"
)

type fakeController struct {
	mu           sync.Mutex
	cfg          config.Config
	store        *statusapi.Store
	lastAlert    string
	lastChime    bool
	lastPower    string
	testAlarmCnt int
	lastTapped   int
	syncCount    int
}

func newFakeController() *fakeController {
	cfg := config.DefaultConfig()
	return &fakeController{
		cfg:   cfg,
		store: statusapi.NewStore(cfg.StatusRules),
	}
}

func (f *fakeController) GetConfig() config.Config {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cfg
}

func (f *fakeController) ApplyConfig(cfg config.Config) error {
	cfg.Normalize()
	if err := cfg.Validate(5, 3); err != nil {
		return err
	}
	f.mu.Lock()
	f.cfg = cfg
	f.mu.Unlock()
	f.store.SetRules(cfg.StatusRules)
	return nil
}

func (f *fakeController) StatusStore() *statusapi.Store { return f.store }
func (f *fakeController) TriggerAlert(title, subtitle string, chime bool) {
	f.mu.Lock()
	f.lastAlert = title + ":" + subtitle
	f.lastChime = chime
	f.mu.Unlock()
}
func (f *fakeController) TriggerTestAlarm() {
	f.mu.Lock()
	f.testAlarmCnt++
	f.mu.Unlock()
}
func (f *fakeController) SnoozeAlarm() bool          { return true }
func (f *fakeController) StopAlarm() bool            { return true }
func (f *fakeController) ActiveAlarm() *alarm.ActiveAlarm { return nil }
func (f *fakeController) SetPower(action string) error {
	f.mu.Lock()
	f.lastPower = action
	f.mu.Unlock()
	return nil
}
func (f *fakeController) DeckState() DeckStatus {
	return DeckStatus{Connected: true, Model: "Stream Deck MK.2", PowerState: "active", Brightness: 70}
}
func (f *fakeController) FeedsState() FeedsStatus { return FeedsStatus{CalendarEvents: 3} }
func (f *fakeController) SyncFeedsNow() {
	f.mu.Lock()
	f.syncCount++
	f.mu.Unlock()
}
func (f *fakeController) TileSnapshot(key int) *image.RGBA {
	return image.NewRGBA(image.Rect(0, 0, 72, 72))
}
func (f *fakeController) SimulateTap(key int) error {
	f.mu.Lock()
	f.lastTapped = key
	f.mu.Unlock()
	return nil
}

func TestWebServerEndpoints(t *testing.T) {
	ctrl := newFakeController()
	srv := NewServer(ctrl)
	h := srv.Handler()

	// 1. Embedded HTML UI served at /.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "PiDeck Controller") {
		t.Fatalf("GET / = %d, unexpected body", rec.Code)
	}

	// 2. Push an error status -> triggers wake + alert.
	body := `{"id":"backup","label":"BACKUP","value":"FAILED","level":"error","ttl":"1h"}`
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/status", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/status = %d: %s", rec.Code, rec.Body.String())
	}
	if ctrl.lastPower != "wake" || ctrl.lastAlert != "BACKUP:FAILED" {
		t.Fatalf("expected wake+alert, got power=%q alert=%q", ctrl.lastPower, ctrl.lastAlert)
	}

	// 3. Delete status.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/status/backup", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/status/backup = %d", rec.Code)
	}

	// 4. PUT invalid config returns 400.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/config", strings.NewReader(`{"pages":[]}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("PUT invalid config = %d, want 400", rec.Code)
	}

	// 5. PUT valid config succeeds and hot-reloads.
	cfg := ctrl.GetConfig()
	cfg.ListenAddr = ":9999"
	raw, _ := json.Marshal(cfg)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/config", bytes.NewReader(raw)))
	if rec.Code != http.StatusOK || ctrl.GetConfig().ListenAddr != ":9999" {
		t.Fatalf("PUT valid config failed: code=%d addr=%q", rec.Code, ctrl.GetConfig().ListenAddr)
	}

	// 6. Live tile PNG snapshot and simulated tap.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/tile/0.png", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("GET /api/tile/0.png = %d (%s)", rec.Code, rec.Header().Get("Content-Type"))
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/key/7/tap", nil))
	if rec.Code != http.StatusOK || ctrl.lastTapped != 7 {
		t.Fatalf("POST /api/key/7/tap = %d, lastTapped=%d", rec.Code, ctrl.lastTapped)
	}

	// 7. Manual feeds sync trigger.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/feeds/sync", nil))
	if rec.Code != http.StatusOK || ctrl.syncCount != 1 {
		t.Fatalf("POST /api/feeds/sync = %d, syncCount=%d", rec.Code, ctrl.syncCount)
	}
}
