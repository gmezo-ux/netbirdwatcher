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

// Enable registers the current executable to run at login.
func Enable() error {
	exe, err := Executable()
	if err != nil {
		return err
	}
	return enable(exe)
}

// Disable removes the login registration.
func Disable() error { return disable() }

// Enabled reports whether a login registration exists.
func Enabled() bool { return enabled() }
