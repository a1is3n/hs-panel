package insight

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// Version is a Tailscale release, e.g. 1.106.5.
type Version struct{ Major, Minor, Patch int }

// ParseVersion reads the release from a client version such as
// "1.106.5-t1234abcd-g5678" (Hostinfo.IPNVersion) or "1.106.5".
func ParseVersion(s string) (Version, bool) {
	s, _, _ = strings.Cut(strings.TrimPrefix(strings.TrimSpace(s), "v"), "-")
	f := strings.Split(s, ".")
	if len(f) != 3 {
		return Version{}, false
	}
	var v [3]int
	for i, p := range f {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return Version{}, false
		}
		v[i] = n
	}
	return Version{v[0], v[1], v[2]}, true
}

func (v Version) String() string {
	return strconv.Itoa(v.Major) + "." + strconv.Itoa(v.Minor) + "." + strconv.Itoa(v.Patch)
}

// Compare returns -1, 0 or 1.
func (v Version) Compare(o Version) int {
	return cmp.Or(cmp.Compare(v.Major, o.Major), cmp.Compare(v.Minor, o.Minor), cmp.Compare(v.Patch, o.Patch))
}

// Latest is the current stable release, overall and per operating system
// (Hostinfo.OS values such as "windows", "linux", "macOS").
type Latest struct {
	Version Version
	ByOS    map[string]Version
}

// For returns the release to compare a node on os with.
func (l Latest) For(os string) Version {
	if v, ok := l.ByOS[strings.ToLower(os)]; ok {
		return v
	}
	return l.Version
}

// Version statuses.
const (
	VersionCurrent  = "current"
	VersionOutdated = "outdated"
	VersionUnknown  = "unknown" // no or unreadable client version, or no reference
)

// Status compares a client version with the latest release for its OS.
func (l *Latest) Status(clientVersion, os string) string {
	v, ok := ParseVersion(clientVersion)
	if !ok || l == nil || l.Version == (Version{}) {
		return VersionUnknown
	}
	if v.Compare(l.For(os)) < 0 {
		return VersionOutdated
	}
	return VersionCurrent
}

// Count is one row of a distribution.
type Count struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
}

// Distribution counts nodes per client release (newest first, unknown last)
// and per operating system (most common first).
func Distribution(nodes []Node) (versions, systems []Count) {
	vc, oc := map[string]int{}, map[string]int{}
	for _, n := range nodes {
		key := ""
		if v, ok := ParseVersion(n.ClientVersion); ok {
			key = v.String()
		}
		vc[key]++
		oc[n.OS]++
	}
	for k, c := range vc {
		versions = append(versions, Count{k, c})
	}
	slices.SortFunc(versions, func(a, b Count) int {
		va, oka := ParseVersion(a.Key)
		vb, okb := ParseVersion(b.Key)
		if oka != okb {
			if oka {
				return -1
			}
			return 1
		}
		return vb.Compare(va)
	})
	for k, c := range oc {
		systems = append(systems, Count{k, c})
	}
	slices.SortFunc(systems, func(a, b Count) int { return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Key, b.Key)) })
	return versions, systems
}
