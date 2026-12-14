// Package notify shows OS-native notifications, alert dialogs and input prompts
// using only tools that ship with each OS (no extra runtime dependencies).
package notify

import (
	"context"
	"errors"
	"os/exec"
	"time"
)

// IconPath is an optional PNG used by notifications where the OS supports it (Linux).
var IconPath string

// AppName is shown as the notification source where supported.
const AppName = "NetbirdWatcher"

// Banner shows a non-blocking notification. sound plays an attention sound.
func Banner(title, body string, sound bool) error { return banner(title, body, sound) }

// Alert shows a dialog that stays until the user picks a button, and returns the
// index of the chosen button (or -1 when dismissed, timed out, or closed because
// ctx was cancelled). buttons[len-1] is the default/primary action. At most 3 buttons.
func Alert(ctx context.Context, title, body string, buttons []string) (int, error) {
	if len(buttons) == 0 {
		buttons = []string{"OK"}
	}
	if len(buttons) > 3 {
		return -1, errors.New("at most 3 buttons")
	}
	i, err := alert(ctx, title, body, buttons, false)
	if ctx.Err() != nil {
		return -1, nil // closed programmatically (e.g. the session was extended)
	}
	return i, err
}

// Info shows an informational dialog (no attention sound, information icon) and
// returns the chosen button index, or -1 when dismissed. buttons[len-1] is the default.
// At most 3 buttons.
func Info(title, body string, buttons []string) (int, error) {
	if len(buttons) == 0 {
		buttons = []string{"OK"}
	}
	if len(buttons) > 3 {
		return -1, errors.New("at most 3 buttons")
	}
	return alert(context.Background(), title, body, buttons, true)
}

// Prompt asks for a line of text. ok is false when the user cancels.
func Prompt(title, message, def string) (value string, ok bool, err error) {
	return prompt(title, message, def)
}

// PlaySound plays an attention sound (best effort).
func PlaySound() { playSound() }

// OpenURL opens a URL in the default browser.
func OpenURL(u string) error { return openURL(u) }

// OpenFile opens a file in the user's default (text) editor.
func OpenFile(path string) error { return openFile(path) }

// run executes a helper command with a timeout and returns its trimmed stdout.
func run(timeout time.Duration, name string, args ...string) (string, int, error) {
	return runCtx(context.Background(), timeout, name, args...)
}

// runCtx is run with a parent context: cancelling it kills the helper (closing its dialog).
func runCtx(parent context.Context, timeout time.Duration, name string, args ...string) (string, int, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	hideWindow(cmd)
	out, err := cmd.Output()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
		err = nil
	}
	return trim(string(out)), code, err
}

// start launches a helper without waiting (reaped in the background).
func start(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

func trim(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r' || s[len(s)-1] == ' ') {
		s = s[:len(s)-1]
	}
	return s
}

// alertTimeout bounds how long an alert dialog helper may stay open.
const alertTimeout = 24 * time.Hour
