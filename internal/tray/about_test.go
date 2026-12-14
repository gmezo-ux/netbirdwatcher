package tray

import (
	"strings"
	"testing"
)

func TestAboutText(t *testing.T) {
	got := aboutText("0.1.4")
	for _, want := range []string{"Version 0.1.4", "Author: gmezo-ux", "MIT License", projectURL} {
		if !strings.Contains(got, want) {
			t.Errorf("about text missing %q:\n%s", want, got)
		}
	}
}
