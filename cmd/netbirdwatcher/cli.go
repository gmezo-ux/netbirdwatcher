package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gmezo-ux/netbirdwatcher/internal/app"
	"github.com/gmezo-ux/netbirdwatcher/internal/autostart"
	"github.com/gmezo-ux/netbirdwatcher/internal/config"
	"github.com/gmezo-ux/netbirdwatcher/internal/ipc"
	"github.com/gmezo-ux/netbirdwatcher/internal/notify"
)

const usage = `NetbirdWatcher — reminders before your NetBird VPN session expires.

Usage:
  netbirdwatcher                         start the tray app
  netbirdwatcher run [--headless]        start in the foreground (--headless: no tray icon)
  netbirdwatcher status [--json]         show session status
  netbirdwatcher extend                  extend the session (opens SSO sign-in in your browser)
  netbirdwatcher reconnect               run 'netbird up' (sign in again after expiry)
  netbirdwatcher snooze [DURATION]       remind again after DURATION (default: config snooze)
  netbirdwatcher reset [--at TIME|--ago DURATION]
                                      restart the estimated session timer (when NetBird
                                      does not report the deadline)
  netbirdwatcher test [banner|sound|alert|expired]
                                      show a sample reminder (or the expiry alert)
  netbirdwatcher reminders               list reminders
  netbirdwatcher reminders add DURATION [banner|sound|alert]
  netbirdwatcher reminders rm DURATION
  netbirdwatcher config path|show|edit
  netbirdwatcher config get KEY
  netbirdwatcher config set KEY VALUE    e.g. config set session_length 36h
  netbirdwatcher autostart on|off|status
  netbirdwatcher quit                    stop the running instance
  netbirdwatcher version

Durations: 30s, 5m, 1h30m, 36h, 7d.
Config keys: session_length, snooze, allow_extend (auto|on|off), notify_on_start,
  notify_on_expiry, poll_interval, daemon_addr, netbird_path,
  hooks.session_start, hooks.reminder, hooks.expired
`

func runCLI(args []string) int {
	cmd, rest := args[0], args[1:]
	var err error
	switch cmd {
	case "help", "-h", "--help":
		fmt.Print(usage)
	case "version", "--version", "-v":
		fmt.Println("netbirdwatcher", version)
	case "run":
		return runApp(len(rest) > 0 && rest[0] == "--headless")
	case "status":
		err = cmdStatus(len(rest) > 0 && rest[0] == "--json")
	case "extend":
		err = cmdExtend()
	case "reconnect":
		err = withInstance(func(c *ipc.Client) error { return c.Post("/v1/reconnect", nil) },
			func(e *app.Engine) error { return e.Reconnect() })
	case "snooze":
		d := config.FormatDuration(loadCfg().Snooze.D())
		if len(rest) > 0 {
			d = rest[0]
		}
		err = requireInstance(func(c *ipc.Client) error { return c.Post("/v1/snooze", url.Values{"for": {d}}) })
		if err == nil {
			fmt.Println("Snoozed for", d)
		}
	case "reset":
		err = cmdReset(rest)
	case "test":
		style := "alert"
		if len(rest) > 0 {
			style = rest[0]
		}
		err = requireInstance(func(c *ipc.Client) error { return c.Post("/v1/test", url.Values{"style": {style}}) })
	case "reminders":
		err = cmdReminders(rest)
	case "config":
		err = cmdConfig(rest)
	case "autostart":
		err = cmdAutostart(rest)
	case "quit":
		err = requireInstance(func(c *ipc.Client) error { return c.Post("/v1/quit", nil) })
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", cmd, usage)
		return 2
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "netbirdwatcher:", err)
		return 1
	}
	return 0
}

func loadCfg() config.Config {
	c, _ := config.Load()
	return c
}

func requireInstance(fn func(*ipc.Client) error) error {
	c, err := ipc.Dial()
	if err != nil {
		return errors.New("netbirdwatcher is not running (start it with 'netbirdwatcher' or 'netbirdwatcher run --headless')")
	}
	return fn(c)
}

// withInstance uses the running instance when present, else acts standalone.
func withInstance(remote func(*ipc.Client) error, local func(*app.Engine) error) error {
	if c, err := ipc.Dial(); err == nil {
		return remote(c)
	}
	e, err := app.New(version)
	if err != nil {
		return err
	}
	e.Refresh(context.Background())
	return local(e)
}

