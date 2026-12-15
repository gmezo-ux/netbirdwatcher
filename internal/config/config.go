// Package config loads, validates and saves NetbirdWatcher's user configuration.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Style controls how loud a reminder is.
type Style string

const (
	StyleBanner Style = "banner" // quiet OS notification
	StyleSound  Style = "sound"  // notification + sound
	StyleAlert  Style = "alert"  // dialog that stays until dismissed + sound
)

func (s Style) Valid() bool { return s == StyleBanner || s == StyleSound || s == StyleAlert }

// Duration is a time.Duration that (un)marshals as a human string like "36h" or "1h30m".
type Duration time.Duration

func (d Duration) D() time.Duration { return time.Duration(d) }

func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(FormatDuration(time.Duration(d)))
}

func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("duration must be a string like \"36h\": %w", err)
	}
	v, err := ParseDuration(s)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

// ParseDuration extends time.ParseDuration with a "d" (day) unit, e.g. "7d" or "1d12h".
func ParseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return 0, errors.New("empty duration")
	}
	var days time.Duration
	if i := strings.Index(s, "d"); i > 0 {
		var n int
		if _, err := fmt.Sscanf(s[:i], "%d", &n); err != nil || n < 0 {
			return 0, fmt.Errorf("invalid duration %q", s)
		}
		days = time.Duration(n) * 24 * time.Hour
		s = s[i+1:]
		if s == "" {
			return days, nil
		}
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("invalid duration %q (examples: 36h, 30m, 1h30m, 7d)", s)
	}
	return days + d, nil
}

// FormatDuration renders compact strings: 36h, 1h30m, 5m, 45s.
func FormatDuration(d time.Duration) string {
	if d < 0 {
		return "-" + FormatDuration(-d)
	}
	d = d.Round(time.Second)
	h := int(d / time.Hour)
	m := int(d % time.Hour / time.Minute)
	s := int(d % time.Minute / time.Second)
	var b strings.Builder
	if h > 0 {
		fmt.Fprintf(&b, "%dh", h)
	}
	if m > 0 {
		fmt.Fprintf(&b, "%dm", m)
	}
	if s > 0 && h == 0 {
		fmt.Fprintf(&b, "%ds", s)
	}
	if b.Len() == 0 {
		return "0s"
	}
	return b.String()
}

// Reminder fires when the remaining session time drops to Before.
type Reminder struct {
	Before Duration `json:"before"`
	Style  Style    `json:"style"`
}

// Hooks are shell commands run on events. Empty means disabled.
type Hooks struct {
	SessionStart string `json:"session_start,omitempty"`
	Reminder     string `json:"reminder,omitempty"`
	Expired      string `json:"expired,omitempty"`
}

// AllowExtend: "auto" detects support, "on" always offers, "off" never offers.
type AllowExtend string

const (
	ExtendAuto AllowExtend = "auto"
	ExtendOn   AllowExtend = "on"
	ExtendOff  AllowExtend = "off"
)

type Config struct {
	// SessionLength is used only when NetBird does not report a session deadline.
	SessionLength  Duration    `json:"session_length"`
	Reminders      []Reminder  `json:"reminders"`
	Snooze         Duration    `json:"snooze"`
	AllowExtend    AllowExtend `json:"allow_extend"`
	NotifyOnStart  bool        `json:"notify_on_start"`
	NotifyOnExpiry bool        `json:"notify_on_expiry"`
	// MenuBarTime shows the time left next to the menu-bar icon at all times (macOS);
	// when false it appears only in the last hour.
	MenuBarTime  bool     `json:"menu_bar_time"`
	PollInterval Duration `json:"poll_interval"`
	// DaemonAddr overrides NetBird's daemon address (unix:///var/run/netbird.sock, npipe://netbird).
	DaemonAddr string `json:"daemon_addr,omitempty"`
	// NetbirdPath overrides the netbird CLI location (used for "Reconnect").
	NetbirdPath string `json:"netbird_path,omitempty"`
	Hooks       Hooks  `json:"hooks"`
}

// DefaultStyleFor picks an escalating style for a reminder lead time.
func DefaultStyleFor(before time.Duration) Style {
	switch {
	case before >= time.Hour:
		return StyleBanner
	case before >= 15*time.Minute:
		return StyleSound
	default:
		return StyleAlert
	}
}

