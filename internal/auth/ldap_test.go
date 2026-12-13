package auth

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/go-ldap/ldap/v3"
)

// fakeDir is a tiny in-memory model of an Active Directory: users with
// direct memberOf values and nested groups.
type fakeDir struct {
	svcDN, svcPW string
	filter       string // the provider's user_filter template
	users        []fakeUser
	members      map[string][]string // group DN -> member DNs (users or groups)
}

type fakeUser struct {
	sam, dn, pw, display, mail string
}

const (
	base      = "DC=example,DC=com"
	admins    = "CN=panel-admins,OU=Groups,DC=example,DC=com"
	viewers   = "CN=panel-viewers,OU=Groups,DC=example,DC=com"
	helpdesk  = "CN=helpdesk,OU=Groups,DC=example,DC=com"
	userAlice = "CN=Alice Admin,OU=Staff,DC=example,DC=com"
	userBob   = "CN=Bob Viewer,OU=Staff,DC=example,DC=com"
	userCarol = "CN=Carol Nobody,OU=Staff,DC=example,DC=com"
)

func newFakeDir() *fakeDir {
	return &fakeDir{
		svcDN:  "CN=svc-panel,CN=Users,DC=example,DC=com",
		svcPW:  "svc-pass",
		filter: "(&(objectClass=user)(sAMAccountName={username}))",
		users: []fakeUser{
			{"alice", userAlice, "alice-pass", "Alice Admin", "alice@example.com"},
			{"bob", userBob, "bob-pass", "Bob Viewer", ""},
			{"carol", userCarol, "carol-pass", "", ""},
		},
		members: map[string][]string{
			admins:   {userAlice},
			viewers:  {helpdesk}, // bob is a viewer only through nesting
			helpdesk: {userBob},
		},
	}
}

func (d *fakeDir) directGroups(dn string) []string {
	var out []string
	for g, ms := range d.members {
		for _, m := range ms {
			if strings.EqualFold(m, dn) {
				out = append(out, g)
			}
		}
	}
	return out
}

func (d *fakeDir) nestedMember(dn, group string) bool {
	seen := map[string]bool{}
	var walk func(string) bool
	walk = func(x string) bool {
		for _, g := range d.directGroups(x) {
			if strings.EqualFold(g, group) {
				return true
			}
			if !seen[g] {
				seen[g] = true
				if walk(g) {
					return true
				}
			}
		}
		return false
	}
	return walk(dn)
}

func (d *fakeDir) bind(dn, pw string) error {
	if dn == d.svcDN && pw == d.svcPW {
		return nil
	}
	for _, u := range d.users {
		if strings.EqualFold(u.dn, dn) && u.pw == pw && pw != "" {
			return nil
		}
	}
	return ldap.NewError(ldap.LDAPResultInvalidCredentials, errors.New("invalid credentials"))
}

func (d *fakeDir) search(boundAs string, req *ldap.SearchRequest) (*ldap.SearchResult, error) {
	if boundAs != d.svcDN {
		return nil, ldap.NewError(ldap.LDAPResultInsufficientAccessRights, errors.New("searches must use the service account"))
	}
	res := &ldap.SearchResult{}
	if strings.Contains(req.Filter, adChainRule) {
		group := strings.TrimSuffix(strings.SplitN(req.Filter, ":=", 2)[1], ")")
		if req.Scope == ldap.ScopeBaseObject && d.nestedMember(req.BaseDN, group) {
			res.Entries = append(res.Entries, ldap.NewEntry(req.BaseDN, nil))
		}
		return res, nil
	}
	for _, u := range d.users {
		if strings.ReplaceAll(d.filter, "{username}", ldap.EscapeFilter(u.sam)) != req.Filter {
			continue
		}
		res.Entries = append(res.Entries, ldap.NewEntry(u.dn, map[string][]string{
			"displayName": nonEmpty(u.display),
			"mail":        nonEmpty(u.mail),
			"memberOf":    d.directGroups(u.dn),
		}))
	}
	if req.SizeLimit > 0 && len(res.Entries) > req.SizeLimit {
		return nil, ldap.NewError(ldap.LDAPResultSizeLimitExceeded, errors.New("size limit"))
	}
	return res, nil
}

func nonEmpty(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}

type fakeConn struct {
	dir     *fakeDir
	boundAs string
}

func (c *fakeConn) Bind(dn, pw string) error {
	if err := c.dir.bind(dn, pw); err != nil {
		return err
	}
	c.boundAs = dn
	return nil
}

func (c *fakeConn) Search(req *ldap.SearchRequest) (*ldap.SearchResult, error) {
	return c.dir.search(c.boundAs, req)
}

func (c *fakeConn) Close() error { return nil }

func newTestLDAP(t *testing.T, dir *fakeDir, mode string) (*LDAP, *int) {
	t.Helper()
	p, err := NewLDAP(LDAPConfig{
		URL: "ldaps://dc.example.com", BindDN: dir.svcDN, BindPassword: dir.svcPW,
		BaseDN: base, UserFilter: dir.filter, GroupMode: mode,
		DisplayAttr: "displayName", EmailAttr: "mail",
	}, []string{admins, viewers})
	if err != nil {
		t.Fatal(err)
	}
	dials := 0
	p.dial = func(context.Context) (ldapConn, error) {
		dials++
		return &fakeConn{dir: dir}, nil
	}
	return p, &dials
}