func cmdStatus(asJSON bool) error {
	var s app.Snapshot
	running := true
	if c, err := ipc.Dial(); err == nil {
		if s, err = c.Status(); err != nil {
			return err
		}
	} else {
		running = false
		e, err := app.New(version)
		if err != nil {
			return err
		}
		e.Refresh(context.Background())
		s = e.Snapshot()
	}
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(struct {
			app.Snapshot
			Running bool `json:"netbirdwatcher_running"`
		}{s, running})
	}
	if !s.DaemonReachable {
		fmt.Println("NetBird:     not reachable —", s.DaemonError)
	} else {
		fmt.Printf("NetBird:     %s (profile %s, daemon %s)\n", s.Status, orDash(s.Profile), s.DaemonVersion)
	}
	switch {
	case s.ExpiresAt == nil:
		fmt.Println("Session:     no deadline known")
	case s.Remaining() <= 0:
		fmt.Printf("Session:     expired at %s\n", s.ExpiresAt.Local().Format("Mon Jan 2 15:04"))
	default:
		src := "reported by NetBird"
		if s.Source == "estimated" {
			src = "estimated from session_length"
		}
		fmt.Printf("Session:     %s left, ends %s (%s)\n", config.FormatDuration(s.Remaining().Round(time.Minute)), s.ExpiresAt.Local().Format("Mon Jan 2 15:04"), src)
	}
	fmt.Printf("Extend:      %s\n", s.Extend)
	if s.SnoozeUntil != nil {
		fmt.Printf("Snoozed:     until %s\n", s.SnoozeUntil.Local().Format("15:04"))
	}
	c := loadCfg()
	var rs []string
	for _, r := range c.Reminders {
		rs = append(rs, fmt.Sprintf("%s (%s)", config.FormatDuration(r.Before.D()), r.Style))
	}
	fmt.Printf("Reminders:   %s\n", orDash(strings.Join(rs, ", ")))
	if s.ConfigError != "" {
		fmt.Println("Config:      ERROR", s.ConfigError)
	}
	fmt.Printf("NetbirdWatcher: %s\n", map[bool]string{true: "running", false: "not running"}[running])
	return nil
}

func cmdExtend() error {
	fmt.Println("Opening NetBird sign-in in your browser… (waiting for you to finish)")
	err := withInstance(func(c *ipc.Client) error { return c.Post("/v1/extend", nil) },
		func(e *app.Engine) error { return e.Extend() })
	if err == nil {
		fmt.Println("Session extended.")
		return cmdStatus(false)
	}
	return err
}

func cmdReset(rest []string) error {
	at := time.Now()
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case "--at":
			if i+1 >= len(rest) {
				return errors.New("--at needs a time (RFC3339, e.g. 2026-12-10T09:00:00-05:00, or HH:MM today)")
			}
			t, err := parseTime(rest[i+1])
			if err != nil {
				return err
			}
			at, i = t, i+1
		case "--ago":
			if i+1 >= len(rest) {
				return errors.New("--ago needs a duration")
			}
			d, err := config.ParseDuration(rest[i+1])
			if err != nil {
				return err
			}
			at, i = time.Now().Add(-d), i+1
		default:
			return fmt.Errorf("unknown flag %q", rest[i])
		}
	}
	err := withInstance(func(c *ipc.Client) error {
		return c.Post("/v1/reset", url.Values{"at": {at.Format(time.RFC3339)}})
	}, func(e *app.Engine) error { return e.ResetEstimate(at) })
	if err == nil {
		fmt.Println("Session timer restarted from", at.Local().Format("Mon 15:04"))
	}
	return err
}

func parseTime(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	if t, err := time.ParseInLocation("15:04", s, time.Local); err == nil {
		n := time.Now()
		r := time.Date(n.Year(), n.Month(), n.Day(), t.Hour(), t.Minute(), 0, 0, time.Local)
		if r.After(n) {
			r = r.AddDate(0, 0, -1)
		}
		return r, nil
	}
	return time.Time{}, fmt.Errorf("cannot parse time %q (use RFC3339 or HH:MM)", s)
}

