//go:build darwin || linux

package autostart

import "testing"

func TestEnsureRespectsOptOut(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home+"/.config")

	// Fresh install: Ensure registers.
	if restored, err := Ensure(); err != nil || !restored || !Enabled() {
		t.Fatalf("fresh Ensure: restored=%v err=%v enabled=%v", restored, err, Enabled())
	}
	// Already registered: no-op.
	if restored, err := Ensure(); err != nil || restored {
		t.Fatalf("second Ensure: restored=%v err=%v", restored, err)
	}
	// Registration deleted behind our back (e.g. brew upgrade): Ensure restores it.
	if err := disable(); err != nil {
		t.Fatal(err)
	}
	if restored, err := Ensure(); err != nil || !restored || !Enabled() {
		t.Fatalf("after external delete: restored=%v err=%v enabled=%v", restored, err, Enabled())
	}
	// User turned it off: Ensure must leave it off.
	if err := Disable(); err != nil {
		t.Fatal(err)
	}
	if restored, err := Ensure(); err != nil || restored || Enabled() {
		t.Fatalf("after opt-out: restored=%v err=%v enabled=%v", restored, err, Enabled())
	}
	// User turned it back on: opt-out cleared.
	if err := Enable(); err != nil {
		t.Fatal(err)
	}
	if optedOut() || !Enabled() {
		t.Fatalf("after re-enable: optedOut=%v enabled=%v", optedOut(), Enabled())
	}
}