func Default() Config {
	return Config{
		SessionLength: Duration(36 * time.Hour),
		Reminders: []Reminder{
			{Before: Duration(time.Hour), Style: StyleBanner},
			{Before: Duration(30 * time.Minute), Style: StyleSound},
			{Before: Duration(5 * time.Minute), Style: StyleAlert},
		},
		Snooze:         Duration(10 * time.Minute),
		AllowExtend:    ExtendAuto,
		NotifyOnStart:  true,
		NotifyOnExpiry: true,
		MenuBarTime:    true,
		PollInterval:   Duration(30 * time.Second),
	}
}

// Normalize fills defaults, sorts reminders (largest first) and drops duplicates.
func (c *Config) Normalize() {
	def := Default()
	if c.SessionLength <= 0 {
		c.SessionLength = def.SessionLength
	}
	if c.Snooze <= 0 {
		c.Snooze = def.Snooze
	}
	if c.PollInterval < Duration(5*time.Second) {
		c.PollInterval = def.PollInterval
	}
	switch c.AllowExtend {
	case ExtendAuto, ExtendOn, ExtendOff:
	default:
		c.AllowExtend = ExtendAuto
	}
	seen := map[Duration]bool{}
	out := c.Reminders[:0]
	for _, r := range c.Reminders {
		if r.Before <= 0 || seen[r.Before] {
			continue
		}
		if !r.Style.Valid() {
			r.Style = DefaultStyleFor(r.Before.D())
		}
		seen[r.Before] = true
		out = append(out, r)
	}
	c.Reminders = out
	sort.Slice(c.Reminders, func(i, j int) bool { return c.Reminders[i].Before > c.Reminders[j].Before })
}

// SetReminder adds or updates the reminder at lead time `before`.
func (c *Config) SetReminder(before time.Duration, style Style) {
	if !style.Valid() {
		style = DefaultStyleFor(before)
	}
	for i := range c.Reminders {
		if c.Reminders[i].Before.D() == before {
			c.Reminders[i].Style = style
			return
		}
	}
	c.Reminders = append(c.Reminders, Reminder{Before: Duration(before), Style: style})
	c.Normalize()
}

// RemoveReminder deletes the reminder at lead time `before`; reports whether one existed.
func (c *Config) RemoveReminder(before time.Duration) bool {
	for i := range c.Reminders {
		if c.Reminders[i].Before.D() == before {
			c.Reminders = append(c.Reminders[:i], c.Reminders[i+1:]...)
			return true
		}
	}
	return false
}

func (c *Config) HasReminder(before time.Duration) bool {
	for _, r := range c.Reminders {
		if r.Before.D() == before {
			return true
		}
	}
	return false
}

// Dir returns the per-user configuration directory, creating it if needed.
func Dir() (string, error) {
	if d := os.Getenv("NETBIRDWATCHER_CONFIG_DIR"); d != "" {
		return d, os.MkdirAll(d, 0o700)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	d := filepath.Join(base, "netbirdwatcher")
	return d, os.MkdirAll(d, 0o700)
}

// Path returns the config file location.
func Path() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "config.json"), nil
}

// Load reads the config file, creating it with defaults when missing.
// A malformed file returns defaults together with an error so the app keeps running.
func Load() (Config, error) {
	p, err := Path()
	if err != nil {
		return Default(), err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		c := Default()
		return c, Save(c)
	}
	if err != nil {
		return Default(), err
	}
	return Parse(b)
}

// Parse decodes config JSON on top of defaults.
func Parse(b []byte) (Config, error) {
	// Keys missing from the file keep their defaults. Reminders are decoded into a
	// fresh slice: encoding/json would otherwise reuse the default elements and leak
	// their fields (e.g. style) into entries that omit them.
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(b, &keys); err != nil {
		return Default(), fmt.Errorf("config: %w", err)
	}
	c := Default()
	c.Reminders = nil
	if err := json.Unmarshal(b, &c); err != nil {
		return Default(), fmt.Errorf("config: %w", err)
	}
	if _, ok := keys["reminders"]; !ok {
		c.Reminders = Default().Reminders
	}
	c.Normalize()
	return c, nil
}

// Save writes the config atomically.
func Save(c Config) error {
	p, err := Path()
	if err != nil {
		return err
	}
	c.Normalize()
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(p, append(b, '\n'), 0o600)
}

// WriteFileAtomic writes via a temp file + rename so readers never see partial content.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, perm); err != nil {
		return err
	}
	return os.Rename(name, path)
}
