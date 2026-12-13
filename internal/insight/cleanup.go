package insight

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// StaleNode is a node offline for longer than the warning threshold.
type StaleNode struct {
	Node       Node
	OfflineFor time.Duration // max duration when never seen
	// Remove: offline for longer than the removal threshold.
	Remove bool
}

// Stale lists nodes offline for longer than warn, longest first.
func Stale(nodes []Node, now time.Time, warn, remove time.Duration) []StaleNode {
	var out []StaleNode
	for _, n := range nodes {
		d := offlineFor(n, now)
		if n.Online || d < warn {
			continue
		}
		out = append(out, StaleNode{Node: n, OfflineFor: d, Remove: d >= remove})
	}
	slices.SortStableFunc(out, func(a, b StaleNode) int {
		if a.OfflineFor != b.OfflineFor {
			if a.OfflineFor > b.OfflineFor {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.Node.ID, b.Node.ID)
	})
	return out
}

// Pair is a duplicate candidate: two nodes whose names share a distinctive
// part, at least one of them offline for a while.
type Pair struct {
	Keep  Node // seen more recently
	Older Node // the one more likely to be removed
	// Match is the distinctive part of each name that matched.
	MatchKeep, MatchOlder string
	SameUser              bool
}

// Name parts shorter than minToken never count; a part counts as contained in
// another only from minContained characters, to avoid matches like "ali" in
// "kalite".
const (
	minToken     = 4
	minContained = 5
)

// Duplicates finds duplicate candidates. Names are split into parts; parts
// shorter than minToken and numbers never count. A part found in more than a
// tenth of the nodes (at least 5) is a naming convention (site code,
// "laptop") and is ignored. Two nodes match when every remaining part of one
// is found in the other (equal, or one containing the other) and at least
// one matched part is distinctive: found in at most 2 nodes or 2% of them.
// Requiring a whole side keeps people who merely share a first name or a
// surname apart: "mehmet-yilmaz" and "mehmet-kaya" share "mehmet", but
// "yilmaz" has no counterpart. A pair is reported only if one node has been
// offline for at least stale: two devices both in use are not duplicates.
func Duplicates(nodes []Node, now time.Time, stale time.Duration) []Pair {
	parts := make([][]string, len(nodes))
	df := map[string]int{}
	for i, n := range nodes {
		parts[i] = nameParts(n)
		for _, p := range parts[i] {
			df[p]++
		}
	}
	distinctLimit := max(2, len(nodes)*2/100)
	conventionLimit := max(5, len(nodes)/10)
	cands := make([][]string, len(nodes))
	for i := range nodes {
		for _, p := range parts[i] {
			if len(p) >= minToken && !isNumber(p) && df[p] <= conventionLimit {
				cands[i] = append(cands[i], p)
			}
		}
	}
	distinct := func(p string) bool { return df[p] <= distinctLimit }

	var out []Pair
	for i := range nodes {
		for j := i + 1; j < len(nodes); j++ {
			a, b := nodes[i], nodes[j]
			if offlineFor(a, now) < stale && offlineFor(b, now) < stale {
				continue
			}
			ma, mb, ok := match(cands[i], cands[j], distinct)
			if !ok {
				continue
			}
			p := Pair{Keep: a, Older: b, MatchKeep: ma, MatchOlder: mb, SameUser: a.User == b.User}
			if newer(b, a, now) {
				p.Keep, p.Older, p.MatchKeep, p.MatchOlder = b, a, mb, ma
			}
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, func(x, y Pair) int {
		if x.SameUser != y.SameUser {
			if x.SameUser {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(x.Older.ID, y.Older.ID), cmp.Compare(x.Keep.ID, y.Keep.ID))
	})
	return out
}

// newer reports whether a was seen more recently than b.
func newer(a, b Node, now time.Time) bool {
	da, db := offlineFor(a, now), offlineFor(b, now)
	if da != db {
		return da < db
	}
	return a.ID > b.ID
}

// match reports whether every part of a is found in b, or every part of b
// in a, with at least one distinctive part among the matches. It returns
// the first distinctive pair (a's part, b's part) for display.
func match(a, b []string, distinct func(string) bool) (string, string, bool) {
	if len(a) == 0 || len(b) == 0 {
		return "", "", false
	}
	if x, y, ok := covered(a, b, distinct); ok {
		return x, y, true
	}
	if y, x, ok := covered(b, a, distinct); ok {
		return x, y, true
	}
	return "", "", false
}

// covered reports whether every part of a matches some part of b and at
// least one matched pair holds a distinctive part; it returns that pair.
func covered(a, b []string, distinct func(string) bool) (string, string, bool) {
	var fa, fb string
	for _, x := range a {
		found := false
		for _, y := range b {
			if partsMatch(x, y) {
				if fa == "" && (distinct(x) || distinct(y)) {
					fa, fb = x, y
				}
				found = true
			}
		}
		if !found {
			return "", "", false
		}
	}
	return fa, fb, fa != ""
}

func partsMatch(x, y string) bool {
	return x == y ||
		(len(x) >= minContained && strings.Contains(y, x)) ||
		(len(y) >= minContained && strings.Contains(x, y))
}

// nameParts splits the given name and the hostname into lower-case parts.
func nameParts(n Node) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range []string{n.Name, n.Hostname} {
		for _, p := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}) {
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out
}

func isNumber(s string) bool {
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return s != ""
}
