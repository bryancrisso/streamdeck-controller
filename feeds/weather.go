package feeds

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"streamdeck/config"
)

// WeatherData holds the latest Open-Meteo reading.
type WeatherData struct {
	Location  string    `json:"location,omitempty"`
	Temp      float64   `json:"temp"`
	High      float64   `json:"high"`
	Low       float64   `json:"low"`
	PrecipPct int       `json:"precip_pct"`
	Code      int       `json:"code"`
	Condition string    `json:"condition"`
	Unit      string    `json:"unit"` // "C" or "F"
	UpdatedAt time.Time `json:"updated_at"`
}

// GeocodeResult describes a resolved city from Open-Meteo Geocoding.
type GeocodeResult struct {
	Name      string  `json:"name"`
	Country   string  `json:"country"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// FetchWeather fetches current temperature, weather code, and today's high/low
// from Open-Meteo (no API key required).
func FetchWeather(ctx context.Context, client *http.Client, cfg config.WeatherConfig) (WeatherData, error) {
	if client == nil {
		client = &http.Client{Timeout: 12 * time.Second}
	}
	unitParam := ""
	unitLabel := "C"
	if strings.EqualFold(cfg.Units, "f") {
		unitParam = "&temperature_unit=fahrenheit"
		unitLabel = "F"
	}
	endpoint := fmt.Sprintf(
		"https://api.open-meteo.com/v1/forecast?latitude=%.4f&longitude=%.4f&current=temperature_2m,weather_code&daily=temperature_2m_max,temperature_2m_min,precipitation_probability_max&forecast_days=1&timezone=auto%s",
		cfg.Latitude, cfg.Longitude, unitParam,
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return WeatherData{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return WeatherData{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return WeatherData{}, fmt.Errorf("open-meteo HTTP %d", resp.StatusCode)
	}

	var payload struct {
		Current struct {
			Temp float64 `json:"temperature_2m"`
			Code int     `json:"weather_code"`
		} `json:"current"`
		Daily struct {
			Max    []float64 `json:"temperature_2m_max"`
			Min    []float64 `json:"temperature_2m_min"`
			Precip []int     `json:"precipitation_probability_max"`
		} `json:"daily"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return WeatherData{}, err
	}

	out := WeatherData{
		Location:  cfg.Location,
		Temp:      payload.Current.Temp,
		Code:      payload.Current.Code,
		Condition: WMOCondition(payload.Current.Code),
		Unit:      unitLabel,
		UpdatedAt: time.Now(),
	}
	if len(payload.Daily.Max) > 0 {
		out.High = payload.Daily.Max[0]
	}
	if len(payload.Daily.Min) > 0 {
		out.Low = payload.Daily.Min[0]
	}
	if len(payload.Daily.Precip) > 0 {
		out.PrecipPct = payload.Daily.Precip[0]
	}
	return out, nil
}

// GeocodeCity resolves a city name to latitude/longitude using Open-Meteo's free geocoding API.
func GeocodeCity(ctx context.Context, client *http.Client, query string) (GeocodeResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return GeocodeResult{}, fmt.Errorf("empty location query")
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	endpoint := "https://geocoding-api.open-meteo.com/v1/search?count=1&language=en&format=json&name=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return GeocodeResult{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return GeocodeResult{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return GeocodeResult{}, fmt.Errorf("geocode HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Results []GeocodeResult `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return GeocodeResult{}, err
	}
	if len(payload.Results) == 0 {
		return GeocodeResult{}, fmt.Errorf("location %q not found", query)
	}
	return payload.Results[0], nil
}

// WMOCondition maps an Open-Meteo WMO weather interpretation code to a concise label.
func WMOCondition(code int) string {
	switch {
	case code == 0:
		return "CLEAR"
	case code >= 1 && code <= 3:
		return "CLOUDY"
	case code == 45 || code == 48:
		return "FOG"
	case code >= 51 && code <= 57:
		return "DRIZZLE"
	case (code >= 61 && code <= 67) || (code >= 80 && code <= 82):
		return "RAIN"
	case (code >= 71 && code <= 77) || code == 85 || code == 86:
		return "SNOW"
	case code >= 95:
		return "STORM"
	default:
		return "FAIR"
	}
}
