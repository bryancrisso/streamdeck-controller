package statusapi

import (
	"testing"
	"time"

	"streamdeck/config"
)

func TestStoreUpsertRulesAndExpiry(t *testing.T) {
	store := NewStore([]config.StatusRule{
		{
			ID:            "*",
			WakeOnLevels:  []string{"warn"},
			AlertOnLevels: []string{"error"},
			ChimeOnAlert:  true,
			OnExpire:      "stale",
		},
		{
			ID:       "temp-job",
			OnExpire: "hide",
		},
		{
			ID:       "heartbeat",
			OnExpire: "warn",
		},
	})

	t0 := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)

	res, err := store.Upsert(t0, PushRequest{
		ID:    "backup",
		Label: "BACKUP",
		Value: "FAIL",
		Level: "error",
		TTL:   "10m",
	})
	if err != nil {
		t.Fatalf("Upsert backup: %v", err)
	}
	if !res.ShouldWake || !res.ShouldAlert || !res.ShouldChime {
		t.Fatalf("expected wake+alert+chime for error, got %+v", res)
	}

	if _, err := store.Upsert(t0, PushRequest{ID: "temp-job", Value: "RUN", Level: "ok", TTL: "1m"}); err != nil {
		t.Fatalf("Upsert temp-job: %v", err)
	}
	if _, err := store.Upsert(t0, PushRequest{ID: "heartbeat", Value: "ALIVE", Level: "ok", TTL: "5m"}); err != nil {
		t.Fatalf("Upsert heartbeat: %v", err)
	}

	// After 11 minutes: temp-job hidden, heartbeat stale+warn, backup stale.
	tLater := t0.Add(11 * time.Minute)
	if _, ok := store.Get(tLater, "temp-job"); ok {
		t.Fatal("expected temp-job to be hidden after expiry")
	}
	hb, ok := store.Get(tLater, "heartbeat")
	if !ok || !hb.Stale || hb.Level != "warn" {
		t.Fatalf("expected heartbeat stale+warn, got (%+v, %v)", hb, ok)
	}
	bk, ok := store.Get(tLater, "backup")
	if !ok || !bk.Stale {
		t.Fatalf("expected backup stale, got (%+v, %v)", bk, ok)
	}

	if removed := store.Prune(tLater); removed != 1 {
		t.Fatalf("Prune removed %d, want 1", removed)
	}
	if list := store.List(tLater); len(list) != 2 {
		t.Fatalf("List len = %d, want 2", len(list))
	}
}
