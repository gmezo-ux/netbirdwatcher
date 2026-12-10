// Package app is NetbirdWatcher's engine: it polls NetBird, drives the scheduler,
// shows notifications, runs hooks and persists state. UIs (tray, CLI over IPC)
// observe it through Snapshots and act on it through its methods.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gmezo-ux/netbirdwatcher/internal/config"
	"github.com/gmezo-ux/netbirdwatcher/internal/icons"
	"github.com/gmezo-ux/netbirdwatcher/internal/netbird"
	"github.com/gmezo-ux/netbirdwatcher/internal/notify"
	"github.com/gmezo-ux/netbirdwatcher/internal/scheduler"
)

// Extend support values (persisted per session key).
const (
	SupportUnknown = "unknown"
	SupportYes     = "supported"
	SupportNo      = "unsupported"
	SupportOff     = "disabled"
)

// Snapshot is the externally visible state (tray and `netbirdwatcher status --json`).
type Snapshot struct {
	DaemonReachable bool        `json:"daemon_reachable"`
	DaemonError     string      `json:"daemon_error,omitempty"`
	DaemonVersion   string      `json:"daemon_version,omitempty"`
	Status          string      `json:"status,omitempty"`
	Profile         string      `json:"profile,omitempty"`
	Connected       bool        `json:"connected"`
	ExpiresAt       *time.Time  `json:"expires_at,omitempty"`
	RemainingSec    int64       `json:"remaining_sec,omitempty"`
	Source          string      `json:"source,omitempty"`
	Extend          string      `json:"extend"`
	Extending       bool        `json:"extending"`
	SnoozeUntil     *time.Time  `json:"snooze_until,omitempty"`
	CanSnooze       bool        `json:"can_snooze"`
	Level           icons.Level `json:"level"`
	ConfigError     string      `json:"config_error,omitempty"`
	Version         string      `json:"version"`
}

// Remaining returns the time left (valid only when ExpiresAt != nil).
func (s Snapshot) Remaining() time.Duration { return time.Duration(s.RemainingSec) * time.Second }

type persisted struct {
	Sessions      map[string]*scheduler.State `json:"sessions"`
	ExtendSupport map[string]string           `json:"extend_support"`
}

type Engine struct {
	Version string

	mu          sync.Mutex
	cfg         config.Config
	cfgErr      error
	cfgMod      time.Time
	nb          *netbird.Client
	data        persisted
	saved       []byte
	key         string
	last        netbird.Status
	prevObs     scheduler.Observation
	lastPoll    time.Time
	extending   bool
	alertCancel context.CancelFunc // closes the alert dialog currently on screen
	alertSeq    int
	subs        []func(Snapshot)
	poke        chan struct{}
	statePath   string
}

// Seams for tests.
var (
	showAlert  = notify.Alert
	showBanner = notify.Banner
)

// tick is the evaluation interval; reminders are accurate to about this.
const tick = 10 * time.Second

func New(version string) (*Engine, error) {
	dir, err := config.Dir()
	if err != nil {
		return nil, err
	}
	e := &Engine{
		Version:   version,
		poke:      make(chan struct{}, 1),
		statePath: filepath.Join(dir, "state.json"),
		data:      persisted{Sessions: map[string]*scheduler.State{}, ExtendSupport: map[string]string{}},
	}
	e.cfg, e.cfgErr = config.Load()
	if p, err := config.Path(); err == nil {
		if fi, err := os.Stat(p); err == nil {
			e.cfgMod = fi.ModTime()
		}
	}
	e.nb = netbird.New(e.cfg.DaemonAddr)
	if b, err := os.ReadFile(e.statePath); err == nil {
		if err := json.Unmarshal(b, &e.data); err != nil {
			log.Printf("state file unreadable, starting fresh: %v", err)
		}
		if e.data.Sessions == nil {
			e.data.Sessions = map[string]*scheduler.State{}
		}
		if e.data.ExtendSupport == nil {
			e.data.ExtendSupport = map[string]string{}
		}
		e.saved = b
	}
	return e, nil
}

// Config returns a copy of the current configuration.
func (e *Engine) Config() config.Config {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg
}

