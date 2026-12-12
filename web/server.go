package web

import (
	"bytes"
	"embed"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"strconv"
	"strings"
	"time"

	"streamdeck/alarm"
	"streamdeck/config"
	"streamdeck/feeds"
	"streamdeck/statusapi"
)

//go:embed ui.html
var staticFS embed.FS

// DeckStatus is a snapshot of runtime hardware and system metrics exposed by /api/state.
type DeckStatus struct {
	Connected  bool    `json:"connected"`
	Model      string  `json:"model,omitempty"`
	Path       string  `json:"path,omitempty"`
	PowerState string  `json:"power_state"`
	Brightness uint8   `json:"brightness"`
	ActivePage string  `json:"active_page,omitempty"`
	CPU        float64 `json:"cpu_percent"`
	TempC      float64 `json:"cpu_temp_c"`
	Mem        float64 `json:"mem_percent"`
}

// FeedsStatus summarizes live Google Calendar (.ics) and Open-Meteo weather state.
type FeedsStatus struct {
	CalendarEvents  int                `json:"calendar_events"`
	CalendarUpdated time.Time          `json:"calendar_updated,omitempty"`
	CalendarErr     string             `json:"calendar_err,omitempty"`
	Weather         *feeds.WeatherData `json:"weather,omitempty"`
	WeatherErr      string             `json:"weather_err,omitempty"`
}

// Controller connects the HTTP Web UI & Push API to the live pideck daemon.
type Controller interface {
	GetConfig() config.Config
	ApplyConfig(cfg config.Config) error
	StatusStore() *statusapi.Store
	TriggerAlert(title, subtitle string, chime bool)
	TriggerTestAlarm()
	SnoozeAlarm() bool
	StopAlarm() bool
	ActiveAlarm() *alarm.ActiveAlarm
	SetPower(action string) error
	DeckState() DeckStatus
	FeedsState() FeedsStatus
	SyncFeedsNow()
	TileSnapshot(key int) *image.RGBA
	SimulateTap(key int) error
}

// Server serves the embedded Web Config UI and JSON Push-Status API.
type Server struct {
	ctrl Controller
	mux  *http.ServeMux
}

// NewServer constructs a configured HTTP handler for ctrl.
func NewServer(ctrl Controller) *Server {
	s := &Server{
		ctrl: ctrl,
		mux:  http.NewServeMux(),
	}
	s.routes()
	return s
}

// Handler returns the http.Handler for use with http.Server or httptest.
func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /", s.handleIndex)
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/config", s.handleGetConfig)
	s.mux.HandleFunc("PUT /api/config", s.handlePutConfig)
	s.mux.HandleFunc("GET /api/status", s.handleListStatus)
	s.mux.HandleFunc("POST /api/status", s.handlePushStatus)
	s.mux.HandleFunc("DELETE /api/status/{id}", s.handleDeleteStatus)
	s.mux.HandleFunc("POST /api/alert", s.handlePushAlert)
	s.mux.HandleFunc("POST /api/alarms/test", s.handleAlarmTest)
	s.mux.HandleFunc("POST /api/alarms/snooze", s.handleAlarmSnooze)
	s.mux.HandleFunc("POST /api/alarms/stop", s.handleAlarmStop)
	s.mux.HandleFunc("POST /api/power/{action}", s.handlePower)
	s.mux.HandleFunc("GET /api/tile/{key}", s.handleTilePNG)
	s.mux.HandleFunc("POST /api/key/{key}/tap", s.handleSimulateTap)
	s.mux.HandleFunc("POST /api/feeds/sync", s.handleFeedsSync)
	s.mux.HandleFunc("GET /api/weather/geocode", s.handleGeocode)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := staticFS.ReadFile("ui.html")
	if err != nil {
		http.Error(w, "ui asset missing", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	writeJSON(w, http.StatusOK, map[string]any{
		"deck":     s.ctrl.DeckState(),
		"feeds":    s.ctrl.FeedsState(),
		"alarm":    s.ctrl.ActiveAlarm(),
		"statuses": s.ctrl.StatusStore().List(now),
		"now":      now,
	})
}

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.ctrl.GetConfig())
}

func (s *Server) handlePutConfig(w http.ResponseWriter, r *http.Request) {
	var cfg config.Config
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&cfg); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if err := s.ctrl.ApplyConfig(cfg); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.ctrl.GetConfig())
}

func (s *Server) handleListStatus(w http.ResponseWriter, r *http.Request) {
	cfg := s.ctrl.GetConfig()
	writeJSON(w, http.StatusOK, map[string]any{
		"statuses": s.ctrl.StatusStore().List(time.Now()),
		"rules":    cfg.StatusRules,
	})
}

func (s *Server) handlePushStatus(w http.ResponseWriter, r *http.Request) {
	var req statusapi.PushRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	res, err := s.ctrl.StatusStore().Upsert(time.Now(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if res.ShouldWake {
		_ = s.ctrl.SetPower("wake")
	}
	if res.ShouldAlert {
		s.ctrl.TriggerAlert(res.Status.Label, res.Status.Value, res.ShouldChime)
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeleteStatus(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing status id")
		return
	}
	deleted := s.ctrl.StatusStore().Delete(id)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": deleted, "id": id})
}

func (s *Server) handlePushAlert(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title    string `json:"title"`
		Subtitle string `json:"subtitle"`
		Chime    bool   `json:"chime"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if strings.TrimSpace(req.Title) == "" {
		req.Title = "ALERT"
	}
	_ = s.ctrl.SetPower("wake")
	s.ctrl.TriggerAlert(req.Title, req.Subtitle, req.Chime)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAlarmTest(w http.ResponseWriter, r *http.Request) {
	s.ctrl.TriggerTestAlarm()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAlarmSnooze(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"snoozed": s.ctrl.SnoozeAlarm()})
}

func (s *Server) handleAlarmStop(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"stopped": s.ctrl.StopAlarm()})
}

func (s *Server) handlePower(w http.ResponseWriter, r *http.Request) {
	action := strings.ToLower(strings.TrimSpace(r.PathValue("action")))
	if err := s.ctrl.SetPower(action); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "action": action})
}

func (s *Server) handleTilePNG(w http.ResponseWriter, r *http.Request) {
	rawKey := strings.TrimSuffix(strings.TrimSpace(r.PathValue("key")), ".png")
	key, err := strconv.Atoi(rawKey)
	if err != nil || key < 0 || key >= 15 {
		writeError(w, http.StatusBadRequest, "invalid key index")
		return
	}
	img := s.ctrl.TileSnapshot(key)
	if img == nil {
		http.Error(w, "tile unavailable", http.StatusNotFound)
		return
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		http.Error(w, "png encode failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) handleSimulateTap(w http.ResponseWriter, r *http.Request) {
	key, err := strconv.Atoi(strings.TrimSpace(r.PathValue("key")))
	if err != nil || key < 0 || key >= 15 {
		writeError(w, http.StatusBadRequest, "invalid key index")
		return
	}
	if err := s.ctrl.SimulateTap(key); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "key": key})
}

func (s *Server) handleFeedsSync(w http.ResponseWriter, r *http.Request) {
	s.ctrl.SyncFeedsNow()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleGeocode(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	res, err := feeds.GeocodeCity(r.Context(), nil, q)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
