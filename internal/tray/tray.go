// Package tray renders NetbirdWatcher's tray/menu-bar icon and menu.
package tray

import (
	"fmt"
	"log"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"fyne.io/systray"

	"github.com/gmezo-ux/netbirdwatcher/internal/app"
	"github.com/gmezo-ux/netbirdwatcher/internal/autostart"
	"github.com/gmezo-ux/netbirdwatcher/internal/config"
	"github.com/gmezo-ux/netbirdwatcher/internal/icons"
	"github.com/gmezo-ux/netbirdwatcher/internal/notify"
)

var (
	reminderPresets = []time.Duration{4 * time.Hour, 2 * time.Hour, time.Hour, 30 * time.Minute, 15 * time.Minute, 10 * time.Minute, 5 * time.Minute, time.Minute}
	lengthPresets   = []time.Duration{8 * time.Hour, 12 * time.Hour, 24 * time.Hour, 36 * time.Hour, 48 * time.Hour, 72 * time.Hour, 7 * 24 * time.Hour}
	snoozePresets   = []time.Duration{5 * time.Minute, 10 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour}
	styleChoices    = []struct {
		style config.Style // "" = off
		label string
	}{{"", "Off"}, {config.StyleBanner, "Banner"}, {config.StyleSound, "Banner + sound"}, {config.StyleAlert, "Alert dialog"}}
)

// Tray owns all menu items. Menu calls are goroutine-safe in fyne.io/systray.
type Tray struct {
	e       *app.Engine
	logPath string
	quit    func()

	mu        sync.Mutex
	level     icons.Level
	status    *systray.MenuItem
	timeLeft  *systray.MenuItem
	estimated *systray.MenuItem
	extend    *systray.MenuItem
	reconnect *systray.MenuItem
	remindIn  *systray.MenuItem
	reset     *systray.MenuItem
	setLogin  *systray.MenuItem

	remindersMenu *systray.MenuItem
	reminderRows  map[time.Duration]*reminderRow
	lengthMenu    *systray.MenuItem
	lengthItems   map[time.Duration]*systray.MenuItem
	lengthCustom  *systray.MenuItem
	snoozeMenu    *systray.MenuItem
	snoozeItems   map[time.Duration]*systray.MenuItem
	extendMode    map[config.AllowExtend]*systray.MenuItem
	notifyStart   *systray.MenuItem
	menuBarTime   *systray.MenuItem
	loginItem     *systray.MenuItem
}

type reminderRow struct {
	parent *systray.MenuItem
	styles []*systray.MenuItem
}

// Run blocks running the tray event loop (must be called on the main goroutine).
func Run(e *app.Engine, logPath string, onReady func(quit func()), onExit func()) {
	// Clean up before systray.Quit: on macOS the tray library terminates the app
	// without reliably calling onExit, so open dialogs would otherwise linger.
	var once sync.Once
	quit := func() {
		once.Do(func() {
			log.Printf("exiting")
			e.CloseAlerts()
			time.Sleep(300 * time.Millisecond) // let dialog helpers be killed
			systray.Quit()
		})
	}
	t := &Tray{e: e, logPath: logPath, quit: quit, level: "-"}
	systray.Run(func() {
		t.build()
		e.Subscribe(t.update)
		t.update(e.Snapshot())
		onReady(quit)
	}, onExit)
}