func cmdReminders(rest []string) error {
	if len(rest) == 0 || rest[0] == "list" {
		for _, r := range loadCfg().Reminders {
			fmt.Printf("%-8s %s\n", config.FormatDuration(r.Before.D()), r.Style)
		}
		return nil
	}
	if len(rest) < 2 {
		return errors.New("usage: reminders add DURATION [banner|sound|alert] | reminders rm DURATION")
	}
	d, err := config.ParseDuration(rest[1])
	if err != nil {
		return err
	}
	return editConfig(func(c *config.Config) error {
		switch rest[0] {
		case "add", "set":
			style := config.DefaultStyleFor(d)
			if len(rest) > 2 {
				style = config.Style(rest[2])
				if !style.Valid() {
					return fmt.Errorf("style must be banner, sound or alert")
				}
			}
			c.SetReminder(d, style)
		case "rm", "remove", "del":
			if !c.RemoveReminder(d) {
				return fmt.Errorf("no reminder at %s", config.FormatDuration(d))
			}
		default:
			return fmt.Errorf("unknown reminders command %q", rest[0])
		}
		return nil
	})
}

func editConfig(fn func(*config.Config) error) error {
	c, err := config.Load()
	if err != nil {
		return fmt.Errorf("fix the config file first: %w", err)
	}
	if err := fn(&c); err != nil {
		return err
	}
	if err := config.Save(c); err != nil {
		return err
	}
	if cl, err := ipc.Dial(); err == nil {
		cl.Post("/v1/reload", nil)
	}
	return nil
}

func cmdConfig(rest []string) error {
	p, err := config.Path()
	if err != nil {
		return err
	}
	if len(rest) == 0 {
		rest = []string{"show"}
	}
	switch rest[0] {
	case "path":
		fmt.Println(p)
	case "show":
		c, err := config.Load()
		if err != nil {
			return err
		}
		b, _ := json.MarshalIndent(c, "", "  ")
		fmt.Println(string(b))
	case "edit":
		if ed := os.Getenv("EDITOR"); ed != "" {
			return runEditor(ed, p)
		}
		return notify.OpenFile(p)
	case "get":
		if len(rest) < 2 {
			return errors.New("usage: config get KEY")
		}
		m, err := configMap(loadCfg())
		if err != nil {
			return err
		}
		v, ok := lookup(m, rest[1])
		if !ok {
			return fmt.Errorf("unknown key %q", rest[1])
		}
		b, _ := json.Marshal(v)
		fmt.Println(strings.Trim(string(b), `"`))
	case "set":
		if len(rest) < 3 {
			return errors.New("usage: config set KEY VALUE")
		}
		return editConfig(func(c *config.Config) error { return setKey(c, rest[1], strings.Join(rest[2:], " ")) })
	default:
		return fmt.Errorf("unknown config command %q", rest[0])
	}
	return nil
}

func configMap(c config.Config) (map[string]any, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	return m, json.Unmarshal(b, &m)
}

func lookup(m map[string]any, key string) (any, bool) {
	parts := strings.Split(key, ".")
	var cur any = m
	for _, p := range parts {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = mm[p]; !ok {
			return nil, false
		}
	}
	return cur, true
}

// setKey sets a scalar key (dotted for nested) and round-trips through JSON so
// all normal validation (durations etc.) applies.
func setKey(c *config.Config, key, value string) error {
	if key == "reminders" {
		return errors.New("use 'netbirdwatcher reminders add/rm'")
	}
	m, err := configMap(*c)
	if err != nil {
		return err
	}
	parts := strings.Split(key, ".")
	parent := m
	for _, p := range parts[:len(parts)-1] {
		next, ok := parent[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			parent[p] = next
		}
		parent = next
	}
	leaf := parts[len(parts)-1]
	old, exists := parent[leaf]
	if !exists && !knownKey(key) {
		return fmt.Errorf("unknown key %q", key)
	}
	switch old.(type) {
	case bool:
		b, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("%s must be true or false", key)
		}
		parent[leaf] = b
	default:
		parent[leaf] = value
	}
	b, _ := json.Marshal(m)
	nc, err := config.Parse(b)
	if err != nil {
		return err
	}
	*c = nc
	return nil
}

func knownKey(k string) bool {
	switch k {
	case "daemon_addr", "netbird_path", "hooks.session_start", "hooks.reminder", "hooks.expired":
		return true
	}
	return false
}

func cmdAutostart(rest []string) error {
	if len(rest) == 0 || rest[0] == "status" {
		fmt.Println(map[bool]string{true: "on", false: "off"}[autostart.Enabled()])
		return nil
	}
	switch rest[0] {
	case "on":
		return autostart.Enable()
	case "off":
		return autostart.Disable()
	}
	return errors.New("usage: autostart on|off|status")
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
