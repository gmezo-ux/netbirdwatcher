// Package autostart registers NetbirdWatcher to start at user login.
package autostart

import (
	"os"
	"path/filepath"
)

// Executable returns the path to register (symlinks resolved).
func Executable() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return p, nil
}

// optOutPath marks that the user turned launch-at-login off. The registration itself
// can't carry that intent: package managers delete it on upgrade (Homebrew's
// `uninstall launchctl:` runs during `brew upgrade` too), so "missing" alone is ambiguous.
func optOutPath() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "netbirdwatcher", "autostart-disabled"), nil
}

func optedOut() bool {
	p, err := optOutPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

// Enable registers the current executable to run at login.
func Enable() error {
	exe, err := Executable()
	if err != nil {
		return err
	}
	if err := enable(exe); err != nil {
		return err
	}
	if p, err := optOutPath(); err == nil {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// Disable removes the login registration and remembers the user's choice.
func Disable() error {
	if err := disable(); err != nil {
		return err
	}
	p, err := optOutPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, nil, 0o600)
}

// Ensure restores a missing login registration unless the user opted out.
// It reports whether it registered.
func Ensure() (bool, error) {
	if optedOut() || enabled() {
		return false, nil
	}
	return true, Enable()
}

// Enabled reports whether a login registration exists.
func Enabled() bool { return enabled() }