func (t *Tray) build() {
	systray.SetTitle("")
	systray.SetTooltip("NetbirdWatcher")
	t.setIcon(icons.LevelInactive)

	// Info rows stay enabled: disabled items render in faint grey on macOS, which made
	// the time left hard to read. Clicking one refreshes from NetBird.
	t.status = systray.AddMenuItem("NetBird: checking…", "Click to refresh")
	on(t.status, t.e.Poke)
	t.timeLeft = systray.AddMenuItem("Session: unknown", "Click to refresh")
	on(t.timeLeft, t.e.Poke)
	t.estimated = systray.AddMenuItem("Estimated from your session-length setting", "NetBird does not report the deadline for this account")
	on(t.estimated, t.e.Poke)
	t.estimated.Hide()
	systray.AddSeparator()

	t.extend = systray.AddMenuItem("Extend session now…", "Sign in again in your browser to push the deadline back; the tunnel stays up")
	on(t.extend, func() { t.doExtend() })
	t.reconnect = systray.AddMenuItem("Reconnect NetBird…", "Runs 'netbird up' (opens the sign-in page if needed)")
	on(t.reconnect, func() {
		if err := t.e.Reconnect(); err != nil {
			t.errorBanner("Reconnect failed", err)
		}
	})
	t.remindIn = systray.AddMenuItem("Remind me again in", "")
	for _, d := range snoozePresets {
		d := d
		on(t.remindIn.AddSubMenuItem(humanDur(d), ""), func() {
			if err := t.e.Snooze(d); err != nil {
				t.errorBanner("Snooze failed", err)
			}
		})
	}
	t.reset = systray.AddMenuItem("I just signed in (restart timer)", "Restart the estimated session from now")
	on(t.reset, func() {
		if err := t.e.ResetEstimate(time.Now()); err != nil {
			t.errorBanner("Could not restart timer", err)
		}
	})
	t.reset.Hide()
	t.setLogin = systray.AddMenuItem("Set sign-in time…", "Correct the estimate if you signed in before NetbirdWatcher started")
	on(t.setLogin, func() {
		v, ok, err := notify.Prompt("NetbirdWatcher", "When did you sign in to NetBird? (HH:MM today, or e.g. 2h ago)", time.Now().Format("15:04"))
		if err != nil {
			t.errorBanner("Can't show input dialog", err)
			return
		}
		if !ok {
			return
		}
		at, err := parseSignIn(v)
		if err == nil {
			err = t.e.ResetEstimate(at)
		}
		if err != nil {
			t.errorBanner("Could not set sign-in time", err)
		}
	})
	t.setLogin.Hide()
	systray.AddSeparator()

	t.buildReminders()
	t.buildSettings()

	test := systray.AddMenuItem("Test a reminder", "")
	for _, s := range styleChoices[1:] {
		s := s
		on(test.AddSubMenuItem(s.label, ""), func() { t.e.TestReminder(s.style) })
	}
	on(test.AddSubMenuItem("Session expired", "Shows the expiry alert; its Reconnect button runs 'netbird up'"), func() { t.e.TestExpired() })
	systray.AddSeparator()
	on(systray.AddMenuItem("About NetbirdWatcher…", "Version "+t.e.Version), t.showAbout)
	on(systray.AddMenuItem("Quit NetbirdWatcher", ""), func() { t.quit() })
}

const (
	projectAuthor = "gmezo-ux"
	projectURL    = "https://github.com/gmezo-ux/netbirdwatcher"
)

func aboutText(version string) string {
	return "Version " + version + "\n\n" +
		"Reminds you before your NetBird VPN session expires.\n\n" +
		"Author: " + projectAuthor + "\n" +
		"Open source, MIT License\n" +
		projectURL
}

func (t *Tray) showAbout() {
	i, err := notify.Info("About NetbirdWatcher", aboutText(t.e.Version), []string{"Open GitHub Page", "OK"})
	if err != nil {
		t.errorBanner("Can't show About dialog", err)
		return
	}
	if i == 0 {
		if err := notify.OpenURL(projectURL); err != nil {
			t.errorBanner("Could not open the project page", err)
		}
	}
}

func (t *Tray) buildReminders() {
	t.remindersMenu = systray.AddMenuItem("Reminders", "When to warn before the session ends")
	t.reminderRows = map[time.Duration]*reminderRow{}
	durs := append([]time.Duration(nil), reminderPresets...)
	for _, r := range t.e.Config().Reminders {
		if !contains(durs, r.Before.D()) {
			durs = append(durs, r.Before.D())
		}
	}
	sort.Slice(durs, func(i, j int) bool { return durs[i] > durs[j] })
	for _, d := range durs {
		t.addReminderRow(d)
	}
	t.remindersMenu.AddSeparator()
	on(t.remindersMenu.AddSubMenuItem("Add custom reminder…", "e.g. 45m or 3h"), func() {
		v, ok, err := notify.Prompt("NetbirdWatcher", "Remind me this long before the session ends (e.g. 45m, 3h):", "45m")
		if err != nil {
			t.errorBanner("Can't show input dialog", err)
			return
		}
		if !ok {
			return
		}
		d, err := config.ParseDuration(v)
		if err != nil || d <= 0 {
			t.errorBanner("Invalid duration", fmt.Errorf("%q", v))
			return
		}
		t.mu.Lock()
		_, exists := t.reminderRows[d]
		t.mu.Unlock()
		if !exists {
			t.addReminderRow(d) // appended at the end of the submenu; tidied on next launch
		}
		t.setReminderStyle(d, config.DefaultStyleFor(d))
	})
}

func (t *Tray) addReminderRow(d time.Duration) {
	row := &reminderRow{parent: t.remindersMenu.AddSubMenuItem(humanDur(d)+" before", "")}
	for _, c := range styleChoices {
		c := c
		item := row.parent.AddSubMenuItemCheckbox(c.label, "", false)
		on(item, func() { t.setReminderStyle(d, c.style) })
		row.styles = append(row.styles, item)
	}
	t.mu.Lock()
	t.reminderRows[d] = row
	t.mu.Unlock()
}

