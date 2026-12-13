package insight

import (
	"net/netip"
	"strconv"
	"testing"
	"time"
)

var now = time.Date(2030, 6, 1, 12, 0, 0, 0, time.UTC)

func ago(d time.Duration) time.Time { return now.Add(-d) }

const day = 24 * time.Hour

func prefixes(s ...string) []netip.Prefix {
	var out []netip.Prefix
	for _, p := range s {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}

func TestLocate(t *testing.T) {
	locs := []Location{
		{Name: "HQ", Kind: "office", Prefixes: prefixes("10.10.0.0/16", "198.51.100.7/32"), OnlineUnexpected: true},
		{Name: "HQ lab", Kind: "office", Prefixes: prefixes("10.10.50.0/24")},
		{Name: "Branch", Kind: "branch", Prefixes: prefixes("10.20.0.0/16")},
		{Name: "VPN", Kind: "vpn", Prefixes: prefixes("10.9.0.0/23", "fd00:9::/64")},
	}
	cases := []struct {
		eps  []string
		want Place
	}{
		{[]string{"10.10.3.4:41641"}, Place{Name: "HQ", Kind: "office", OnlineUnexpected: true}},
		{[]string{"10.10.50.9:41641"}, Place{Name: "HQ lab", Kind: "office"}}, // most specific wins
		// The office's public address alone is enough.
		{[]string{"198.51.100.7:12345", "172.28.1.1:41641"}, Place{Name: "HQ", Kind: "office", OnlineUnexpected: true}},
		// A virtual adapter next to the branch LAN does not hide the branch.
		{[]string{"172.17.0.1:41641", "10.20.1.2:41641", "203.0.113.9:5555"}, Place{Name: "Branch", Kind: "branch"}},
		{[]string{"[fd00:9::5]:41641"}, Place{Name: "VPN", Kind: "vpn"}},
		{[]string{"[::ffff:10.20.0.1]:41641"}, Place{Name: "Branch", Kind: "branch"}},
		{[]string{"192.168.1.20:41641", "203.0.113.9:5555"}, Place{Kind: KindOutside}},
		{[]string{"garbage"}, Place{Kind: KindUnknown}},
		{nil, Place{Kind: KindUnknown}},
	}
	for _, c := range cases {
		if got := Locate(c.eps, locs); got != c.want {
			t.Errorf("%v: got %+v want %+v", c.eps, got, c.want)
		}
	}
	// Ties go to the first configured location.
	tie := []Location{{Name: "A", Kind: "office", Prefixes: prefixes("10.0.0.0/8")}, {Name: "B", Kind: "vpn", Prefixes: prefixes("10.0.0.0/8")}}
	if got := Locate([]string{"10.1.1.1:1"}, tie); got.Name != "A" {
		t.Errorf("tie: %+v", got)
	}
}

func TestStale(t *testing.T) {
	nodes := []Node{
		{ID: 1, Online: true, LastSeen: ago(100 * day)},
		{ID: 2, LastSeen: ago(20 * day)},
		{ID: 3, LastSeen: ago(40 * day)},
		{ID: 4, LastSeen: ago(3 * day)},
		{ID: 5}, // never seen
	}
	got := Stale(nodes, now, 14*day, 30*day)
	if len(got) != 3 || got[0].Node.ID != 5 || got[1].Node.ID != 3 || got[2].Node.ID != 2 {
		t.Fatalf("order: %+v", got)
	}
	if !got[0].Remove || !got[1].Remove || got[2].Remove || got[2].OfflineFor != 20*day {
		t.Fatalf("flags: %+v", got)
	}
}

func TestDuplicates(t *testing.T) {
	// A naming convention shared by many nodes ("x", "lpt", "pc", numbers) must
	// not create matches; a personal part shared by two nodes does.
	var nodes []Node
	for i := range 60 {
		nodes = append(nodes, Node{ID: uint64(100 + i), Name: "x-user" + strconv.Itoa(i) + "-lpt", User: "u1", Online: true})
	}
	nodes = append(nodes,
		Node{ID: 1, Name: "x-kandemir-lpt", Hostname: "X-KANDEMIR-LPT", User: "u1", LastSeen: ago(45 * day)},
		Node{ID: 2, Name: "t-kandemirlpt-pc", User: "u1", Online: true, LastSeen: ago(time.Hour)},
		// Same first name, both in use: not a duplicate.
		Node{ID: 3, Name: "sales-orhan-pc", User: "u2", Online: true},
		Node{ID: 4, Name: "orhan-lpt", User: "u3", LastSeen: ago(2 * day)},
		// Renamed in Headscale: the hostname still carries the identity.
		Node{ID: 5, Name: "asset-00123", Hostname: "WS-BERKAYTOP", User: "u2", LastSeen: ago(20 * day)},
		Node{ID: 6, Name: "berkaytop-new", User: "u4", Online: true},
		// A shared first name or surname alone is not enough: each side has
		// a part the other lacks, even when that part is a common one
		// (several nodes named after a "selin").
		Node{ID: 9, Name: "lpt-0042-selin-aksoy", User: "u5", LastSeen: ago(30 * day)},
		Node{ID: 15, Name: "lpt-0077-deniz-aksoy", User: "u5", Online: true},
		Node{ID: 16, Name: "selin-tablet", User: "u6", Online: true},
		Node{ID: 17, Name: "selin-phone", User: "u7", Online: true},
		// Short parts are never enough ("ali" would match "kalite").
		Node{ID: 7, Name: "ali-pc", LastSeen: ago(90 * day)},
		Node{ID: 8, Name: "kalite-pc", Online: true},
	)
	got := Duplicates(nodes, now, 7*day)
	if len(got) != 2 {
		t.Fatalf("pairs: %+v", got)
	}
	p := got[0]
	if p.Keep.ID != 2 || p.Older.ID != 1 || p.MatchOlder != "kandemir" || p.MatchKeep != "kandemirlpt" || !p.SameUser {
		t.Fatalf("first pair: %+v", p)
	}
	if q := got[1]; q.Keep.ID != 6 || q.Older.ID != 5 || q.SameUser {
		t.Fatalf("second pair: %+v", q)
	}
}

func TestVersions(t *testing.T) {
	for s, want := range map[string]string{
		"1.106.5-t0c2a1b3-g9d8e7f6": "1.106.5", "1.94.0": "1.94.0", "v1.2.3": "1.2.3",
	} {
		v, ok := ParseVersion(s)
		if !ok || v.String() != want {
			t.Errorf("%s: %v %v", s, v, ok)
		}
	}
	for _, bad := range []string{"", "1.2", "1.x.3", "dev"} {
		if _, ok := ParseVersion(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
	l := &Latest{Version: Version{1, 106, 5}, ByOS: map[string]Version{"windows": {1, 106, 4}}}
	cases := []struct{ v, os, want string }{
		{"1.106.5-t1", "linux", VersionCurrent},
		{"1.106.4", "linux", VersionOutdated},
		{"1.106.4-t1", "windows", VersionCurrent}, // the Windows build lags behind
		{"1.104.7", "windows", VersionOutdated},
		{"", "windows", VersionUnknown},
	}
	for _, c := range cases {
		if got := l.Status(c.v, c.os); got != c.want {
			t.Errorf("%s/%s: %s", c.v, c.os, got)
		}
	}
	var none *Latest
	if none.Status("1.0.0", "linux") != VersionUnknown {
		t.Error("no reference must be unknown")
	}

	vs, os := Distribution([]Node{
		{ClientVersion: "1.104.7-t1", OS: "windows"}, {ClientVersion: "1.106.5", OS: "windows"},
		{ClientVersion: "1.106.5-t2", OS: "linux"}, {ClientVersion: "", OS: "windows"},
	})
	if len(vs) != 3 || vs[0] != (Count{"1.106.5", 2}) || vs[1].Key != "1.104.7" || vs[2].Key != "" {
		t.Fatalf("versions: %+v", vs)
	}
	if os[0] != (Count{"windows", 3}) || os[1] != (Count{"linux", 1}) {
		t.Fatalf("systems: %+v", os)
	}
}
