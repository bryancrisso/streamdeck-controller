package statusapi

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"streamdeck/config"
)

// PushRequest is the JSON payload accepted by POST /api/status.
type PushRequest struct {
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
	Value string `json:"value"`
	Level string `json:"level,omitempty"` // ok, info, warn, error
	TTL   string `json:"ttl,omitempty"`   // Go duration, e.g. "30m", "24h"
}

// Status is a stored external status entry with computed staleness/expiry state.
type Status struct {
	ID        string    `json:"id"`
	Label     string    `json:"label"`
	Value     string    `json:"value"`
	Level     string    `json:"level"`
	UpdatedAt time.Time `json:"updated_at"`
	ExpiresAt time.Time `json:"expires_at,omitempty"`
	TTL       string    `json:"ttl,omitempty"`
	Stale     bool      `json:"stale"`
}

// UpsertResult describes the stored status and any triggered side-effect flags.
type UpsertResult struct {
	Status      Status            `json:"status"`
	Rule        config.StatusRule `json:"rule"`
	ShouldWake  bool              `json:"should_wake"`
	ShouldAlert bool              `json:"should_alert"`
	ShouldChime bool              `json:"should_chime"`
}

// Store holds live pushed statuses and per-ID routing rules.
type Store struct {
	mu       sync.RWMutex
	rules    []config.StatusRule
	statuses map[string]Status
}

// NewStore creates a Push-Status Store with initial routing rules.
func NewStore(rules []config.StatusRule) *Store {
	s := &Store{
		statuses: make(map[string]Status),
	}
	s.SetRules(rules)
	return s
}

// SetRules replaces the routing rules slice.
func (s *Store) SetRules(rules []config.StatusRule) {
	cp := make([]config.StatusRule, len(rules))
	copy(cp, rules)
	s.mu.Lock()
	s.rules = cp
	s.mu.Unlock()
}

// RuleFor returns the matching StatusRule for id (exact ID match first, then "*",
// then safe defaults).
func (s *Store) RuleFor(id string) config.StatusRule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.ruleForLocked(id)
}

func (s *Store) ruleForLocked(id string) config.StatusRule {
	var wildcard *config.StatusRule
	for i := range s.rules {
		if s.rules[i].ID == id {
			return s.rules[i]
		}
		if s.rules[i].ID == "*" {
			r := s.rules[i]
			wildcard = &r
		}
	}
	if wildcard != nil {
		return *wildcard
	}
	return config.StatusRule{
		ID:            "*",
		WakeOnLevels:  []string{"warn", "error"},
		AlertOnLevels: []string{"error"},
		OnExpire:      "stale",
		TapDismiss:    true,
	}
}

// Upsert validates and stores a pushed status, returning rule-driven actions.
func (s *Store) Upsert(now time.Time, req PushRequest) (UpsertResult, error) {
	id := strings.TrimSpace(req.ID)
	if id == "" {
		return UpsertResult{}, errors.New("status id is required")
	}
	level := normalizeLevel(req.Level)
	if level == "" {
		return UpsertResult{}, fmt.Errorf("invalid status level %q (expected ok, info, warn, error)", req.Level)
	}
	label := strings.TrimSpace(req.Label)
	if label == "" {
		label = strings.ToUpper(id)
	}

	var expiresAt time.Time
	ttlStr := strings.TrimSpace(req.TTL)
	if ttlStr != "" && ttlStr != "0" {
		d, err := time.ParseDuration(ttlStr)
		if err != nil || d < 0 {
			return UpsertResult{}, fmt.Errorf("invalid ttl %q", req.TTL)
		}
		if d > 0 {
			expiresAt = now.Add(d)
		}
	}

	st := Status{
		ID:        id,
		Label:     label,
		Value:     strings.TrimSpace(req.Value),
		Level:     level,
		UpdatedAt: now,
		ExpiresAt: expiresAt,
		TTL:       ttlStr,
		Stale:     false,
	}

	s.mu.Lock()
	s.statuses[id] = st
	rule := s.ruleForLocked(id)
	s.mu.Unlock()

	shouldWake := containsLevel(rule.WakeOnLevels, level)
	shouldAlert := containsLevel(rule.AlertOnLevels, level)
	return UpsertResult{
		Status:      st,
		Rule:        rule,
		ShouldWake:  shouldWake || shouldAlert,
		ShouldAlert: shouldAlert,
		ShouldChime: shouldAlert && rule.ChimeOnAlert,
	}, nil
}

// Delete removes a status by ID.
func (s *Store) Delete(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.statuses[id]; !ok {
		return false
	}
	delete(s.statuses, id)
	return true
}

// Get returns a single status by ID with expiry rules applied at now.
func (s *Store) Get(now time.Time, id string) (Status, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st, ok := s.statuses[id]
	if !ok {
		return Status{}, false
	}
	return s.applyExpiryLocked(now, st)
}

// List returns all visible statuses sorted by ID with expiry rules applied at now.
func (s *Store) List(now time.Time) []Status {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Status, 0, len(s.statuses))
	for _, st := range s.statuses {
		eff, keep := s.applyExpiryLocked(now, st)
		if keep {
			out = append(out, eff)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ID < out[j].ID
	})
	return out
}

// Prune deletes expired statuses whose rule sets on_expire="hide" and returns
// the number of entries removed.
func (s *Store) Prune(now time.Time) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := 0
	for id, st := range s.statuses {
		if _, keep := s.applyExpiryLocked(now, st); !keep {
			delete(s.statuses, id)
			removed++
		}
	}
	return removed
}

func (s *Store) applyExpiryLocked(now time.Time, st Status) (Status, bool) {
	if st.ExpiresAt.IsZero() || now.Before(st.ExpiresAt) {
		return st, true
	}
	rule := s.ruleForLocked(st.ID)
	switch rule.OnExpire {
	case "hide":
		return Status{}, false
	case "warn":
		st.Stale = true
		st.Level = "warn"
		return st, true
	default: // "stale"
		st.Stale = true
		return st, true
	}
}

func normalizeLevel(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return "info"
	}
	switch s {
	case "ok", "info", "warn", "error":
		return s
	default:
		return ""
	}
}

func containsLevel(list []string, level string) bool {
	for _, item := range list {
		if strings.EqualFold(strings.TrimSpace(item), level) {
			return true
		}
	}
	return false
}
