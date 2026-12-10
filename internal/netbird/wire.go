package netbird

// A minimal gRPC unary client over cleartext HTTP/2 (stdlib only), plus
// hand-written protobuf codecs for the four NetBird daemon messages we use.
// This replaces google.golang.org/grpc and the full generated NetBird proto
// package, roughly halving the binary size. wire_test.go cross-checks these
// codecs against NetBird's official generated types.

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

const servicePath = "/daemon.DaemonService/"

// gRPC status codes we care about.
const (
	codeOK               = 0
	codeCanceled         = 1
	codeInvalidArgument  = 3
	codeDeadlineExceeded = 4
	codePermissionDenied = 7
	codeUnimplemented    = 12
	codeInternal         = 13
	codeUnavailable      = 14
)

// rpcError is a non-OK gRPC status.
type rpcError struct {
	Code    int
	Message string
}

func (e *rpcError) Error() string { return fmt.Sprintf("rpc error %d: %s", e.Code, e.Message) }

func rpcCode(err error) int {
	var re *rpcError
	if errors.As(err, &re) {
		return re.Code
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return codeDeadlineExceeded
	}
	if errors.Is(err, context.Canceled) {
		return codeCanceled
	}
	return codeUnavailable
}

type dialFunc func(ctx context.Context) (net.Conn, error)

type rpcClient struct {
	hc *http.Client
	tr *http.Transport
}

func newRPC(dial dialFunc) *rpcClient {
	tr := &http.Transport{
		DialContext:       func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx) },
		Protocols:         new(http.Protocols),
		DisableKeepAlives: false,
		MaxIdleConns:      1,
		IdleConnTimeout:   5 * time.Second,
	}
	tr.Protocols.SetUnencryptedHTTP2(true)
	return &rpcClient{hc: &http.Client{Transport: tr}, tr: tr}
}

func (c *rpcClient) close() { c.tr.CloseIdleConnections() }

// call performs one unary RPC: req and resp are serialized protobuf messages.
func (c *rpcClient) call(ctx context.Context, method string, req []byte) ([]byte, error) {
	frame := make([]byte, 5+len(req))
	binary.BigEndian.PutUint32(frame[1:5], uint32(len(req)))
	copy(frame[5:], req)

	u := &url.URL{Scheme: "http", Host: "netbird-daemon", Path: servicePath + method}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(frame))
	if err != nil {
		return nil, err
	}
	hr.Header.Set("Content-Type", "application/grpc")
	hr.Header.Set("TE", "trailers")
	if dl, ok := ctx.Deadline(); ok {
		if ms := time.Until(dl).Milliseconds(); ms > 0 {
			hr.Header.Set("Grpc-Timeout", strconv.FormatInt(ms, 10)+"m")
		}
	}
	resp, err := c.hc.Do(hr)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &rpcError{Code: codeUnavailable, Message: err.Error()}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &rpcError{Code: codeUnavailable, Message: err.Error()}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &rpcError{Code: codeUnavailable, Message: "HTTP " + resp.Status}
	}
	// Trailers-only responses carry grpc-status in the headers.
	st := resp.Trailer.Get("Grpc-Status")
	msg := resp.Trailer.Get("Grpc-Message")
	if st == "" {
		st, msg = resp.Header.Get("Grpc-Status"), resp.Header.Get("Grpc-Message")
	}
	if st != "" && st != "0" {
		code, _ := strconv.Atoi(st)
		m, _ := url.PathUnescape(msg)
		return nil, &rpcError{Code: code, Message: m}
	}
	if len(body) < 5 {
		if st == "0" {
			return nil, nil // empty message
		}
		return nil, &rpcError{Code: codeInternal, Message: "short gRPC response"}
	}
	if body[0] != 0 {
		return nil, &rpcError{Code: codeInternal, Message: "compressed gRPC responses are not supported"}
	}
	n := binary.BigEndian.Uint32(body[1:5])
	if int(n) > len(body)-5 {
		return nil, &rpcError{Code: codeInternal, Message: "truncated gRPC response"}
	}
	return body[5 : 5+n], nil
}

// --- protobuf codecs (field numbers from NetBird client/proto/daemon.proto) ---

// forEachField walks the top-level fields of a message.
func forEachField(b []byte, fn func(num protowire.Number, typ protowire.Type, v []byte, u uint64) error) error {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return protowire.ParseError(n)
		}
		b = b[n:]
		var v []byte
		var u uint64
		switch typ {
		case protowire.VarintType:
			u, n = protowire.ConsumeVarint(b)
		case protowire.BytesType:
			v, n = protowire.ConsumeBytes(b)
		default:
			n = protowire.ConsumeFieldValue(num, typ, b)
		}
		if n < 0 {
			return protowire.ParseError(n)
		}
		b = b[n:]
		if err := fn(num, typ, v, u); err != nil {
			return err
		}
	}
	return nil
}