// UpdateConfig applies fn to the configuration, saves it and re-evaluates.
func (e *Engine) UpdateConfig(fn func(*config.Config)) error {
	e.mu.Lock()
	c := e.cfg
	c.Reminders = append([]config.Reminder(nil), c.Reminders...)
	fn(&c)
	c.Normalize()
	if err := config.Save(c); err != nil {
		e.mu.Unlock()
		return err
	}
	e.cfg, e.cfgErr = c, nil
	if p, err := config.Path(); err == nil {
		if fi, err := os.Stat(p); err == nil {
			e.cfgMod = fi.ModTime()
		}
	}
	e.nb = netbird.New(c.DaemonAddr)
	e.mu.Unlock()
	e.Poke()
	return nil
}

// Subscribe registers a callback for snapshot updates (called from the engine goroutine).
func (e *Engine) Subscribe(fn func(Snapshot)) {
	e.mu.Lock()
	e.subs = append(e.subs, fn)
	e.mu.Unlock()
}

// Poke forces an immediate poll of NetBird.
func (e *Engine) Poke() {
	select {
	case e.poke <- struct{}{}:
	default:
	}
}

// Run is the main loop. It returns when ctx is cancelled.
func (e *Engine) Run(ctx context.Context) {
	t := time.NewTicker(tick)
	defer t.Stop()
	lastTick := time.Now()
	e.evaluate(ctx, true)
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.poke:
			e.reloadConfigIfChanged()
			e.evaluate(ctx, true)
		case <-t.C:
			now := time.Now()
			// Wall-clock jump much larger than the tick means the machine slept
			// (monotonic clocks pause during sleep on macOS and Linux).
			woke := now.Round(0).Sub(lastTick.Round(0)) > 3*tick
			if woke {
				log.Printf("wake detected (gap %s)", now.Round(0).Sub(lastTick.Round(0)).Round(time.Second))
			}
			lastTick = now
			e.reloadConfigIfChanged()
			e.mu.Lock()
			due := now.Sub(e.lastPoll) >= e.cfg.PollInterval.D()
			e.mu.Unlock()
			e.evaluate(ctx, woke || due)
		}
	}
}

func (e *Engine) reloadConfigIfChanged() {
	p, err := config.Path()
	if err != nil {
		return
	}
	fi, err := os.Stat(p)
	if err != nil {
		return
	}
	e.mu.Lock()
	changed := !fi.ModTime().Equal(e.cfgMod)
	e.mu.Unlock()
	if !changed {
		return
	}
	c, err := config.Load()
	e.mu.Lock()
	e.cfgMod = fi.ModTime()
	e.cfgErr = err
	if err == nil {
		e.cfg = c
		e.nb = netbird.New(c.DaemonAddr)
		log.Printf("config reloaded")
	} else {
		log.Printf("config error (keeping previous settings): %v", err)
	}
	e.mu.Unlock()
}

func (e *Engine) evaluate(ctx context.Context, poll bool) {
	now := time.Now()
	if poll {
		e.mu.Lock()
		nb := e.nb
		e.mu.Unlock()
		st := nb.Status(ctx)
		e.mu.Lock()
		e.last = st
		e.lastPoll = now
		if st.Reachable {
			e.key = st.Key()
		}
		e.mu.Unlock()
	}

	e.mu.Lock()
	st := e.last
	obs := scheduler.Observation{Reachable: st.Reachable, Status: st.Status, ExpiresAt: st.ExpiresAt}
	var events []scheduler.Event
	if e.key != "" {
		s := e.session()
		thresholds := make([]time.Duration, 0, len(e.cfg.Reminders))
		for _, r := range e.cfg.Reminders {
			thresholds = append(thresholds, r.Before.D())
		}
		events = scheduler.Step(s, e.prevObs, obs, now, thresholds, e.cfg.SessionLength.D())
	}
	e.prevObs = obs
	cfg := e.cfg
	e.mu.Unlock()

	e.persist()
	for _, ev := range events {
		e.handle(ev, cfg)
	}
	e.publish()
}

