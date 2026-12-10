package scheduler

import (
	"testing"
	"time"
)

var (
	t0         = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	thresholds = []time.Duration{time.Hour, 30 * time.Minute, 5 * time.Minute}
	length     = 36 * time.Hour
)

func connected(exp time.Time) Observation {
	return Observation{Reachable: true, Status: "Connected", ExpiresAt: exp}
}

// sim drives Step minute by minute and collects events.
type sim struct {
	st   State
	prev Observation
	got  []Event
}

func (s *sim) step(obs Observation, now time.Time) []Event {
	ev := Step(&s.st, s.prev, obs, now, thresholds, length)
	s.prev = obs
	s.got = append(s.got, ev...)
	return ev
}

func kinds(evs []Event) []EventKind {
	var k []EventKind
	for _, e := range evs {
		k = append(k, e.Kind)
	}
	return k
}

func TestFullSessionFiresEachReminderOnceThenExpires(t *testing.T) {
	exp := t0.Add(2 * time.Hour)
	s := &sim{}
	for now := t0; !now.After(exp.Add(10 * time.Minute)); now = now.Add(30 * time.Second) {
		s.step(connected(exp), now)
	}
	var thr []time.Duration
	for _, e := range s.got {
		if e.Kind == EventReminder {
			thr = append(thr, e.Threshold)
		}
	}
	want := []time.Duration{time.Hour, 30 * time.Minute, 5 * time.Minute}
	if len(thr) != len(want) {
		t.Fatalf("reminders = %v, want %v (events %v)", thr, want, kinds(s.got))
	}
	for i := range want {
		if thr[i] != want[i] {
			t.Fatalf("reminders = %v, want %v", thr, want)
		}
	}
	if s.got[0].Kind != EventSessionStart || s.got[len(s.got)-1].Kind != EventExpired {
		t.Fatalf("events = %v", kinds(s.got))
	}
}

func TestWakeFromSleepFiresOnlyMostUrgent(t *testing.T) {
	exp := t0.Add(2 * time.Hour)
	s := &sim{}
	s.step(connected(exp), t0)
	// Laptop sleeps, wakes with 3 minutes left.
	ev := s.step(connected(exp), exp.Add(-3*time.Minute))
	if len(ev) != 1 || ev[0].Kind != EventReminder || ev[0].Threshold != 5*time.Minute {
		t.Fatalf("got %+v", ev)
	}
	if ev := s.step(connected(exp), exp.Add(-2*time.Minute)); len(ev) != 0 {
		t.Fatalf("repeat fire: %+v", ev)
	}
}

func TestWakeAfterExpiryFiresExpiredOnly(t *testing.T) {
	exp := t0.Add(2 * time.Hour)
	s := &sim{}
	s.step(connected(exp), t0)
	ev := s.step(connected(exp), exp.Add(time.Hour))
	if len(ev) != 1 || ev[0].Kind != EventExpired {
		t.Fatalf("got %+v", ev)
	}
}

func TestExtensionResetsReminders(t *testing.T) {
	exp := t0.Add(2 * time.Hour)
	s := &sim{}
	s.step(connected(exp), t0)
	s.step(connected(exp), exp.Add(-20*time.Minute)) // 30m reminder fires
	newExp := exp.Add(36 * time.Hour)
	ev := s.step(connected(newExp), exp.Add(-19*time.Minute))
	if len(ev) != 1 || ev[0].Kind != EventSessionStart || !ev[0].Extended {
		t.Fatalf("got %+v", ev)
	}
	ev = s.step(connected(newExp), newExp.Add(-59*time.Minute))
	if len(ev) != 1 || ev[0].Threshold != time.Hour {
		t.Fatalf("got %+v", ev)
	}
}

func TestDeadlineJitterIsSameSession(t *testing.T) {
	exp := t0.Add(2 * time.Hour)
	s := &sim{}
	s.step(connected(exp), t0)
	if ev := s.step(connected(exp.Add(20*time.Second)), t0.Add(time.Minute)); len(ev) != 0 {
		t.Fatalf("jitter treated as new session: %+v", ev)
	}
}