// decodeTimestamp parses google.protobuf.Timestamp {1: seconds, 2: nanos}.
func decodeTimestamp(b []byte) (time.Time, error) {
	var sec, nanos int64
	err := forEachField(b, func(num protowire.Number, typ protowire.Type, _ []byte, u uint64) error {
		if typ != protowire.VarintType {
			return nil
		}
		switch num {
		case 1:
			sec = int64(u)
		case 2:
			nanos = int64(int32(u))
		}
		return nil
	})
	if err != nil || sec <= 0 {
		return time.Time{}, err
	}
	return time.Unix(sec, nanos).UTC(), nil
}

type statusResponse struct {
	Status           string
	DaemonVersion    string
	SessionExpiresAt time.Time
	ManagementURL    string
}

// StatusResponse: 1 status, 2 fullStatus{1 managementState{1 URL}}, 3 daemonVersion, 4 sessionExpiresAt.
func decodeStatusResponse(b []byte) (statusResponse, error) {
	var r statusResponse
	err := forEachField(b, func(num protowire.Number, typ protowire.Type, v []byte, _ uint64) error {
		if typ != protowire.BytesType {
			return nil
		}
		var err error
		switch num {
		case 1:
			r.Status = string(v)
		case 2:
			err = forEachField(v, func(n protowire.Number, t protowire.Type, mv []byte, _ uint64) error {
				if n == 1 && t == protowire.BytesType {
					return forEachField(mv, func(n protowire.Number, t protowire.Type, uv []byte, _ uint64) error {
						if n == 1 && t == protowire.BytesType {
							r.ManagementURL = string(uv)
						}
						return nil
					})
				}
				return nil
			})
		case 3:
			r.DaemonVersion = string(v)
		case 4:
			r.SessionExpiresAt, err = decodeTimestamp(v)
		}
		return err
	})
	return r, err
}

// GetActiveProfileResponse: 1 profileName, 2 username.
func decodeActiveProfile(b []byte) (profile, user string, err error) {
	err = forEachField(b, func(num protowire.Number, typ protowire.Type, v []byte, _ uint64) error {
		if typ == protowire.BytesType {
			switch num {
			case 1:
				profile = string(v)
			case 2:
				user = string(v)
			}
		}
		return nil
	})
	return
}

// RequestExtendAuthSessionRequest: 1 optional hint, 2 hasGraphicalSession.
func encodeExtendRequest(hint string, graphical bool) []byte {
	var b []byte
	if hint != "" {
		b = protowire.AppendTag(b, 1, protowire.BytesType)
		b = protowire.AppendString(b, hint)
	}
	if graphical {
		b = protowire.AppendTag(b, 2, protowire.VarintType)
		b = protowire.AppendVarint(b, 1)
	}
	return b
}

type extendResponse struct {
	VerificationURI         string
	VerificationURIComplete string
	UserCode                string
	DeviceCode              string
	ExpiresIn               int64
}

// RequestExtendAuthSessionResponse: 1 verificationURI, 2 verificationURIComplete, 3 userCode, 4 deviceCode, 5 expiresIn.
func decodeExtendResponse(b []byte) (extendResponse, error) {
	var r extendResponse
	err := forEachField(b, func(num protowire.Number, typ protowire.Type, v []byte, u uint64) error {
		switch {
		case num == 1 && typ == protowire.BytesType:
			r.VerificationURI = string(v)
		case num == 2 && typ == protowire.BytesType:
			r.VerificationURIComplete = string(v)
		case num == 3 && typ == protowire.BytesType:
			r.UserCode = string(v)
		case num == 4 && typ == protowire.BytesType:
			r.DeviceCode = string(v)
		case num == 5 && typ == protowire.VarintType:
			r.ExpiresIn = int64(u)
		}
		return nil
	})
	return r, err
}

// WaitExtendAuthSessionRequest: 1 deviceCode, 2 userCode.
func encodeWaitExtendRequest(deviceCode, userCode string) []byte {
	var b []byte
	if deviceCode != "" {
		b = protowire.AppendTag(b, 1, protowire.BytesType)
		b = protowire.AppendString(b, deviceCode)
	}
	if userCode != "" {
		b = protowire.AppendTag(b, 2, protowire.BytesType)
		b = protowire.AppendString(b, userCode)
	}
	return b
}

// WaitExtendAuthSessionResponse: 1 sessionExpiresAt.
func decodeWaitExtendResponse(b []byte) (time.Time, error) {
	var t time.Time
	err := forEachField(b, func(num protowire.Number, typ protowire.Type, v []byte, _ uint64) error {
		if num == 1 && typ == protowire.BytesType {
			var err error
			t, err = decodeTimestamp(v)
			return err
		}
		return nil
	})
	return t, err
}
