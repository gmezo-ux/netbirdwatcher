//go:build !darwin && !windows

package autostart

import (
	"os"
	"path/filepath"
	"strings"
)

func desktopPath() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "autostart", "netbirdwatcher.desktop")
}

// AppImages run from a temporary mount; register the AppImage file itself.
func target(exe string) string {
	if ai := os.Getenv("APPIMAGE"); ai != "" {
		return ai
	}
	return exe
}

func quote(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", "$", `\$`)
	return `"` + r.Replace(s) + `"`
}

func enable(exe string) error {
	entry := "[Desktop Entry]\nType=Application\nName=NetbirdWatcher\nComment=NetBird session expiry reminders\n" +
		"Exec=" + quote(target(exe)) + "\nIcon=netbirdwatcher\nTerminal=false\nX-GNOME-Autostart-enabled=true\n"
	if err := os.MkdirAll(filepath.Dir(desktopPath()), 0o755); err != nil {
		return err
	}
	return os.WriteFile(desktopPath(), []byte(entry), 0o644)
}

func disable() error {
	err := os.Remove(desktopPath())
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func enabled() bool {
	_, err := os.Stat(desktopPath())
	return err == nil
}
