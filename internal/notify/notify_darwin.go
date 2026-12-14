package notify

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func hideWindow(*exec.Cmd) {}

// All user text is passed as argv to osascript, never interpolated into the script.

func banner(title, body string, sound bool) error {
	script := []string{"on run argv", "display notification (item 2 of argv) with title (item 1 of argv)", "end run"}
	if sound {
		script[1] += ` sound name "Glass"`
	}
	return osascript(10*time.Second, script, title, body)
}

func alert(ctx context.Context, title, body string, buttons []string, info bool) (int, error) {
	// argv: title, body, icon file ("" = built-in icon), buttons...
	icon := "with icon caution"
	if info {
		icon = "with icon note"
	} else {
		go playSound()
	}
	script := []string{
		"on run argv",
		"set btns to items 4 thru -1 of argv",
		"activate",
		"if item 3 of argv is \"\" then",
		"set r to display dialog (item 2 of argv) with title (item 1 of argv) buttons btns default button (last item of btns) " + icon + " giving up after 86000",
		"else",
		"set r to display dialog (item 2 of argv) with title (item 1 of argv) buttons btns default button (last item of btns) with icon (POSIX file (item 3 of argv)) giving up after 86000",
		"end if",
		"if gave up of r then return \"\"",
		"return button returned of r",
		"end run",
	}
	iconFile := ""
	if info {
		iconFile = bundleIcon()
	}
	out, code, err := runOsaCtx(ctx, alertTimeout, script, append([]string{title, body, iconFile}, buttons...)...)
	if err != nil || code != 0 {
		return -1, err
	}
	for i, b := range buttons {
		if b == out {
			return i, nil
		}
	}
	return -1, nil
}

func prompt(title, message, def string) (string, bool, error) {
	script := []string{
		"on run argv",
		"activate",
		"set r to display dialog (item 2 of argv) with title (item 1 of argv) default answer (item 3 of argv) buttons {\"Cancel\", \"OK\"} default button \"OK\"",
		"return text returned of r",
		"end run",
	}
	out, code, err := runOsa(time.Hour, script, title, message, def)
	if err != nil {
		return "", false, err
	}
	if code != 0 { // user pressed Cancel (error -128)
		return "", false, nil
	}
	return out, true, nil
}

func playSound() { _ = start("afplay", "/System/Library/Sounds/Sosumi.aiff") }

func openURL(u string) error     { return exec.Command("open", u).Run() }
func openFile(path string) error { return exec.Command("open", "-t", path).Run() }

func osascript(timeout time.Duration, script []string, args ...string) error {
	_, _, err := runOsa(timeout, script, args...)
	return err
}

func runOsa(timeout time.Duration, script []string, args ...string) (string, int, error) {
	return runOsaCtx(context.Background(), timeout, script, args...)
}

func runOsaCtx(ctx context.Context, timeout time.Duration, script []string, args ...string) (string, int, error) {
	a := make([]string, 0, len(script)*2+len(args))
	for _, l := range script {
		a = append(a, "-e", l)
	}
	a = append(a, args...)
	out, code, err := runCtx(ctx, timeout, "osascript", a...)
	return strings.TrimSpace(out), code, err
}

// bundleIcon returns the app's .icns when running from NetbirdWatcher.app, else "".
func bundleIcon() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	p := filepath.Join(filepath.Dir(exe), "..", "Resources", "NetbirdWatcher.icns")
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return filepath.Clean(p)
}
