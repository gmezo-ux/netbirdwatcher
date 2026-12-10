//go:build !windows

package netbird

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pb "github.com/netbirdio/netbird/client/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	gstatus "google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// fakeDaemon implements NetBird's real generated gRPC service, so these tests
// verify our hand-written client against the official wire contract.
type fakeDaemon struct {
	pb.UnimplementedDaemonServiceServer
	expires    time.Time
	extendTo   *time.Time // nil => not eligible (unset deadline)
	extendErr  error
	gotHint    string
	gotGraphic bool
	gotDevice  string
}

func (f *fakeDaemon) Status(context.Context, *pb.StatusRequest) (*pb.StatusResponse, error) {
	r := &pb.StatusResponse{
		Status:        "Connected",
		DaemonVersion: "0.85.0",
		FullStatus:    &pb.FullStatus{ManagementState: &pb.ManagementState{URL: "https://mgmt.example:443", Connected: true}},
	}
	if !f.expires.IsZero() {
		r.SessionExpiresAt = timestamppb.New(f.expires)
	}
	return r, nil
}

func (f *fakeDaemon) GetActiveProfile(context.Context, *pb.GetActiveProfileRequest) (*pb.GetActiveProfileResponse, error) {
	return &pb.GetActiveProfileResponse{ProfileName: "work", Username: "alice"}, nil
}

func (f *fakeDaemon) RequestExtendAuthSession(_ context.Context, r *pb.RequestExtendAuthSessionRequest) (*pb.RequestExtendAuthSessionResponse, error) {
	if f.extendErr != nil {
		return nil, f.extendErr
	}
	f.gotHint, f.gotGraphic = r.GetHint(), r.GetHasGraphicalSession()
	return &pb.RequestExtendAuthSessionResponse{
		VerificationURIComplete: "https://idp.example/device?code=ABCD",
		UserCode:                "ABCD",
		DeviceCode:              "dev-123",
		ExpiresIn:               300,
	}, nil
}

func (f *fakeDaemon) WaitExtendAuthSession(_ context.Context, r *pb.WaitExtendAuthSessionRequest) (*pb.WaitExtendAuthSessionResponse, error) {
	f.gotDevice = r.GetDeviceCode()
	resp := &pb.WaitExtendAuthSessionResponse{}
	if f.extendTo != nil {
		resp.SessionExpiresAt = timestamppb.New(*f.extendTo)
	}
	return resp, nil
}

func startFake(t *testing.T, f *fakeDaemon) *Client {
	t.Helper()
	dir, err := os.MkdirTemp("", "bw")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "nb.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	pb.RegisterDaemonServiceServer(srv, f)
	go srv.Serve(ln)
	t.Cleanup(srv.Stop)
	return New("unix://" + sock)
}

func TestStatusAgainstOfficialServer(t *testing.T) {
	exp := time.Date(2026, 12, 12, 9, 30, 0, 123, time.UTC)
	c := startFake(t, &fakeDaemon{expires: exp})
	st := c.Status(context.Background())
	if st.Err != nil || !st.Reachable {
		t.Fatalf("status err: %v", st.Err)
	}
	if st.Status != "Connected" || st.DaemonVersion != "0.85.0" || st.Profile != "work" || st.ManagementURL != "https://mgmt.example:443" {
		t.Fatalf("got %+v", st)
	}
	if !st.ExpiresAt.Equal(exp) {
		t.Fatalf("expires = %v, want %v", st.ExpiresAt, exp)
	}
}

func TestStatusWithoutDeadline(t *testing.T) {
	c := startFake(t, &fakeDaemon{})
	st := c.Status(context.Background())
	if st.Err != nil || !st.ExpiresAt.IsZero() {
		t.Fatalf("got %+v", st)
	}
}

func TestStatusDaemonDown(t *testing.T) {
	c := New("unix://" + filepath.Join(t.TempDir(), "missing.sock"))
	st := c.Status(context.Background())
	if st.Reachable || st.Err == nil || !strings.Contains(st.Err.Error(), "not reachable") {
		t.Fatalf("got %+v", st)
	}
}

func TestExtendSuccess(t *testing.T) {
	newExp := time.Now().Add(36 * time.Hour).Truncate(time.Second).UTC()
	f := &fakeDaemon{extendTo: &newExp}
	c := startFake(t, f)
	var opened string
	got, err := c.Extend(context.Background(), "alice@example.com", func(u string) error { opened = u; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equal(newExp) || opened != "https://idp.example/device?code=ABCD" {
		t.Fatalf("got %v opened %q", got, opened)
	}
	if f.gotHint != "alice@example.com" || !f.gotGraphic || f.gotDevice != "dev-123" {
		t.Fatalf("request fields: %+v", f)
	}
}

func TestExtendNotEligible(t *testing.T) {
	c := startFake(t, &fakeDaemon{})
	_, err := c.Extend(context.Background(), "", func(string) error { return nil })
	if !errors.Is(err, ErrExtendUnsupported) {
		t.Fatalf("err = %v", err)
	}
}

func TestExtendUnimplemented(t *testing.T) {
	c := startFake(t, &fakeDaemon{extendErr: gstatus.Error(codes.Unimplemented, "method not implemented")})
	_, err := c.Extend(context.Background(), "", func(string) error { return nil })
	if !errors.Is(err, ErrExtendUnsupported) {
		t.Fatalf("err = %v", err)
	}
}

func TestExtendOtherErrorIsNotUnsupported(t *testing.T) {
	c := startFake(t, &fakeDaemon{extendErr: gstatus.Error(codes.FailedPrecondition, "client is not running")})
	_, err := c.Extend(context.Background(), "", func(string) error { return nil })
	if err == nil || errors.Is(err, ErrExtendUnsupported) || !strings.Contains(err.Error(), "client is not running") {
		t.Fatalf("err = %v", err)
	}
}

// Codec cross-checks against the generated types.
func TestCodecsMatchGenerated(t *testing.T) {
	want, _ := proto.Marshal(&pb.RequestExtendAuthSessionRequest{Hint: proto.String("h"), HasGraphicalSession: true})
	if got := encodeExtendRequest("h", true); string(got) != string(want) {
		t.Fatalf("extend request mismatch:\n got %x\nwant %x", got, want)
	}
	want, _ = proto.Marshal(&pb.WaitExtendAuthSessionRequest{DeviceCode: "d", UserCode: "u"})
	if got := encodeWaitExtendRequest("d", "u"); string(got) != string(want) {
		t.Fatalf("wait request mismatch")
	}
	b, _ := proto.Marshal(&pb.RequestExtendAuthSessionResponse{VerificationURI: "a", VerificationURIComplete: "b", UserCode: "c", DeviceCode: "d", ExpiresIn: 42})
	r, err := decodeExtendResponse(b)
	if err != nil || r != (extendResponse{"a", "b", "c", "d", 42}) {
		t.Fatalf("got %+v %v", r, err)
	}
}
