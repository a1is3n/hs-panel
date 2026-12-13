package auth

import (
	"strings"
	"testing"
	"time"
)

func TestValidateInput(t *testing.T) {
	bad := [][2]string{
		{"", "pw"},
		{"user", ""}, // empty password would be an unauthenticated LDAP bind
		{"us\x00er", "pw"},
		{"user\n", "pw"},
		{strings.Repeat("a", MaxUsernameLen+1), "pw"},
		{"user", strings.Repeat("a", MaxPasswordLen+1)},
		{"\xff\xfe", "pw"},
	}
	for _, c := range bad {
		if ValidateInput(c[0], c[1]) == nil {
			t.Errorf("accepted %q/%q", c[0], c[1])
		}
	}
	if err := ValidateInput("jane.doe", "correct horse"); err != nil {
		t.Fatal(err)
	}
}

func TestRoleResolve(t *testing.T) {
	m := RoleMap{
		Admin:  []string{"CN=Panel-Admins,OU=Groups,DC=example,DC=com"},
		Viewer: []string{"CN=panel-viewers,OU=Groups,DC=example,DC=com", "viewers"},
	}
	cases := []struct {
		groups []string
		want   Role
	}{
		{nil, RoleNone},
		{[]string{"CN=other,DC=example,DC=com"}, RoleNone},
		{[]string{"cn=panel-viewers, ou=groups, dc=example, dc=com"}, RoleViewer},
		{[]string{"VIEWERS"}, RoleViewer},
		{[]string{"CN=panel-viewers,OU=Groups,DC=example,DC=com", "cn=panel-admins,ou=groups,dc=example,dc=com"}, RoleAdmin},
		// A group with the same CN in another OU must not match.
		{[]string{"CN=Panel-Admins,OU=Elsewhere,DC=example,DC=com"}, RoleNone},
	}
	for _, c := range cases {
		if got := m.Resolve(c.groups); got != c.want {
			t.Errorf("Resolve(%v) = %q, want %q", c.groups, got, c.want)
		}
	}
	if len(m.Groups()) != 3 {
		t.Fatal("Groups() incomplete")
	}
}

func TestRoleAtLeast(t *testing.T) {
	if !RoleAdmin.AtLeast(RoleViewer) || RoleViewer.AtLeast(RoleAdmin) || RoleNone.AtLeast(RoleViewer) {
		t.Fatal("role ordering wrong")
	}
}

func TestLimiter(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	l := NewLimiter(3, 10*time.Minute)
	l.now = func() time.Time { return now }
	keys := Keys("Alice", "192.0.2.1")

	for i := 0; i < 3; i++ {
		if ok, _ := l.Allowed(keys...); !ok {
			t.Fatalf("blocked after %d failures", i)
		}
		l.Fail(keys...)
		now = now.Add(time.Minute)
	}
	ok, wait := l.Allowed(keys...)
	if ok || wait != 7*time.Minute {
		t.Fatalf("want blocked for 7m, got ok=%t wait=%s", ok, wait)
	}
	// Username key is case-insensitive.
	if ok, _ := l.Allowed(Keys("ALICE", "198.51.100.9")...); ok {
		t.Fatal("case variant of username bypassed the limit")
	}
	// Another user from another IP is unaffected.
	if ok, _ := l.Allowed(Keys("bob", "198.51.100.9")...); !ok {
		t.Fatal("unrelated user blocked")
	}
	// Window slides: after the first failure expires, one more try is allowed.
	now = now.Add(7 * time.Minute)
	if ok, _ := l.Allowed(keys...); !ok {
		t.Fatal("still blocked after window")
	}
	// Reset clears.
	l.Fail(keys...)
	l.Reset(keys[0])
	if ok, _ := l.Allowed(keys[0]); !ok {
		t.Fatal("reset did not clear")
	}
}