// Refresh polls NetBird once without firing any events (used by standalone CLI commands).
func (e *Engine) Refresh(ctx context.Context) {
	e.mu.Lock()
	nb := e.nb
	e.mu.Unlock()
	st := nb.Status(ctx)
	e.mu.Lock()
	e.last, e.lastPoll = st, time.Now()
	if st.Reachable {
		e.key = st.Key()
	}
	e.mu.Unlock()
}

// session returns the state for the current key (caller holds mu).
func (e *Engine) session() *scheduler.State {
	s := e.data.Sessions[e.key]
	if s == nil {
		s = &scheduler.State{}
		e.data.Sessions[e.key] = s
	}
	return s
}

func (e *Engine) persist() {
	e.mu.Lock()
	b, err := json.MarshalIndent(e.data, "", "  ")
	same := string(b) == string(e.saved)
	e.mu.Unlock()
	if err != nil || same {
		return
	}
	if err := config.WriteFileAtomic(e.statePath, b, 0o600); err != nil {
		log.Printf("saving state: %v", err)
		return
	}
	e.mu.Lock()
	e.saved = b
	e.mu.Unlock()
}

// Snapshot returns the current externally visible state.
func (e *Engine) Snapshot() Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	st := e.last
	s := Snapshot{
		DaemonReachable: st.Reachable,
		DaemonVersion:   st.DaemonVersion,
		Status:          st.Status,
		Profile:         st.Profile,
		Connected:       st.Reachable && (st.Status == "Connected" || st.Status == "Connecting"),
		Extending:       e.extending,
		Version:         e.Version,
		Extend:          e.extendSupportLocked(),
	}
	if st.Err != nil {
		s.DaemonError = st.Err.Error()
	}
	if e.cfgErr != nil {
		s.ConfigError = e.cfgErr.Error()
	}
	s.Level = icons.LevelInactive
	if e.key != "" {
		ss := e.session()
		exp, src := ss.ExpiresAt, ss.Source
		if !st.ExpiresAt.IsZero() {
			// NetBird's live deadline is authoritative (also covers standalone CLI use,
			// where the scheduler has not run yet).
			exp, src = st.ExpiresAt, scheduler.SourceNetBird
		}
		if !exp.IsZero() {
			s.ExpiresAt = &exp
			rem := exp.Sub(now)
			s.RemainingSec = int64(rem / time.Second)
			s.Source = string(src)
			if s.Connected && rem > 0 {
				s.CanSnooze = true
				switch {
				case rem <= 5*time.Minute:
					s.Level = icons.LevelCritical
				case rem <= time.Hour:
					s.Level = icons.LevelWarn
				default:
					s.Level = icons.LevelOK
				}
			}
		} else if s.Connected {
			s.Level = icons.LevelOK
		}
		if !ss.SnoozeUntil.IsZero() {
			su := ss.SnoozeUntil
			s.SnoozeUntil = &su
		}
	}
	return s
}

func (e *Engine) publish() {
	snap := e.Snapshot()
	e.mu.Lock()
	subs := append([]func(Snapshot){}, e.subs...)
	e.mu.Unlock()
	for _, fn := range subs {
		fn(snap)
	}
}

func (e *Engine) extendSupportLocked() string {
	switch e.cfg.AllowExtend {
	case config.ExtendOff:
		return SupportOff
	case config.ExtendOn:
		return SupportYes
	}
	if v := e.data.ExtendSupport[e.key]; v != "" {
		return v
	}
	return SupportUnknown
}

// --- Event handling ---

