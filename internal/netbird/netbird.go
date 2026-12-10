// Package netbird talks to the local NetBird daemon over its gRPC control socket.
package netbird

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// DefaultDaemonAddr matches the NetBird CLI default for this OS.
func DefaultDaemonAddr() string {
	if runtime.GOOS == "windows" {
		return "npipe://netbird"
	}
	return "unix:///var/run/netbird.sock"
}

// Status is a snapshot of the daemon.
type Status struct {
	Reachable     bool
	Status        string    // Connected, Connecting, Idle, NeedsLogin, SessionExpired, LoginFailed
	ExpiresAt     time.Time // zero when NetBird does not report a session deadline
	DaemonVersion string
	Profile       string
	ManagementURL string
	Err           error
}

// Key identifies the session owner, so per-profile state does not mix.
func (s Status) Key() string {
	p := s.Profile
	if p == "" {
		p = "default"
	}
	return p + "|" + s.ManagementURL
}

// Client is safe for concurrent use; every call opens a short-lived connection,
// so a restarted daemon is picked up without any reconnection logic.
type Client struct {
	Addr string
}

func New(addr string) *Client {
	if addr == "" {
		addr = DefaultDaemonAddr()
	}
	return &Client{Addr: addr}
}

func (c *Client) rpc() (*rpcClient, error) {
	dial, err := dialer(c.Addr)
	if err != nil {
		return nil, err
	}
	return newRPC(dial), nil
}

// Status queries the daemon. It never returns an error: failures yield Reachable=false and Err set.
func (c *Client) Status(ctx context.Context) Status {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	r, err := c.rpc()
	if err != nil {
		return Status{Err: err}
	}
	defer r.close()

	b, err := r.call(ctx, "Status", nil)
	if err != nil {
		return Status{Err: friendlyErr(err)}
	}
	resp, err := decodeStatusResponse(b)
	if err != nil {
		return Status{Err: fmt.Errorf("decoding NetBird status: %w", err)}
	}
	st := Status{
		Reachable:     true,
		Status:        resp.Status,
		DaemonVersion: resp.DaemonVersion,
		ExpiresAt:     resp.SessionExpiresAt,
		ManagementURL: resp.ManagementURL,
	}
	if b, err := r.call(ctx, "GetActiveProfile", nil); err == nil {
		st.Profile, _, _ = decodeActiveProfile(b)
	}
	return st
}

// ErrExtendUnsupported means the daemon or the management server will not extend sessions.
var ErrExtendUnsupported = errors.New("session extension is not available for this NetBird account")

// Extend runs NetBird's SSO session-extension flow. openURL is called with the
// verification URL (the user must complete SSO in the browser). It blocks until
// the flow completes, fails, or ctx ends, and returns the new deadline.
func (c *Client) Extend(ctx context.Context, hint string, openURL func(string) error) (time.Time, error) {
	r, err := c.rpc()
	if err != nil {
		return time.Time{}, err
	}
	defer r.close()

	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	b, err := r.call(reqCtx, "RequestExtendAuthSession", encodeExtendRequest(hint, true))
	cancel()
	if err != nil {
		return time.Time{}, classifyExtendErr(err)
	}
	resp, err := decodeExtendResponse(b)
	if err != nil {
		return time.Time{}, err
	}
	u := resp.VerificationURIComplete
	if u == "" {
		u = resp.VerificationURI
	}
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		return time.Time{}, fmt.Errorf("NetBird returned an unexpected login URL %q", u)
	}
	if err := openURL(u); err != nil {
		return time.Time{}, fmt.Errorf("could not open browser for %s: %w", u, err)
	}

	waitFor := time.Duration(resp.ExpiresIn) * time.Second
	if waitFor <= 0 || waitFor > 15*time.Minute {
		waitFor = 15 * time.Minute
	}
	waitCtx, cancel := context.WithTimeout(ctx, waitFor+30*time.Second)
	defer cancel()
	b, err = r.call(waitCtx, "WaitExtendAuthSession", encodeWaitExtendRequest(resp.DeviceCode, resp.UserCode))
	if err != nil {
		return time.Time{}, classifyExtendErr(err)
	}
	deadline, err := decodeWaitExtendResponse(b)
	if err != nil {
		return time.Time{}, err
	}
	if deadline.IsZero() {
		// Per the NetBird API: unset when the peer is not eligible for extension.
		return time.Time{}, ErrExtendUnsupported
	}
	return deadline, nil
}

func classifyExtendErr(err error) error {
	switch rpcCode(err) {
	case codeUnimplemented, codePermissionDenied:
		return fmt.Errorf("%w (%s)", ErrExtendUnsupported, rpcMessage(err))
	case codeCanceled:
		return errors.New("session extension was cancelled")
	case codeDeadlineExceeded:
		return errors.New("session extension timed out waiting for the browser sign-in")
	}
	return friendlyErr(err)
}

func rpcMessage(err error) string {
	var re *rpcError
	if errors.As(err, &re) {
		return re.Message
	}
	return err.Error()
}

func friendlyErr(err error) error {
	if rpcCode(err) == codeUnavailable {
		return errors.New("NetBird daemon is not reachable (is the NetBird service running?)")
	}
	return errors.New(rpcMessage(err))
}

// FindCLI locates the netbird executable. Login items get a minimal PATH, so
// well-known install locations are checked too.
func FindCLI(override string) (string, error) {
	if override != "" {
		return override, nil
	}
	if p, err := exec.LookPath("netbird"); err == nil {
		return p, nil
	}
	var candidates []string
	switch runtime.GOOS {
	case "darwin":
		candidates = []string{"/usr/local/bin/netbird", "/opt/homebrew/bin/netbird", "/Applications/NetBird.app/Contents/MacOS/netbird"}
	case "windows":
		pf := os.Getenv("ProgramFiles")
		if pf == "" {
			pf = `C:\Program Files`
		}
		candidates = []string{filepath.Join(pf, "NetBird", "netbird.exe")}
	default:
		candidates = []string{"/usr/bin/netbird", "/usr/local/bin/netbird", "/opt/netbird/netbird", "/snap/bin/netbird"}
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c, nil
		}
	}
	return "", errors.New("netbird CLI not found; set \"netbird_path\" in the config")
}
