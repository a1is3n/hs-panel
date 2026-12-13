package headscale

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	v1 "github.com/juanfont/headscale/gen/go/headscale/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// fakeHeadscale is an in-process gRPC server that checks the bearer token.
type fakeHeadscale struct {
	v1.UnimplementedHeadscaleServiceServer
	token string
}

func (f *fakeHeadscale) auth(ctx context.Context) error {
	md, _ := metadata.FromIncomingContext(ctx)
	if got := md.Get("authorization"); len(got) != 1 || got[0] != "Bearer "+f.token {
		return status.Error(codes.Unauthenticated, "bad token")
	}
	return nil
}

func (f *fakeHeadscale) ListNodes(ctx context.Context, _ *v1.ListNodesRequest) (*v1.ListNodesResponse, error) {
	if err := f.auth(ctx); err != nil {
		return nil, err
	}
	return &v1.ListNodesResponse{Nodes: []*v1.Node{{Id: 1, GivenName: "node-a"}, {Id: 2, GivenName: "node-b"}}}, nil
}

func (f *fakeHeadscale) Health(ctx context.Context, _ *v1.HealthRequest) (*v1.HealthResponse, error) {
	if err := f.auth(ctx); err != nil {
		return nil, err
	}
	return &v1.HealthResponse{DatabaseConnectivity: true}, nil
}

func startFake(t *testing.T, token string) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := grpc.NewServer()
	v1.RegisterHeadscaleServiceServer(s, &fakeHeadscale{token: token})
	go func() { _ = s.Serve(lis) }()
	t.Cleanup(s.Stop)
	return lis.Addr().String()
}

func newClient(t *testing.T, addr, key, httpURL string) *Client {
	t.Helper()
	c, err := New(Options{GRPCAddr: addr, Insecure: true, APIKey: key, HTTPURL: httpURL, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestListNodesSendsBearer(t *testing.T) {
	addr := startFake(t, "good")
	nodes, err := newClient(t, addr, "good", "").ListNodes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 || nodes[1].GetGivenName() != "node-b" {
		t.Fatalf("unexpected nodes: %v", nodes)
	}
}

func TestWrongKeyIsUnauthenticated(t *testing.T) {
	addr := startFake(t, "good")
	_, err := newClient(t, addr, "bad", "").ListNodes(context.Background())
	if status.Code(unwrap(err)) != codes.Unauthenticated {
		t.Fatalf("want Unauthenticated, got %v", err)
	}
}

func TestHealthWithVersion(t *testing.T) {
	addr := startFake(t, "k")
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/version" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"version":"v0.29.8","commit":"x"}`))
	}))
	defer web.Close()

	h := newClient(t, addr, "k", web.URL).Health(context.Background())
	if !h.GRPCOK || !h.DatabaseOK || h.Version != "v0.29.8" || h.Error != "" {
		t.Fatalf("unexpected health: %+v", h)
	}
}

func TestHealthReportsFailure(t *testing.T) {
	addr := startFake(t, "k")
	h := newClient(t, addr, "wrong", "").Health(context.Background())
	if h.GRPCOK || h.Error == "" {
		t.Fatalf("failure not reported: %+v", h)
	}
}

func TestNewValidates(t *testing.T) {
	if _, err := New(Options{GRPCAddr: "x:1"}); err == nil {
		t.Fatal("empty API key accepted")
	}
	if _, err := New(Options{APIKey: "k"}); err == nil {
		t.Fatal("empty address accepted")
	}
}

func unwrap(err error) error {
	for {
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return err
		}
		if n := u.Unwrap(); n != nil {
			err = n
		} else {
			return err
		}
	}
}