func (e *Engine) handle(ev scheduler.Event, cfg config.Config) {
	log.Printf("event %s threshold=%s remaining=%s source=%s", ev.Kind, ev.Threshold, ev.Remaining.Round(time.Second), ev.Source)
	env := hookEnv(ev)
	switch ev.Kind {
	case scheduler.EventSessionStart:
		// A new or extended session makes any warning still on screen stale.
		e.closeAlert()
		runHook(cfg.Hooks.SessionStart, env)
		if !cfg.NotifyOnStart {
			return
		}
		title := "NetBird session started"
		if ev.Extended {
			title = "NetBird session extended"
		}
		body := fmt.Sprintf("Expires %s (in %s).", fmtWhen(ev.ExpiresAt), config.FormatDuration(ev.Remaining.Round(time.Minute)))
		if ev.Source == scheduler.SourceEstimated {
			body += " Estimated from your configured session length."
		}
		e.banner(title, body, false)

	case scheduler.EventReminder, scheduler.EventSnooze:
		runHook(cfg.Hooks.Reminder, env)
		style := config.DefaultStyleFor(ev.Remaining)
		if ev.Kind == scheduler.EventReminder {
			for _, r := range cfg.Reminders {
				if r.Before.D() == ev.Threshold {
					style = r.Style
				}
			}
		}
		e.remind(ev, style, cfg)

	case scheduler.EventExpired:
		runHook(cfg.Hooks.Expired, env)
		if !cfg.NotifyOnExpiry {
			return
		}
		e.expiredAlert()
	}
}

func (e *Engine) expiredAlert() {
	go func() {
		choice := e.alert("NetBird session expired", "Your NetBird VPN session has ended. Reconnect to sign in again.", []string{"Dismiss", "Reconnect"})
		if choice == 1 {
			if err := e.Reconnect(); err != nil {
				e.banner("Reconnect failed", err.Error(), false)
			}
		}
	}()
}

func (e *Engine) remind(ev scheduler.Event, style config.Style, cfg config.Config) {
	title := "NetBird session ends in " + config.FormatDuration(roundUp(ev.Remaining))
	body := fmt.Sprintf("Your VPN connection will drop at %s.", fmtWhen(ev.ExpiresAt))
	if ev.Source == scheduler.SourceEstimated {
		body += " (estimated)"
	}
	switch style {
	case config.StyleBanner:
		e.banner(title, body, false)
	case config.StyleSound:
		e.banner(title, body, true)
	default:
		snoozeLabel := "Snooze " + config.FormatDuration(cfg.Snooze.D())
		buttons := []string{"Dismiss", snoozeLabel}
		e.mu.Lock()
		canExtend := e.extendSupportLocked() != SupportNo && e.extendSupportLocked() != SupportOff
		e.mu.Unlock()
		if canExtend {
			buttons = append(buttons, "Extend session")
		} else {
			body += " Your NetBird account does not allow extending sessions."
		}
		go func() {
			switch e.alert(title, body, buttons) {
			case 1:
				e.Snooze(cfg.Snooze.D())
			case 2:
				if err := e.Extend(); err != nil {
					e.banner("Could not extend session", err.Error(), false)
				}
			}
		}()
	}
}

func (e *Engine) banner(title, body string, sound bool) {
	go func() {
		if err := showBanner(title, body, sound); err != nil {
			log.Printf("notification failed: %v", err)
		}
	}()
}

// alert shows one dialog at a time. A newer alert replaces an older one that is
// still open (its information is stale), and closeAlert removes it entirely.
// Returns the chosen button index, or -1 when dismissed or replaced.
func (e *Engine) alert(title, body string, buttons []string) int {
	ctx, cancel := context.WithCancel(context.Background())
	e.mu.Lock()
	if e.alertCancel != nil {
		e.alertCancel()
	}
	e.alertSeq++
	seq := e.alertSeq
	e.alertCancel = cancel
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		if e.alertSeq == seq {
			e.alertCancel = nil
		}
		e.mu.Unlock()
		cancel()
	}()
	choice, err := showAlert(ctx, title, body, buttons)
	if err != nil {
		log.Printf("alert failed, falling back to banner: %v", err)
		e.banner(title, body, true)
	}
	return choice
}

// CloseAlerts closes any open alert dialog (called on quit so no dialog outlives the app).
func (e *Engine) CloseAlerts() { e.closeAlert() }

// closeAlert closes the alert dialog on screen, if any.
func (e *Engine) closeAlert() {
	e.mu.Lock()
	if e.alertCancel != nil {
		e.alertCancel()
		e.alertCancel = nil
		log.Printf("closed stale alert")
	}
	e.mu.Unlock()
}

// --- Actions ---

