// Package insight derives reports from the node list: where a node is, which
// nodes look abandoned or duplicated, and which run an outdated client. It is
// pure computation; callers supply the nodes and the settings.
package insight

import (
	"net/netip"
	"time"
)

// Node is what the reports need to know about a node.
type Node struct {
	ID            uint64
	Name          string // Headscale's given name
	Hostname      string // as reported by the client
	User          string
	Online        bool
	LastSeen      time.Time // zero: never seen
	Endpoints     []string  // "ip:port" as reported by the client
	ClientVersion string    // e.g. 1.106.5-t1234-gabcd
	OS            string
}

// offlineFor is how long n has been offline at now; 0 when online. A node
// never seen counts as offline since forever.
func offlineFor(n Node, now time.Time) time.Duration {
	if n.Online {
		return 0
	}
	if n.LastSeen.IsZero() {
		return time.Duration(1<<63 - 1)
	}
	return max(now.Sub(n.LastSeen), 0)
}

// Location is a configured place.
type Location struct {
	Name             string
	Kind             string // office, branch, vpn, other
	Prefixes         []netip.Prefix
	OnlineUnexpected bool
}

// Kinds that are not configured but derived.
const (
	KindOutside = "outside" // endpoints known, none in a configured network
	KindUnknown = "unknown" // no endpoints reported
)

// Place is where a node was last seen.
type Place struct {
	Name             string `json:"name,omitempty"`
	Kind             string `json:"kind"`
	OnlineUnexpected bool   `json:"online_unexpected,omitempty"`
}

// Locate returns the place matching the client's endpoints: the configured
// network with the longest prefix wins, ties go to the first location.
func Locate(endpoints []string, locs []Location) Place {
	best, bestBits, any := -1, -1, false
	for _, ep := range endpoints {
		ip, ok := endpointIP(ep)
		if !ok {
			continue
		}
		any = true
		for i, l := range locs {
			for _, p := range l.Prefixes {
				if p.Contains(ip) && p.Bits() > bestBits {
					best, bestBits = i, p.Bits()
				}
			}
		}
	}
	switch {
	case best >= 0:
		l := locs[best]
		return Place{Name: l.Name, Kind: l.Kind, OnlineUnexpected: l.OnlineUnexpected}
	case any:
		return Place{Kind: KindOutside}
	default:
		return Place{Kind: KindUnknown}
	}
}

func endpointIP(ep string) (netip.Addr, bool) {
	if ap, err := netip.ParseAddrPort(ep); err == nil {
		return ap.Addr().Unmap().WithZone(""), true
	}
	if a, err := netip.ParseAddr(ep); err == nil {
		return a.Unmap().WithZone(""), true
	}
	return netip.Addr{}, false
}
