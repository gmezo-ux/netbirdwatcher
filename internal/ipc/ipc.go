// Package ipc lets the CLI control a running NetbirdWatcher over a per-user
// local socket (AF_UNIX on all OSes, including Windows 10+). The socket also
// acts as the single-instance lock.
package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/gmezo-ux/netbirdwatcher/internal/app"
	"github.com/gmezo-ux/netbirdwatcher/internal/config"
)

// SocketPath returns the control socket location (short enough for sun_path limits).
func SocketPath() (string, error) {
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" {
		return filepath.Join(d, "netbirdwatcher.sock"), nil
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "netbirdwatcher")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(dir, "ctl.sock"), nil
}

// ErrAlreadyRunning is returned by Listen when another instance owns the socket.
var ErrAlreadyRunning = errors.New("netbirdwatcher is already running")

// Serve starts the control server. Call the returned func to stop it.
func Serve(e *app.Engine, quit func()) (stop func(), err error) {
	path, err := SocketPath()
	if err != nil {
		return nil, err
	}
	if c, err := net.DialTimeout("unix", path, time.Second); err == nil {
		c.Close()
		return nil, ErrAlreadyRunning
	}
	_ = os.Remove(path) // stale socket from a crash
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(path, 0o600)

	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, v any, err error) {
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		if v == nil {
			v = map[string]bool{"ok": true}
		}
		json.NewEncoder(w).Encode(v)
	}
	post := func(path string, fn func(r *http.Request) (any, error)) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			v, err := fn(r)
			reply(w, v, err)
		})
	}
	mux.HandleFunc("GET /v1/status", func(w http.ResponseWriter, r *http.Request) {
		e.Poke()
		time.Sleep(300 * time.Millisecond) // let the poll land so the CLI sees fresh data
		reply(w, e.Snapshot(), nil)
	})
	post("/v1/extend", func(*http.Request) (any, error) { return nil, e.Extend() })
	post("/v1/reconnect", func(*http.Request) (any, error) { return nil, e.Reconnect() })
	post("/v1/snooze", func(r *http.Request) (any, error) {
		d, err := config.ParseDuration(r.URL.Query().Get("for"))
		if err != nil {
			return nil, err
		}
		return nil, e.Snooze(d)
	})
	post("/v1/reset", func(r *http.Request) (any, error) {
		at := time.Now()
		if s := r.URL.Query().Get("at"); s != "" {
			t, err := time.Parse(time.RFC3339, s)
			if err != nil {
				return nil, err
			}
			at = t
		}
		return nil, e.ResetEstimate(at)
	})
	post("/v1/test", func(r *http.Request) (any, error) {
		s := config.Style(r.URL.Query().Get("style"))
		if s == "expired" {
			e.TestExpired()
			return nil, nil
		}
		if !s.Valid() {
			return nil, fmt.Errorf("style must be banner, sound, alert or expired")
		}
		e.TestReminder(s)
		return nil, nil
	})
	post("/v1/reload", func(*http.Request) (any, error) { e.Poke(); return nil, nil })
	post("/v1/quit", func(*http.Request) (any, error) { go quit(); return nil, nil })

	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go srv.Serve(ln)
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		srv.Shutdown(ctx)
		os.Remove(path)
	}, nil
}

// Client talks to a running instance.
type Client struct{ http *http.Client }

// Dial returns a client, or an error when no instance is running.
func Dial() (*Client, error) {
	path, err := SocketPath()
	if err != nil {
		return nil, err
	}
	c, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		return nil, errors.New("netbirdwatcher is not running")
	}
	c.Close()
	return &Client{http: &http.Client{
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", path)
		}},
	}}, nil
}

func (c *Client) do(method, path string, q url.Values, out any) error {
	u := "http://netbirdwatcher" + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, _ := http.NewRequest(method, u, nil)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		var e struct{ Error string }
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return errors.New(e.Error)
		}
		return fmt.Errorf("netbirdwatcher: %s", resp.Status)
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

func (c *Client) Status() (app.Snapshot, error) {
	var s app.Snapshot
	return s, c.do("GET", "/v1/status", nil, &s)
}

func (c *Client) Post(path string, q url.Values) error { return c.do("POST", path, q, nil) }