func TestNoRemindersWhileDisconnected(t *testing.T) {
	exp := t0.Add(2 * time.Hour)
	s := &sim{}
	s.step(connected(exp), t0)
	idle := Observation{Reachable: true, Status: "Idle", ExpiresAt: exp}
	if ev := s.step(idle, exp.Add(-20*time.Minute)); len(ev) != 0 {
		t.Fatalf("fired while idle: %+v", ev)
	}
	ev := s.step(connected(exp), exp.Add(-19*time.Minute))
	if len(ev) != 1 || ev[0].Threshold != 30*time.Minute {
		t.Fatalf("got %+v", ev)
	}
}

func TestNeedsLoginFiresExpired(t *testing.T) {
	exp := t0.Add(2 * time.Hour)
	s := &sim{}
	s.step(connected(exp), t0)
	ev := s.step(Observation{Reachable: true, Status: "SessionExpired"}, t0.Add(time.Hour))
	if len(ev) != 1 || ev[0].Kind != EventExpired {
		t.Fatalf("got %+v", ev)
	}
	if ev := s.step(Observation{Reachable: true, Status: "SessionExpired"}, t0.Add(time.Hour+time.Minute)); len(ev) != 0 {
		t.Fatalf("expired fired twice: %+v", ev)
	}
}

func TestEstimatedSession(t *testing.T) {
	s := &sim{}
	ev := s.step(Observation{Reachable: true, Status: "Connected"}, t0)
	if len(ev) != 1 || ev[0].Kind != EventSessionStart || ev[0].Source != SourceEstimated {
		t.Fatalf("got %+v", ev)
	}
	if !s.st.ExpiresAt.Equal(t0.Add(length)) {
		t.Fatalf("expires = %v", s.st.ExpiresAt)
	}
	// Network blip (Connecting -> Connected) must not restart the estimate.
	s.step(Observation{Reachable: true, Status: "Idle"}, t0.Add(time.Hour))
	if ev := s.step(Observation{Reachable: true, Status: "Connected"}, t0.Add(2*time.Hour)); len(ev) != 0 {
		t.Fatalf("blip restarted estimate: %+v", ev)
	}
	// Expiry, then fresh SSO login restarts it.
	s.step(Observation{Reachable: true, Status: "NeedsLogin"}, t0.Add(length))
	login := t0.Add(length + time.Hour)
	ev = s.step(Observation{Reachable: true, Status: "Connected"}, login)
	if len(ev) != 1 || ev[0].Kind != EventSessionStart || !s.st.ExpiresAt.Equal(login.Add(length)) {
		t.Fatalf("got %+v, st %+v", ev, s.st)
	}
}

func TestSnooze(t *testing.T) {
	exp := t0.Add(2 * time.Hour)
	s := &sim{}
	s.step(connected(exp), t0)
	now := exp.Add(-55 * time.Minute)
	s.step(connected(exp), now) // 1h reminder
	s.st.Snooze(now, 10*time.Minute)
	if ev := s.step(connected(exp), now.Add(9*time.Minute)); len(ev) != 0 {
		t.Fatalf("early: %+v", ev)
	}
	ev := s.step(connected(exp), now.Add(10*time.Minute))
	if len(ev) != 1 || ev[0].Kind != EventSnooze {
		t.Fatalf("got %+v", ev)
	}
}

func TestSnoozeSupersededByThreshold(t *testing.T) {
	exp := t0.Add(2 * time.Hour)
	s := &sim{}
	s.step(connected(exp), t0)
	now := exp.Add(-35 * time.Minute)
	s.st.Snooze(now, 10*time.Minute)
	ev := s.step(connected(exp), exp.Add(-30*time.Minute))
	if len(ev) != 1 || ev[0].Kind != EventReminder {
		t.Fatalf("got %+v", ev)
	}
	if ev := s.step(connected(exp), now.Add(10*time.Minute)); len(ev) != 0 {
		t.Fatalf("snooze should be cleared: %+v", ev)
	}
}

func TestStartingLateFiresCurrentThresholdOnly(t *testing.T) {
	exp := t0.Add(20 * time.Minute)
	s := &sim{}
	ev := s.step(connected(exp), t0)
	if len(ev) != 2 || ev[1].Kind != EventReminder || ev[1].Threshold != 30*time.Minute {
		t.Fatalf("got %+v", ev)
	}
}
