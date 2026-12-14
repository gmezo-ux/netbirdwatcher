//go:build !darwin && !windows

package notify

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"time"
)

func hideWindow(*exec.Cmd) {}

func has(name string) bool { _, err := exec.LookPath(name); return err == nil }

func banner(title, body string, sound bool) error {
	if sound {
		go playSound()
	}
	return notifySend(title, body, "normal")
}

func notifySend(title, body, urgency string) error {
	if !has("notify-send") {
		return errors.New("notify-send not found (install libnotify-bin / libnotify)")
	}
	args := []string{"-a", AppName, "-u", urgency}
	if IconPath != "" {
		args = append(args, "-i", IconPath)
	}
	args = append(args, "--", title, body)
	_, _, err := run(10*time.Second, "notify-send", args...)
	return err
}

func alert(ctx context.Context, title, body string, buttons []string, info bool) (int, error) {
	icon, single, kOne, kTwo, kThree := "dialog-warning", "--warning", "--sorry", "--warningyesno", "--warningyesnocancel"
	if info {
		icon, single, kOne, kTwo, kThree = "dialog-information", "--info", "--msgbox", "--yesno", "--yesnocancel"
	} else {
		go playSound()
	}
	primary := buttons[len(buttons)-1]
	switch {
	case has("zenity"):
		args := []string{"--question", "--title", title, "--text", body, "--icon-name=" + icon, "--no-wrap",
			"--ok-label", primary, "--cancel-label", buttons[0]}
		if len(buttons) == 3 {
			args = append(args, "--extra-button", buttons[1])
		}
		if len(buttons) == 1 {
			args = []string{single, "--title", title, "--text", body, "--ok-label", primary}
		}
		out, code, err := runCtx(ctx, alertTimeout, "zenity", args...)
		if err != nil {
			return -1, err
		}
		if code == 0 {
			return len(buttons) - 1, nil
		}
		if len(buttons) == 3 && out == buttons[1] {
			return 1, nil
		}
		return 0, nil
	case has("kdialog"):
		var args []string
		switch len(buttons) {
		case 1:
			args = []string{"--title", title, kOne, body}
		case 2:
			args = []string{"--title", title, kTwo, body, "--yes-label", buttons[1], "--no-label", buttons[0]}
		default:
			args = []string{"--title", title, kThree, body, "--yes-label", buttons[2], "--no-label", buttons[1], "--cancel-label", buttons[0]}
		}
		_, code, err := runCtx(ctx, alertTimeout, "kdialog", args...)
		if err != nil {
			return -1, err
		}
		switch {
		case len(buttons) == 1:
			return 0, nil
		case code == 0:
			return len(buttons) - 1, nil
		case code == 1 && len(buttons) == 3:
			return 1, nil
		}
		return 0, nil
	}
	// No dialog tool: a critical notification stays on screen on most desktops.
	if info {
		return -1, notifySend(title, body, "normal")
	}
	return -1, notifySend(title, body+"\n(Use the NetbirdWatcher tray menu to act.)", "critical")
}

func prompt(title, message, def string) (string, bool, error) {
	var out string
	var code int
	var err error
	switch {
	case has("zenity"):
		out, code, err = run(time.Hour, "zenity", "--entry", "--title", title, "--text", message, "--entry-text", def)
	case has("kdialog"):
		out, code, err = run(time.Hour, "kdialog", "--title", title, "--inputbox", message, def)
	default:
		return "", false, errors.New("no dialog tool found (install zenity or kdialog), or use the netbirdwatcher CLI")
	}
	if err != nil {
		return "", false, err
	}
	return out, code == 0, nil
}

func playSound() {
	switch {
	case has("canberra-gtk-play"):
		_ = start("canberra-gtk-play", "-i", "dialog-warning")
	case has("paplay"):
		for _, f := range []string{"/usr/share/sounds/freedesktop/stereo/dialog-warning.oga", "/usr/share/sounds/freedesktop/stereo/bell.oga"} {
			if _, err := os.Stat(f); err == nil {
				_ = start("paplay", f)
				return
			}
		}
	}
}

func openURL(u string) error     { return start("xdg-open", u) }
func openFile(path string) error { return start("xdg-open", path) }
