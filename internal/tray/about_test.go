package tray

import (
	"strings"
	"testing"
	"time"
)

func TestAboutText(t *testing.T) {
	got := aboutText("0.1.4")
	for _, want := range []string{"Version 0.1.4", "Author: gmezo-ux", "MIT License", projectURL} {
		if !strings.Contains(got, want) {
			t.Errorf("about text missing %q:\n%s", want, got)
		}
	}
}

func TestCompactLeft(t *testing.T) {
	for d, want := range map[time.Duration]string{
		29*time.Hour + 26*time.Minute:   "29h",
		10 * time.Hour:                  "10h",
		3*time.Hour + 20*time.Minute:    "3h 20m",
		time.Hour:                       "1h 00m",
		44*time.Minute + 10*time.Second: "45m",
		30 * time.Second:                "30s",
	} {
		if got := compactLeft(d); got != want {
			t.Errorf("compactLeft(%s) = %q, want %q", d, got, want)
		}
	}
}
