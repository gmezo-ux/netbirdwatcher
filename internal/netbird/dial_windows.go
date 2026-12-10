//go:build windows

package netbird

import (
	"context"
	"fmt"
	"net"
	"strings"

	"github.com/Microsoft/go-winio"
)

// The NetBird service creates its control pipe in the ProtectedPrefix\Administrators
// namespace, where only admins/LocalSystem can create pipes. We only connect there
// by default: a plain-named pipe could be squatted by any local process, which could
// then hand us a phishing "login" URL. An explicit full pipe path in the config is honoured.
const protectedPrefix = `ProtectedPrefix\Administrators\`

func dialer(addr string) (dialFunc, error) {
	switch {
	case strings.HasPrefix(addr, "npipe://"):
		name := strings.TrimPrefix(addr, "npipe://")
		path := name
		if !strings.HasPrefix(name, `\\`) {
			path = `\\.\pipe\` + protectedPrefix + name
		}
		return func(ctx context.Context) (net.Conn, error) { return winio.DialPipeContext(ctx, path) }, nil
	case strings.HasPrefix(addr, "tcp://"):
		target := strings.TrimPrefix(addr, "tcp://")
		return func(ctx context.Context) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", target)
		}, nil
	}
	return nil, fmt.Errorf("unsupported daemon address %q (use npipe://netbird)", addr)
}
