package headscale

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Ping results.
const (
	PingOK           = "ok"            // the node answered over its session
	PingTimeout      = "timeout"       // no answer within Headscale's limit (30 s)
	PingNotConnected = "not_connected" // Headscale has no session for the node
)

// PingResult is the outcome of a control-plane ping.
type PingResult struct {
	Status  string        `json:"status"`
	Latency time.Duration `json:"-"`
}

// ErrPingUnrecognised means the debug page did not look as expected (for
// example after a Headscale upgrade changed it).
var ErrPingUnrecognised = errors.New("headscale: unrecognised ping response")

// Pinger asks Headscale to ping a node through its debug listener
// (POST /debug/ping on metrics_listen_addr). This is not part of the gRPC API:
// the page is HTML meant for people, so the result is read from its text.
// Headscale serves it only to loopback and Tailscale addresses.
type Pinger struct {
	base string
	http *http.Client
}

// pingWait is Headscale's own ping timeout plus a margin.
const pingWait = 40 * time.Second

// NewPinger returns a Pinger for the debug listener at debugURL
// (e.g. http://127.0.0.1:9090).
func NewPinger(debugURL string) (*Pinger, error) {
	u, err := url.Parse(debugURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("headscale: bad debug URL %q", debugURL)
	}
	return &Pinger{base: strings.TrimRight(debugURL, "/"), http: &http.Client{Timeout: pingWait}}, nil
}

var (
	reWS        = regexp.MustCompile(`\s+`)
	reTags      = regexp.MustCompile(`(?s)<style.*?</style>|<script.*?</script>|<[^>]*>`)
	rePong      = regexp.MustCompile(`\bNode (\d+) responded in (\S+)`)
	reNoAnswer  = regexp.MustCompile(`\bNode (\d+) did not respond\b`)
	reNotConn   = regexp.MustCompile(`\bNode (\d+) is not connected\b`)
	reNotFound  = regexp.MustCompile(`\bNode "(\d+)" not found\b`)
	errNotFound = errors.New("headscale: node not found")
)

// Ping pings node id. It waits up to about 40 s.
func (p *Pinger) Ping(ctx context.Context, id uint64) (PingResult, error) {
	form := url.Values{"node": {strconv.FormatUint(id, 10)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+"/debug/ping", strings.NewReader(form.Encode()))
	if err != nil {
		return PingResult{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := p.http.Do(req)
	if err != nil {
		return PingResult{}, fmt.Errorf("headscale: ping: %w", err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return PingResult{}, fmt.Errorf("headscale: ping: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		return PingResult{}, fmt.Errorf("headscale: ping: HTTP %d (the panel needs loopback access to the debug listener)", res.StatusCode)
	}
	return parsePing(string(body), id)
}

// parsePing reads the result box of the debug ping page.
func parsePing(page string, id uint64) (PingResult, error) {
	text := reWS.ReplaceAllString(html.UnescapeString(reTags.ReplaceAllString(page, " ")), " ")
	same := func(m []string) bool { return m != nil && m[1] == strconv.FormatUint(id, 10) }
	if m := rePong.FindStringSubmatch(text); same(m) {
		d, err := time.ParseDuration(m[2])
		if err != nil {
			return PingResult{}, fmt.Errorf("%w: latency %q", ErrPingUnrecognised, m[2])
		}
		return PingResult{Status: PingOK, Latency: d}, nil
	}
	if m := reNoAnswer.FindStringSubmatch(text); same(m) {
		return PingResult{Status: PingTimeout}, nil
	}
	if m := reNotConn.FindStringSubmatch(text); same(m) {
		return PingResult{Status: PingNotConnected}, nil
	}
	if m := reNotFound.FindStringSubmatch(text); same(m) {
		return PingResult{}, errNotFound
	}
	return PingResult{}, ErrPingUnrecognised
}

// IsPingNotFound reports whether err means Headscale does not know the node.
func IsPingNotFound(err error) bool { return errors.Is(err, errNotFound) }