func (t *Tray) setReminderStyle(d time.Duration, s config.Style) {
	err := t.e.UpdateConfig(func(c *config.Config) {
		if s == "" {
			c.RemoveReminder(d)
		} else {
			c.SetReminder(d, s)
		}
	})
	if err != nil {
		t.errorBanner("Could not save settings", err)
	}
	t.refreshSettings()
}

func (t *Tray) buildSettings() {
	settings := systray.AddMenuItem("Settings", "")

	t.lengthMenu = settings.AddSubMenuItem("Session length", "Used only when NetBird does not report the deadline")
	t.lengthItems = map[time.Duration]*systray.MenuItem{}
	for _, d := range lengthPresets {
		d := d
		item := t.lengthMenu.AddSubMenuItemCheckbox(humanDur(d), "", false)
		on(item, func() { t.saveConfig(func(c *config.Config) { c.SessionLength = config.Duration(d) }) })
		t.lengthItems[d] = item
	}
	t.lengthCustom = t.lengthMenu.AddSubMenuItemCheckbox("Custom…", "", false)
	on(t.lengthCustom, func() {
		cur := config.FormatDuration(t.e.Config().SessionLength.D())
		v, ok, err := notify.Prompt("NetbirdWatcher", "NetBird session length (e.g. 36h, 7d, 1d12h):", cur)
		if err != nil {
			t.errorBanner("Can't show input dialog", err)
			return
		}
		if !ok {
			t.refreshSettings()
			return
		}
		d, err := config.ParseDuration(v)
		if err != nil || d < 10*time.Minute {
			t.errorBanner("Invalid session length", fmt.Errorf("%q", v))
			t.refreshSettings()
			return
		}
		t.saveConfig(func(c *config.Config) { c.SessionLength = config.Duration(d) })
	})

	t.snoozeMenu = settings.AddSubMenuItem("Snooze length", "Used by the Snooze button on alerts")
	t.snoozeItems = map[time.Duration]*systray.MenuItem{}
	for _, d := range snoozePresets {
		d := d
		item := t.snoozeMenu.AddSubMenuItemCheckbox(humanDur(d), "", false)
		on(item, func() { t.saveConfig(func(c *config.Config) { c.Snooze = config.Duration(d) }) })
		t.snoozeItems[d] = item
	}

	ext := settings.AddSubMenuItem("Session extension", "Offer 'Extend session' when NetBird allows it")
	t.extendMode = map[config.AllowExtend]*systray.MenuItem{}
	for _, m := range []struct {
		mode  config.AllowExtend
		label string
	}{{config.ExtendAuto, "Auto-detect"}, {config.ExtendOn, "Always offer"}, {config.ExtendOff, "Never offer"}} {
		m := m
		item := ext.AddSubMenuItemCheckbox(m.label, "", false)
		on(item, func() { t.saveConfig(func(c *config.Config) { c.AllowExtend = m.mode }) })
		t.extendMode[m.mode] = item
	}

	t.notifyStart = settings.AddSubMenuItemCheckbox("Notify when a session starts", "", false)
	on(t.notifyStart, func() { t.saveConfig(func(c *config.Config) { c.NotifyOnStart = !c.NotifyOnStart }) })
	if runtime.GOOS == "darwin" {
		t.menuBarTime = settings.AddSubMenuItemCheckbox("Show time left in menu bar", "Otherwise only in the last hour", false)
		on(t.menuBarTime, func() {
			t.saveConfig(func(c *config.Config) { c.MenuBarTime = !c.MenuBarTime })
			t.update(t.e.Snapshot())
		})
	}

	t.loginItem = settings.AddSubMenuItemCheckbox("Launch at login", "", autostart.Enabled())
	on(t.loginItem, func() {
		var err error
		if autostart.Enabled() {
			err = autostart.Disable()
		} else {
			err = autostart.Enable()
		}
		if err != nil {
			t.errorBanner("Could not change login item", err)
		}
		t.refreshSettings()
	})

	settings.AddSeparator()
	on(settings.AddSubMenuItem("Edit config file…", "Hooks, daemon address and more"), func() {
		if p, err := config.Path(); err == nil {
			if err := notify.OpenFile(p); err != nil {
				t.errorBanner("Could not open config", err)
			}
		}
	})
	on(settings.AddSubMenuItem("Open log", ""), func() {
		if err := notify.OpenFile(t.logPath); err != nil {
			t.errorBanner("Could not open log", err)
		}
	})
	t.refreshSettings()
}

