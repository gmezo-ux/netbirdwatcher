package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/gmezo-ux/netbirdwatcher/internal/config"
	"github.com/gmezo-ux/netbirdwatcher/internal/scheduler"
)

// fakeDialogs records alerts; each blocks until its context is cancelled or a
// choice is sent, like a real dialog waiting for the user.
type fakeDialogs struct {
	mu      sync.Mutex
	opened  []string
	closed  []string
	choices chan int
}

func installFakes(t *testing.T) *fakeDialogs {
	f := &fakeDialogs{choices: make(chan int, 1)}
	oldA, oldB := showAlert, showBanner
	showAlert = func(ctx context.Context, title, _ string, _ []string) (int, error) {
		f.mu.Lock()
		f.opened = append(f.opened, title)
		f.mu.Unlock()
		select {
		case <-ctx.Done():
			f.mu.Lock()
			f.closed = append(f.closed, title)
			f.mu.Unlock()
			return -1, nil
		case c := <-f.choices:
			return c, nil
		}
	}
	showBanner = func(string, string, bool) error { return nil }
	t.Cleanup(func() { showAlert, showBanner = oldA, oldB })
	return f
}

func (f *fakeDialogs) counts() (opened, closed int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.opened), len(f.closed)
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func testEngine() *Engine {
	return &Engine{cfg: config.Default(), data: persisted{Sessions: map[string]*scheduler.State{}, ExtendSupport: map[string]string{}}}
}

func TestNewSessionClosesStaleAlert(t *testing.T) {
	f := installFakes(t)
	e := testEngine()
	cfg := e.cfg
	cfg.NotifyOnStart = false

	e.handle(scheduler.Event{Kind: scheduler.EventReminder, Threshold: 5 * time.Minute, Remaining: 4 * time.Minute, ExpiresAt: time.Now().Add(4 * time.Minute)}, cfg)
	waitFor(t, "alert to open", func() bool { o, _ := f.counts(); return o == 1 })

	e.handle(scheduler.Event{Kind: scheduler.EventSessionStart, Extended: true, ExpiresAt: time.Now().Add(36 * time.Hour)}, cfg)
	waitFor(t, "stale alert to close", func() bool { _, c := f.counts(); return c == 1 })
}

func TestNewerAlertReplacesOlder(t *testing.T) {
	f := installFakes(t)
	e := testEngine()
	cfg := e.cfg

	e.handle(scheduler.Event{Kind: scheduler.EventReminder, Threshold: 5 * time.Minute, Remaining: 4 * time.Minute, ExpiresAt: time.Now().Add(4 * time.Minute)}, cfg)
	waitFor(t, "first alert", func() bool { o, _ := f.counts(); return o == 1 })
	e.handle(scheduler.Event{Kind: scheduler.EventExpired}, cfg)
	waitFor(t, "replacement", func() bool { o, c := f.counts(); return o == 2 && c == 1 })

	f.mu.Lock()
	if f.closed[0] != f.opened[0] || f.opened[1] != "NetBird session expired" {
		t.Fatalf("opened %v closed %v", f.opened, f.closed)
	}
	f.mu.Unlock()
	e.closeAlert()
	waitFor(t, "expired alert closed", func() bool { _, c := f.counts(); return c == 2 })
}

func TestSnapshotPrefersLiveNetBirdDeadline(t *testing.T) {
	e := testEngine()
	exp := time.Now().Add(10 * time.Hour).Truncate(time.Second)
	e.key = "default|"
	e.last.Reachable, e.last.Status, e.last.ExpiresAt = true, "Connected", exp
	s := e.Snapshot()
	if s.ExpiresAt == nil || !s.ExpiresAt.Equal(exp) || s.Source != string(scheduler.SourceNetBird) {
		t.Fatalf("got %+v", s)
	}
}
