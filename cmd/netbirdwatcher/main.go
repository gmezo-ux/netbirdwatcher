// NetbirdWatcher: tray reminders before your NetBird VPN session expires.
package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"

	"github.com/gmezo-ux/netbirdwatcher/internal/app"
	"github.com/gmezo-ux/netbirdwatcher/internal/autostart"
	"github.com/gmezo-ux/netbirdwatcher/internal/config"
	"github.com/gmezo-ux/netbirdwatcher/internal/icons"
	"github.com/gmezo-ux/netbirdwatcher/internal/ipc"
	"github.com/gmezo-ux/netbirdwatcher/internal/notify"
	"github.com/gmezo-ux/netbirdwatcher/internal/tray"
)

// version is set at build time: -ldflags "-X main.version=1.2.3"
var version = "dev"

func main() {
	args := filterArgs(os.Args[1:])
	if len(args) > 0 {
		attachConsole() // Windows GUI builds: print CLI output to the calling terminal
		log.SetOutput(io.Discard)
		os.Exit(runCLI(args))
	}
	os.Exit(runApp(false))
}

// filterArgs drops arguments injected by the OS when launched from a GUI (old macOS -psn_*).
func filterArgs(in []string) []string {
	var out []string
	for _, a := range in {
		if strings.HasPrefix(a, "-psn_") {
			continue
		}
		out = append(out, a)
	}
	return out
}

func runApp(headless bool) int {
	// Long-running and mostly idle: trade a little CPU for a smaller heap.
	debug.SetGCPercent(25)
	logPath := setupLogging()
	log.Printf("netbirdwatcher %s starting (headless=%v)", version, headless)

	cfgPath, _ := config.Path()
	_, statErr := os.Stat(cfgPath)
	firstRun := os.IsNotExist(statErr)

	if p, err := writeIcon(); err == nil {
		notify.IconPath = p
	}

	e, err := app.New(version)
	if err != nil {
		log.Printf("fatal: %v", err)
		fmt.Fprintln(os.Stderr, "netbirdwatcher:", err)
		return 1
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var quitFn func()
	stopIPC, err := ipc.Serve(e, func() {
		if quitFn != nil {
			quitFn()
		}
	})
	if err == ipc.ErrAlreadyRunning {
		log.Printf("another instance is running; exiting")
		if !headless {
			notify.Banner("NetbirdWatcher is already running", "Look for the bird in your menu bar / system tray.", false)
		} else {
			fmt.Fprintln(os.Stderr, "netbirdwatcher is already running")
		}
		return 0
	}
	if err != nil {
		log.Printf("control socket unavailable (CLI control disabled): %v", err)
		stopIPC = func() {}
	}
	defer stopIPC()

	// Checked on every start, not just the first: upgrades can delete the registration.
	// Dev builds only register on first run, so a local test build doesn't claim the login slot.
	if !headless && looksInstalled() && (firstRun || isRelease(version)) {
		if restored, err := autostart.Ensure(); err != nil {
			log.Printf("enabling launch at login: %v", err)
		} else if restored && !firstRun {
			log.Printf("launch at login was missing; re-registered")
		}
	}
	if firstRun && !headless && looksInstalled() {
		notify.Banner("NetbirdWatcher is watching", "You'll be reminded before your NetBird session expires. Click the bird icon to change settings.", false)
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)

	if headless {
		quitFn = cancel
		go e.Run(ctx)
		select {
		case <-sig:
		case <-ctx.Done():
		}
		e.CloseAlerts()
		log.Printf("exiting")
		return 0
	}

	tray.Run(e, logPath, func(quit func()) {
		quitFn = quit
		go e.Run(ctx)
		go func() { <-sig; quit() }()
	}, func() {
		cancel()
		e.CloseAlerts()
	})
	return 0
}

// isRelease reports a plain X.Y.Z version; `git describe` builds (0.1.2-3-gabc) and "dev" are not.
func isRelease(v string) bool {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return false
	}
	for _, p := range parts {
		if p == "" || strings.Trim(p, "0123456789") != "" {
			return false
		}
	}
	return true
}

// looksInstalled avoids registering throwaway builds (go run, temp dirs) as login items.
func looksInstalled() bool {
	exe, err := autostart.Executable()
	if err != nil {
		return false
	}
	tmp := os.TempDir()
	return !strings.Contains(exe, "go-build") && !strings.HasPrefix(exe, tmp)
}

func setupLogging() string {
	base, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	dir := filepath.Join(base, "netbirdwatcher")
	os.MkdirAll(dir, 0o700)
	path := filepath.Join(dir, "netbirdwatcher.log")
	if fi, err := os.Stat(path); err == nil && fi.Size() > 1<<20 {
		os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return ""
	}
	log.SetOutput(f)
	log.SetFlags(log.LstdFlags)
	return path
}

func writeIcon() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	p := filepath.Join(base, "netbirdwatcher", "netbirdwatcher.png")
	os.MkdirAll(filepath.Dir(p), 0o700)
	return p, os.WriteFile(p, icons.PNG(), 0o644)
}
