package config

import (
	"testing"
	"time"
)

func TestParseDuration(t *testing.T) {
	cases := map[string]time.Duration{"36h": 36 * time.Hour, "7d": 7 * 24 * time.Hour, "1d12h": 36 * time.Hour, "90m": 90 * time.Minute, " 5M ": 5 * time.Minute}
	for in, want := range cases {
		got, err := ParseDuration(in)
		if err != nil || got != want {
			t.Errorf("ParseDuration(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "x", "d", "-1d", "5"} {
		if _, err := ParseDuration(bad); err == nil {
			t.Errorf("ParseDuration(%q) should fail", bad)
		}
	}
}

func TestFormatDuration(t *testing.T) {
	cases := map[time.Duration]string{36 * time.Hour: "36h", 90 * time.Minute: "1h30m", 5 * time.Minute: "5m", 45 * time.Second: "45s", 0: "0s"}
	for in, want := range cases {
		if got := FormatDuration(in); got != want {
			t.Errorf("FormatDuration(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestParseKeepsDefaultsForMissingKeys(t *testing.T) {
	c, err := Parse([]byte(`{"session_length":"24h"}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.SessionLength.D() != 24*time.Hour || len(c.Reminders) != 3 || !c.NotifyOnExpiry {
		t.Fatalf("got %+v", c)
	}
}

func TestParseExplicitEmptyReminders(t *testing.T) {
	c, err := Parse([]byte(`{"reminders":[]}`))
	if err != nil || len(c.Reminders) != 0 {
		t.Fatalf("got %+v, %v", c.Reminders, err)
	}
}

func TestNormalizeSortsDedupesAndFillsStyles(t *testing.T) {
	c, err := Parse([]byte(`{"reminders":[{"before":"5m"},{"before":"2h","style":"bogus"},{"before":"5m","style":"banner"},{"before":"0s"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Reminders) != 2 || c.Reminders[0].Before.D() != 2*time.Hour || c.Reminders[0].Style != StyleBanner || c.Reminders[1].Style != StyleAlert {
		t.Fatalf("got %+v", c.Reminders)
	}
}

func TestMalformedReturnsDefaultsAndError(t *testing.T) {
	c, err := Parse([]byte(`{"session_length": 36}`))
	if err == nil || c.SessionLength.D() != 36*time.Hour {
		t.Fatalf("got %+v, %v", c, err)
	}
}

func TestMenuBarTimeDefaultsOn(t *testing.T) {
	c, err := Parse([]byte(`{"session_length":"36h"}`)) // config written before the setting existed
	if err != nil || !c.MenuBarTime {
		t.Fatalf("missing key: MenuBarTime=%v err=%v, want true", c.MenuBarTime, err)
	}
	c, err = Parse([]byte(`{"menu_bar_time":false}`))
	if err != nil || c.MenuBarTime {
		t.Fatalf("explicit false: MenuBarTime=%v err=%v", c.MenuBarTime, err)
	}
}
