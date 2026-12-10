//go:build !windows

package netbird

import (
	"context"
	"fmt"
	"net"
	"strings"
)

func dialer(addr string) (dialFunc, error) {
	var network, target string
	switch {
	case strings.HasPrefix(addr, "unix://"):
		network, target = "unix", strings.TrimPrefix(addr, "unix://")
	case strings.HasPrefix(addr, "tcp://"):
		network, target = "tcp", strings.TrimPrefix(addr, "tcp://")
	default:
		return nil, fmt.Errorf("unsupported daemon address %q (use unix:///path)", addr)
	}
	return func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, target)
	}, nil
}