func (t *Tray) saveConfig(fn func(*config.Config)) {
	if err := t.e.UpdateConfig(fn); err != nil {
		t.errorBanner("Could not save settings", err)
	}
	t.refreshSettings()
}

// refreshSettings syncs every checkbox with the current config.
func (t *Tray) refreshSettings() {
	c := t.e.Config()
	t.mu.Lock()
	defer t.mu.Unlock()
	for d, row := range t.reminderRows {
		style := config.Style("")
		for _, r := range c.Reminders {
			if r.Before.D() == d {
				style = r.Style
			}
		}
		label := "Off"
		for i, sc := range styleChoices {
			setChecked(row.styles[i], sc.style == style)
			if sc.style == style {
				label = sc.label
			}
		}
		mark := "    "
		if style != "" {
			mark = "✓ "
		}
		row.parent.SetTitle(fmt.Sprintf("%s%s before — %s", mark, humanDur(d), label))
	}
	custom := true
	for d, item := range t.lengthItems {
		match := d == c.SessionLength.D()
		setChecked(item, match)
		if match {
			custom = false
		}
	}
	setChecked(t.lengthCustom, custom)
	if custom {
		t.lengthCustom.SetTitle("Custom (" + humanDur(c.SessionLength.D()) + ")…")
	} else {
		t.lengthCustom.SetTitle("Custom…")
	}
	t.lengthMenu.SetTitle("Session length: " + humanDur(c.SessionLength.D()))
	for d, item := range t.snoozeItems {
		setChecked(item, d == c.Snooze.D())
	}
	t.snoozeMenu.SetTitle("Snooze length: " + humanDur(c.Snooze.D()))
	for m, item := range t.extendMode {
		setChecked(item, m == c.AllowExtend)
	}
	setChecked(t.notifyStart, c.NotifyOnStart)
	if t.menuBarTime != nil {
		setChecked(t.menuBarTime, c.MenuBarTime)
	}
	setChecked(t.loginItem, autostart.Enabled())
	t.remindersMenu.SetTitle(fmt.Sprintf("Reminders (%d)", len(c.Reminders)))
}

// update renders a snapshot (called from the engine goroutine).
func (t *Tray) update(s app.Snapshot) {
	t.setIcon(s.Level)

	switch {
	case !s.DaemonReachable:
		t.status.SetTitle("NetBird: not running")
		if s.DaemonError != "" {
			t.status.SetTooltip(s.DaemonError)
		}
	default:
		p := ""
		if s.Profile != "" && s.Profile != "default" {
			p = " · " + s.Profile
		}
		t.status.SetTitle("NetBird: " + humanStatus(s.Status) + p)
		t.status.SetTooltip("Click to refresh")
	}

	tooltip := "NetbirdWatcher"
	title := ""
	switch {
	case s.ExpiresAt == nil:
		t.timeLeft.SetTitle("Session: no deadline known")
	case s.Remaining() <= 0:
		t.timeLeft.SetTitle("Session expired " + s.ExpiresAt.Local().Format("Mon 15:04"))
		tooltip += " — session expired"
	default:
		left := humanLeft(s.Remaining())
		t.timeLeft.SetTitle(fmt.Sprintf("%s left · ends %s", left, s.ExpiresAt.Local().Format("Mon 15:04")))
		tooltip += " — " + left + " left"
		if s.Connected && runtime.GOOS == "darwin" && (s.Level != icons.LevelOK || t.e.Config().MenuBarTime) {
			title = " " + compactLeft(s.Remaining()) // countdown next to the menu-bar icon
		}
	}
	if s.SnoozeUntil != nil {
		tooltip += fmt.Sprintf(" (reminder at %s)", s.SnoozeUntil.Local().Format("15:04"))
	}
	if s.ConfigError != "" {
		tooltip += " — config error: " + s.ConfigError
	}
	systray.SetTooltip(tooltip)
	systray.SetTitle(title)

	show(t.estimated, s.Source == "estimated")
	show(t.reset, s.Source == "estimated" && s.Connected)
	show(t.setLogin, s.Source == "estimated" && s.Connected)

	switch {
	case s.Extending:
		t.extend.SetTitle("Extending… finish signing in in your browser")
		t.extend.Disable()
		t.extend.Show()
	case s.Extend == app.SupportNo:
		t.extend.SetTitle("Extend session (not allowed by your NetBird admin)")
		t.extend.Disable()
		show(t.extend, s.Connected)
	case s.Extend == app.SupportOff:
		t.extend.Hide()
	default:
		t.extend.SetTitle("Extend session now…")
		enable(t.extend, s.Status == "Connected")
		show(t.extend, s.Connected)
	}
	show(t.reconnect, s.DaemonReachable && !s.Connected)
	show(t.remindIn, s.CanSnooze)
}

