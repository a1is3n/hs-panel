// Package headscale wraps the Headscale gRPC API.
//
// Every write the panel makes to Headscale goes through this package; the
// Headscale database is never written to directly.
package headscale

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	v1 "github.com/juanfont/headscale/gen/go/headscale/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
)

// Options configures a Client.
type Options struct {
	GRPCAddr string
	Insecure bool
	APIKey   string
	// HTTPURL is Headscale's HTTP base URL for /version and /health. Optional.
	HTTPURL string
	Timeout time.Duration
	// HTTPClient is used for HTTPURL requests; defaults to a client with Timeout.
	HTTPClient *http.Client
}

// Client talks to one Headscale instance.
type Client struct {
	conn    *grpc.ClientConn
	api     v1.HeadscaleServiceClient
	timeout time.Duration
	httpURL string
	http    *http.Client
}

// New creates a client. The connection is established lazily on first use.
func New(o Options) (*Client, error) {
	if o.GRPCAddr == "" {
		return nil, errors.New("headscale: empty gRPC address")
	}
	if o.APIKey == "" {
		return nil, errors.New("headscale: empty API key")
	}
	if o.Timeout <= 0 {
		o.Timeout = 10 * time.Second
	}

	transport := insecure.NewCredentials()
	if !o.Insecure {
		transport = credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12})
	}
	conn, err := grpc.NewClient(o.GRPCAddr,
		grpc.WithTransportCredentials(transport),
		grpc.WithPerRPCCredentials(bearer{token: o.APIKey, requireTLS: !o.Insecure}),
	)
	if err != nil {
		return nil, fmt.Errorf("headscale: dial %s: %w", o.GRPCAddr, err)
	}

	hc := o.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: o.Timeout}
	}
	return &Client{conn: conn, api: v1.NewHeadscaleServiceClient(conn), timeout: o.Timeout, httpURL: o.HTTPURL, http: hc}, nil
}

// Close releases the connection.
func (c *Client) Close() error { return c.conn.Close() }

// API exposes the raw generated client for calls not wrapped here.
func (c *Client) API() v1.HeadscaleServiceClient { return c.api }

func (c *Client) ctx(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, c.timeout)
}

// ListNodes returns all nodes.
func (c *Client) ListNodes(ctx context.Context) ([]*v1.Node, error) {
	ctx, cancel := c.ctx(ctx)
	defer cancel()
	r, err := c.api.ListNodes(ctx, &v1.ListNodesRequest{})
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}
	return r.GetNodes(), nil
}

// ListUsers returns all users.
func (c *Client) ListUsers(ctx context.Context) ([]*v1.User, error) {
	ctx, cancel := c.ctx(ctx)
	defer cancel()
	r, err := c.api.ListUsers(ctx, &v1.ListUsersRequest{})
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	return r.GetUsers(), nil
}

// Health is a point-in-time health snapshot of Headscale.
type Health struct {
	// GRPCOK is true when the Health RPC succeeded.
	GRPCOK bool `json:"grpc_ok"`
	// DatabaseOK is Headscale's own database connectivity report.
	DatabaseOK bool `json:"database_ok"`
	// GRPCLatency is the round trip of the Health RPC.
	GRPCLatency time.Duration `json:"grpc_latency_ns"`
	// Version is Headscale's version from /version, if HTTPURL is set and reachable.
	Version string `json:"version,omitempty"`
	// Error describes the first failure, if any.
	Error string `json:"error,omitempty"`
}

// Health checks gRPC (and /version when an HTTP URL is configured). It never
// returns an error; failures are described in the result.
func (c *Client) Health(ctx context.Context) Health {
	var h Health
	cctx, cancel := c.ctx(ctx)
	start := time.Now()
	r, err := c.api.Health(cctx, &v1.HealthRequest{})
	cancel()
	h.GRPCLatency = time.Since(start)
	if err != nil {
		h.Error = "grpc: " + err.Error()
	} else {
		h.GRPCOK = true
		h.DatabaseOK = r.GetDatabaseConnectivity()
	}

	if c.httpURL != "" {
		v, err := c.Version(ctx)
		if err != nil && h.Error == "" {
			h.Error = "version: " + err.Error()
		}
		h.Version = v
	}
	return h
}

// Version fetches Headscale's version from its HTTP /version endpoint.
func (c *Client) Version(ctx context.Context) (string, error) {
	if c.httpURL == "" {
		return "", errors.New("no Headscale HTTP URL configured")
	}
	ctx, cancel := c.ctx(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.httpURL+"/version", nil)
	if err != nil {
		return "", err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET /version: %s", resp.Status)
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 64<<10)).Decode(&v); err != nil {
		return "", fmt.Errorf("decode /version: %w", err)
	}
	return v.Version, nil
}

// bearer sends the API key the same way the headscale CLI does.
type bearer struct {
	token      string
	requireTLS bool
}

func (b bearer) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"authorization": "Bearer " + b.token}, nil
}

func (b bearer) RequireTransportSecurity() bool { return b.requireTLS }
