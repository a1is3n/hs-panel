// Package tsversion keeps track of Tailscale's current stable release, read
// once a day from pkgs.tailscale.com (or pinned in the configuration).
package tsversion

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/a1is3n/hs-panel/internal/insight"
)

// State is the latest known release and where it came from.
type State struct {
	Latest    *insight.Latest // nil while unknown
	Source    string          // "pinned", "url" or ""
	CheckedAt time.Time       // last successful check (zero when pinned or never)
	Error     string          // last check's error, if any
}

// Checker fetches the release. Configure the fields, then call Run.
type Checker struct {
	URL    string // e.g. https://pkgs.tailscale.com/stable/?mode=json
	Pinned string // overrides URL when set
	HTTP   *http.Client
	Log    *slog.Logger
	Every  time.Duration // default 24h
	Retry  time.Duration // after a failure; default 1h
	Now    func() time.Time

	mu    sync.Mutex
	state State
}

// Latest returns the current state.
func (c *Checker) Latest() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// Run checks now and then periodically until ctx ends. With a pinned version
// or no URL it makes no requests.
func (c *Checker) Run(ctx context.Context) {
	if c.Pinned != "" {
		v, ok := insight.ParseVersion(c.Pinned)
		c.mu.Lock()
		if ok {
			c.state = State{Latest: &insight.Latest{Version: v}, Source: "pinned"}
		} else {
			c.state = State{Error: "bad pinned version"}
		}
		c.mu.Unlock()
		return
	}
	if c.URL == "" {
		return
	}
	every, retry := c.Every, c.Retry
	if every <= 0 {
		every = 24 * time.Hour
	}
	if retry <= 0 {
		retry = time.Hour
	}
	for {
		wait := every
		if err := c.Check(ctx); err != nil {
			wait = retry
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// release is the part of pkgs.tailscale.com's answer the panel reads.
type release struct {
	Version         string
	TarballsVersion string
	MSIsVersion     string
	ExesVersion     string
	MacZipsVersion  string
	APKsVersion     string
}

// Check fetches the release once.
func (c *Checker) Check(ctx context.Context) error {
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	l, err := c.fetch(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		if c.state.Error != err.Error() && c.Log != nil {
			c.Log.Warn("tailscale release check failed", "err", err)
		}
		c.state.Error = err.Error()
		return err
	}
	c.state = State{Latest: l, Source: "url", CheckedAt: now().UTC()}
	return nil
}

func (c *Checker) fetch(ctx context.Context) (*insight.Latest, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "hs-panel")
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("tsversion: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tsversion: HTTP %d", res.StatusCode)
	}
	var r release
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&r); err != nil {
		return nil, fmt.Errorf("tsversion: %w", err)
	}
	overall := r.Version
	if overall == "" {
		overall = r.TarballsVersion
	}
	v, ok := insight.ParseVersion(overall)
	if !ok {
		return nil, fmt.Errorf("tsversion: no version in the answer")
	}
	l := &insight.Latest{Version: v, ByOS: map[string]insight.Version{}}
	for os, s := range map[string]string{
		"windows": first(r.MSIsVersion, r.ExesVersion),
		"linux":   r.TarballsVersion,
		"macos":   r.MacZipsVersion,
		"android": r.APKsVersion,
	} {
		if pv, ok := insight.ParseVersion(s); ok {
			l.ByOS[os] = pv
		}
	}
	return l, nil
}

func first(s ...string) string {
	for _, v := range s {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