func (t *Tray) setIcon(l icons.Level) {
	t.mu.Lock()
	same := t.level == l
	t.level = l
	t.mu.Unlock()
	if same {
		return
	}
	b, template := icons.Tray(l)
	if template {
		systray.SetTemplateIcon(b, b)
	} else {
		systray.SetIcon(b)
	}
}

func (t *Tray) doExtend() {
	go func() {
		if err := t.e.Extend(); err != nil {
			t.errorBanner("Could not extend session", err)
		}
	}()
}

func (t *Tray) errorBanner(title string, err error) {
	log.Printf("%s: %v", title, err)
	go notify.Banner(title, err.Error(), false)
}

// --- helpers ---

func on(item *systray.MenuItem, fn func()) {
	go func() {
		for range item.ClickedCh {
			func() {
				defer func() {
					if r := recover(); r != nil {
						log.Printf("menu handler panic: %v", r)
					}
				}()
				fn()
			}()
		}
	}()
}

func setChecked(item *systray.MenuItem, v bool) {
	if v {
		item.Check()
	} else {
		item.Uncheck()
	}
}

func show(item *systray.MenuItem, v bool) {
	if v {
		item.Show()
	} else {
		item.Hide()
	}
}

func enable(item *systray.MenuItem, v bool) {
	if v {
		item.Enable()
	} else {
		item.Disable()
	}
}

func contains(ds []time.Duration, d time.Duration) bool {
	for _, x := range ds {
		if x == d {
			return true
		}
	}
	return false
}

func humanStatus(s string) string {
	switch s {
	case "NeedsLogin":
		return "needs sign-in"
	case "SessionExpired":
		return "session expired"
	case "LoginFailed":
		return "sign-in failed"
	case "Idle":
		return "disconnected"
	case "":
		return "unknown"
	}
	return strings.ToLower(s)
}

// humanDur renders preset durations: "7 days", "36 hours", "1 hour", "30 min".
func humanDur(d time.Duration) string {
	switch {
	case d%(24*time.Hour) == 0 && d >= 72*time.Hour:
		return fmt.Sprintf("%d days", d/(24*time.Hour))
	case d%time.Hour == 0:
		if d == time.Hour {
			return "1 hour"
		}
		return fmt.Sprintf("%d hours", d/time.Hour)
	case d < time.Hour && d%time.Minute == 0:
		return fmt.Sprintf("%d min", d/time.Minute)
	}
	return config.FormatDuration(d)
}

// humanLeft renders a countdown: "2d 3h", "5h 12m", "25m", "40s".
func humanLeft(d time.Duration) string {
	switch {
	case d >= 48*time.Hour:
		return fmt.Sprintf("%dd %dh", d/(24*time.Hour), d%(24*time.Hour)/time.Hour)
	case d >= time.Hour:
		return fmt.Sprintf("%dh %02dm", d/time.Hour, d%time.Hour/time.Minute)
	case d >= time.Minute:
		return fmt.Sprintf("%dm", (d+time.Minute-1)/time.Minute)
	}
	return fmt.Sprintf("%ds", d/time.Second)
}

// compactLeft is a short countdown for the menu bar: "29h", "3h 20m", "45m".
func compactLeft(d time.Duration) string {
	switch {
	case d >= 10*time.Hour:
		return fmt.Sprintf("%dh", d/time.Hour)
	case d >= time.Hour:
		return fmt.Sprintf("%dh %02dm", d/time.Hour, d%time.Hour/time.Minute)
	case d >= time.Minute:
		return fmt.Sprintf("%dm", (d+time.Minute-1)/time.Minute)
	}
	return fmt.Sprintf("%ds", d/time.Second)
}

// parseSignIn accepts "HH:MM" (most recent past occurrence) or "<duration> ago" / "<duration>".
func parseSignIn(v string) (time.Time, error) {
	v = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "ago"))
	if t, err := time.ParseInLocation("15:04", v, time.Local); err == nil {
		n := time.Now()
		r := time.Date(n.Year(), n.Month(), n.Day(), t.Hour(), t.Minute(), 0, 0, time.Local)
		if r.After(n) {
			r = r.AddDate(0, 0, -1)
		}
		return r, nil
	}
	d, err := config.ParseDuration(v)
	if err != nil {
		return time.Time{}, fmt.Errorf("use HH:MM or a duration like 2h ago")
	}
	return time.Now().Add(-d), nil
}
