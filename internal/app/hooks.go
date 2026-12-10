package app

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/gmezo-ux/netbirdwatcher/internal/scheduler"
)

func hookEnv(ev scheduler.Event) []string {
	env := []string{
		"NBW_EVENT=" + string(ev.Kind),
		fmt.Sprintf("NBW_REMAINING_SEC=%d", int64(ev.Remaining/time.Second)),
		"NBW_SOURCE=" + string(ev.Source),
	}
	if !ev.ExpiresAt.IsZero() {
		env = append(env, "NBW_EXPIRES_AT="+ev.ExpiresAt.UTC().Format(time.RFC3339))
	}
	if ev.Threshold > 0 {
		env = append(env, fmt.Sprintf("NBW_THRESHOLD_SEC=%d", int64(ev.Threshold/time.Second)))
	}
	if ev.Extended {
		env = append(env, "NBW_EXTENDED=1")
	}
	return env
}

// runHook runs a user-configured shell command in the background with a timeout.
func runHook(command string, env []string) {
	if strings.TrimSpace(command) == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		var cmd *exec.Cmd
		if runtime.GOOS == "windows" {
			cmd = exec.CommandContext(ctx, "cmd", "/C", command)
		} else {
			cmd = exec.CommandContext(ctx, "/bin/sh", "-c", command)
		}
		cmd.Env = append(os.Environ(), env...)
		hideWindow(cmd)
		out, err := cmd.CombinedOutput()
		if err != nil {
			log.Printf("hook %q failed: %v: %s", command, err, lastLine(string(out)))
		}
	}()
}

func runCmd(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	hideWindow(cmd)
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	return buf.String(), err
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}
