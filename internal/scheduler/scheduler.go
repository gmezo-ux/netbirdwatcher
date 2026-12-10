// Package scheduler holds NetbirdWatcher's pure, clock-injected reminder logic.
//
// It knows nothing about NetBird, notifications or the OS: callers feed it
// observations (status + deadline) and the current time, and it returns the
// events that should fire. All state is serialisable so reminders survive
// restarts and are never repeated.
package scheduler

import (
	"sort"
	"time"
)

// Source says where the session deadline came from.
type Source string

const (
	SourceNone      Source = ""          // no deadline known
	SourceNetBird   Source = "netbird"   // reported by the NetBird daemon (authoritative)
	SourceEstimated Source = "estimated" // login time + configured session length
)

// Observation is one poll of NetBird.
type Observation struct {
	Reachable bool      // daemon answered
	Status    string    // NetBird status: Connected, Connecting, Idle, NeedsLogin, SessionExpired, LoginFailed
	ExpiresAt time.Time // zero when NetBird does not report one
}

// Connected reports whether the tunnel is (or is about to be) up.
func (o Observation) Connected() bool {
	return o.Reachable && (o.Status == "Connected" || o.Status == "Connecting")
}

// NeedsLogin reports whether NetBird requires a fresh SSO login.
func (o Observation) NeedsLogin() bool {
	return o.Reachable && (o.Status == "NeedsLogin" || o.Status == "SessionExpired" || o.Status == "LoginFailed")
}

// EventKind identifies what happened.
type EventKind string

const (
	EventSessionStart EventKind = "session_start" // new session or extension detected
	EventReminder     EventKind = "reminder"      // a configured threshold was crossed
	EventSnooze       EventKind = "snooze"        // a snoozed reminder came due
	EventExpired      EventKind = "expired"       // session ended
)

// Event is something the app should act on.
type Event struct {
	Kind      EventKind
	Threshold time.Duration // the reminder lead time that triggered it (EventReminder)
	Remaining time.Duration // actual time left when evaluated
	ExpiresAt time.Time
	Source    Source
	Extended  bool // EventSessionStart: deadline moved later on an existing session
}

// State is the persisted per-session state.
type State struct {
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
	Source       Source    `json:"source,omitempty"`
	Fired        []int64   `json:"fired,omitempty"` // thresholds (seconds) already handled
	ExpiredFired bool      `json:"expired_fired,omitempty"`
	SnoozeUntil  time.Time `json:"snooze_until,omitempty"`
}

func (s *State) fired(t time.Duration) bool {
	for _, f := range s.Fired {
		if f == int64(t/time.Second) {
			return true
		}
	}
	return false
}

func (s *State) markFired(t time.Duration) {
	if !s.fired(t) {
		s.Fired = append(s.Fired, int64(t/time.Second))
	}
}

// Remaining returns time left at now (negative after expiry); ok=false when no deadline is known.
func (s *State) Remaining(now time.Time) (time.Duration, bool) {
	if s.ExpiresAt.IsZero() {
		return 0, false
	}
	return s.ExpiresAt.Sub(now), true
}

// Snooze schedules a repeat reminder after d (never past the deadline).
func (s *State) Snooze(now time.Time, d time.Duration) {
	until := now.Add(d)
	if !s.ExpiresAt.IsZero() && until.After(s.ExpiresAt) {
		until = s.ExpiresAt
	}
	s.SnoozeUntil = until
}

// StartEstimate begins an estimated session at loginAt.
func (s *State) StartEstimate(loginAt time.Time, length time.Duration) {
	*s = State{ExpiresAt: loginAt.Add(length), Source: SourceEstimated}
}

// deadlineTolerance absorbs jitter in reported deadlines before we treat them as a new session.
const deadlineTolerance = time.Minute

// Step advances the state with a new observation and returns events to fire.
//
// thresholds are reminder lead times (any order). sessionLength is used for
// estimated sessions when NetBird does not report a deadline.
// prev is the previous observation (zero value on first call after start).
func Step(st *State, prev, obs Observation, now time.Time, thresholds []time.Duration, sessionLength time.Duration) []Event {
	var events []Event

	// 1. Update the deadline.
	switch {
	case !obs.ExpiresAt.IsZero():
		// Authoritative deadline from NetBird.
		sameSession := st.Source == SourceNetBird && absDur(obs.ExpiresAt.Sub(st.ExpiresAt)) <= deadlineTolerance
		if !sameSession {
			extended := st.Source == SourceNetBird && obs.ExpiresAt.After(st.ExpiresAt) && st.ExpiresAt.After(now)
			*st = State{ExpiresAt: obs.ExpiresAt, Source: SourceNetBird}
			events = append(events, Event{Kind: EventSessionStart, ExpiresAt: obs.ExpiresAt, Source: SourceNetBird, Extended: extended, Remaining: obs.ExpiresAt.Sub(now)})
		}
	case obs.Connected() && st.Source != SourceNetBird:
		// No deadline from NetBird: estimate from the login time.
		freshLogin := prev.NeedsLogin() // observed SSO login during this run
		noEstimate := st.ExpiresAt.IsZero() || !st.ExpiresAt.After(now)
		if freshLogin || noEstimate {
			st.StartEstimate(now, sessionLength)
			events = append(events, Event{Kind: EventSessionStart, ExpiresAt: st.ExpiresAt, Source: SourceEstimated, Remaining: sessionLength})
		}
	case obs.Connected() && st.Source == SourceNetBird && st.ExpiresAt.Before(now) && prev.NeedsLogin():
		// NetBird stopped reporting a deadline after a re-login (e.g. expiry disabled): forget the old one.
		*st = State{}
	}

	remaining, known := st.Remaining(now)

	// 2. Expiry. NetBird telling us login is needed is authoritative even if our clock disagrees.
	if !st.ExpiredFired && ((known && remaining <= 0) || (obs.NeedsLogin() && !st.ExpiresAt.IsZero())) {
		st.ExpiredFired = true
		st.SnoozeUntil = time.Time{}
		for _, t := range thresholds {
			st.markFired(t)
		}
		events = append(events, Event{Kind: EventExpired, ExpiresAt: st.ExpiresAt, Source: st.Source, Remaining: remaining})
		return events
	}
	if !known || remaining <= 0 || !obs.Connected() {
		// Reminders only matter while the tunnel is up; unfired ones wait for reconnection.
		return events
	}

	// 3. Threshold reminders: fire only the most urgent crossed threshold, mark all crossed.
	sorted := append([]time.Duration(nil), thresholds...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	var fire time.Duration
	for _, t := range sorted {
		if t <= 0 || remaining > t || st.fired(t) {
			continue
		}
		if fire == 0 {
			fire = t
		}
		st.markFired(t)
	}
	if fire > 0 {
		st.SnoozeUntil = time.Time{} // a fresh reminder supersedes a pending snooze
		events = append(events, Event{Kind: EventReminder, Threshold: fire, Remaining: remaining, ExpiresAt: st.ExpiresAt, Source: st.Source})
		return events
	}

	// 4. Snoozed reminder.
	if !st.SnoozeUntil.IsZero() && !now.Before(st.SnoozeUntil) {
		st.SnoozeUntil = time.Time{}
		events = append(events, Event{Kind: EventSnooze, Remaining: remaining, ExpiresAt: st.ExpiresAt, Source: st.Source})
	}
	return events
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}