var roles = RoleMap{Admin: []string{admins}, Viewer: []string{viewers}}

func TestLDAPRoles(t *testing.T) {
	cases := []struct {
		mode, user, pw string
		want           Role
	}{
		{"ad_chain", "alice", "alice-pass", RoleAdmin},
		{"ad_chain", "bob", "bob-pass", RoleViewer}, // nested membership resolved
		{"ad_chain", "carol", "carol-pass", RoleNone},
		{"member_of", "alice", "alice-pass", RoleAdmin},
		{"member_of", "bob", "bob-pass", RoleNone}, // direct memberOf only: nesting not seen
	}
	for _, c := range cases {
		t.Run(c.mode+"/"+c.user, func(t *testing.T) {
			p, _ := newTestLDAP(t, newFakeDir(), c.mode)
			id, err := p.Authenticate(context.Background(), c.user, c.pw)
			if err != nil {
				t.Fatal(err)
			}
			if got := roles.Resolve(id.Groups); got != c.want {
				t.Fatalf("role %q, want %q (groups %v)", got, c.want, id.Groups)
			}
		})
	}
}

func TestLDAPIdentityAttributes(t *testing.T) {
	p, _ := newTestLDAP(t, newFakeDir(), "ad_chain")
	id, err := p.Authenticate(context.Background(), "alice", "alice-pass")
	if err != nil {
		t.Fatal(err)
	}
	if id.Username != "alice" || id.DisplayName != "Alice Admin" || id.Email != "alice@example.com" {
		t.Fatalf("identity: %+v", id)
	}
	id, _ = p.Authenticate(context.Background(), "carol", "carol-pass")
	if id.DisplayName != "carol" {
		t.Fatalf("display name fallback: %q", id.DisplayName)
	}
}

func TestLDAPRejects(t *testing.T) {
	cases := map[string][2]string{
		"wrong password":       {"alice", "nope"},
		"unknown user":         {"mallory", "x"},
		"wildcard":             {"*", "alice-pass"},
		"filter injection":     {"alice)(objectClass=*", "alice-pass"},
		"service account name": {"svc-panel", "svc-pass"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			p, _ := newTestLDAP(t, newFakeDir(), "ad_chain")
			if _, err := p.Authenticate(context.Background(), c[0], c[1]); !errors.Is(err, ErrInvalidCredentials) {
				t.Fatalf("want ErrInvalidCredentials, got %v", err)
			}
		})
	}
}

func TestLDAPEmptyPasswordNeverDials(t *testing.T) {
	p, dials := newTestLDAP(t, newFakeDir(), "ad_chain")
	if _, err := p.Authenticate(context.Background(), "alice", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal(err)
	}
	if *dials != 0 {
		t.Fatal("empty password reached the directory")
	}
}

func TestLDAPAmbiguousUser(t *testing.T) {
	dir := newFakeDir()
	dir.users = append(dir.users, fakeUser{"alice", "CN=Alice Two,OU=Staff,DC=example,DC=com", "alice-pass", "", ""})
	p, _ := newTestLDAP(t, dir, "ad_chain")
	if _, err := p.Authenticate(context.Background(), "alice", "alice-pass"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("ambiguous user accepted: %v", err)
	}
}

func TestLDAPUnavailable(t *testing.T) {
	dir := newFakeDir()
	dir.svcPW = "rotated"
	p, _ := newTestLDAP(t, dir, "ad_chain")
	p.cfg.BindPassword = "old"
	if _, err := p.Authenticate(context.Background(), "alice", "alice-pass"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("service bind failure: want ErrUnavailable, got %v", err)
	}

	p.dial = func(context.Context) (ldapConn, error) { return nil, errors.New("connection refused") }
	if _, err := p.Authenticate(context.Background(), "alice", "alice-pass"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("dial failure: want ErrUnavailable, got %v", err)
	}
}

func TestNewLDAPRejectsPlaintext(t *testing.T) {
	for _, u := range []string{"ldap://dc.example.com", "http://dc", "dc.example.com:636"} {
		if _, err := NewLDAP(LDAPConfig{URL: u, GroupMode: "ad_chain"}, nil); err == nil {
			t.Errorf("accepted %s", u)
		}
	}
	if _, err := NewLDAP(LDAPConfig{URL: "ldap://dc", StartTLS: true, GroupMode: "member_of"}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestLDAPLookupNeedsNoPassword(t *testing.T) {
	p, _ := newTestLDAP(t, newFakeDir(), "ad_chain")
	id, err := p.Lookup(context.Background(), "bob")
	if err != nil || roles.Resolve(id.Groups) != RoleViewer {
		t.Fatalf("lookup: %+v %v", id, err)
	}
	if _, err := p.Lookup(context.Background(), "mallory"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("unknown user: %v", err)
	}
}