// Snooze schedules a repeat reminder after d.
func (e *Engine) Snooze(d time.Duration) error {
	if d <= 0 {
		return errors.New("snooze duration must be positive")
	}
	e.mu.Lock()
	if e.key == "" || e.session().ExpiresAt.Before(time.Now()) || !(e.last.Status == "Connected" || e.last.Status == "Connecting") {
		e.mu.Unlock()
		return errors.New("no active NetBird session to snooze reminders for")
	}
	e.session().Snooze(time.Now(), d)
	e.mu.Unlock()
	e.persist()
	e.publish()
	return nil
}

// ResetEstimate restarts the estimated session as if the user logged in at loginAt.
// It is a no-op error when NetBird reports an authoritative deadline.
func (e *Engine) ResetEstimate(loginAt time.Time) error {
	e.mu.Lock()
	if e.key == "" {
		e.mu.Unlock()
		return errors.New("NetBird daemon has not been reached yet")
	}
	if !(e.last.Reachable && (e.last.Status == "Connected" || e.last.Status == "Connecting")) {
		e.mu.Unlock()
		return errors.New("NetBird is not connected; the timer can only be set for an active session")
	}
	s := e.session()
	if s.Source == scheduler.SourceNetBird {
		e.mu.Unlock()
		return errors.New("NetBird reports the session deadline itself; nothing to reset")
	}
	s.StartEstimate(loginAt, e.cfg.SessionLength.D())
	e.mu.Unlock()
	e.persist()
	e.publish()
	return nil
}

// Extend runs NetBird's SSO session-extension flow (blocks until done, up to ~15 min).
func (e *Engine) Extend() error {
	e.mu.Lock()
	if e.cfg.AllowExtend == config.ExtendOff {
		e.mu.Unlock()
		return errors.New("session extension is disabled in the NetbirdWatcher config (allow_extend = off)")
	}
	if e.extending {
		e.mu.Unlock()
		return errors.New("a session extension is already in progress; finish the login in your browser")
	}
	if !(e.last.Reachable && e.last.Status == "Connected") {
		e.mu.Unlock()
		return errors.New("NetBird must be connected to extend the session; use Reconnect instead")
	}
	e.extending = true
	nb, key := e.nb, e.key
	e.mu.Unlock()
	e.publish()

	defer func() {
		e.mu.Lock()
		e.extending = false
		e.mu.Unlock()
		e.Poke()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	deadline, err := nb.Extend(ctx, "", notify.OpenURL)
	e.mu.Lock()
	switch {
	case err == nil:
		e.data.ExtendSupport[key] = SupportYes
	case errors.Is(err, netbird.ErrExtendUnsupported):
		e.data.ExtendSupport[key] = SupportNo
	}
	e.mu.Unlock()
	e.persist()
	if err != nil {
		log.Printf("extend failed: %v", err)
		return err
	}
	log.Printf("session extended until %s", deadline.Local())
	return nil
}

// Reconnect runs `netbird up`, which opens the SSO login in the browser when needed.
func (e *Engine) Reconnect() error {
	cfg := e.Config()
	path, err := netbird.FindCLI(cfg.NetbirdPath)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	out, err := runCmd(ctx, path, "up")
	e.Poke()
	if err != nil {
		return fmt.Errorf("netbird up: %v: %s", err, lastLine(out))
	}
	return nil
}

// TestExpired shows the session-expired alert (its Reconnect button really runs `netbird up`).
func (e *Engine) TestExpired() { e.expiredAlert() }

// TestReminder shows a sample reminder in the given style.
func (e *Engine) TestReminder(style config.Style) {
	cfg := e.Config()
	ev := scheduler.Event{Kind: scheduler.EventReminder, Remaining: 30 * time.Minute, ExpiresAt: time.Now().Add(30 * time.Minute)}
	e.remind(ev, style, cfg)
}

func roundUp(d time.Duration) time.Duration {
	if d <= 0 {
		return 0
	}
	return (d + time.Minute - 1).Truncate(time.Minute)
}

func fmtWhen(t time.Time) string {
	t = t.Local()
	now := time.Now()
	switch {
	case sameDay(t, now):
		return t.Format("15:04")
	case sameDay(t, now.AddDate(0, 0, 1)):
		return "tomorrow " + t.Format("15:04")
	}
	return t.Format("Mon Jan 2 15:04")
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}
