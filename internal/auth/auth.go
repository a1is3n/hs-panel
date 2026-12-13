// Package auth defines hs-panel's provider-agnostic authentication model:
// identity providers (LDAP, local users, later OIDC), role mapping and login
// throttling.
package auth

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/go-ldap/ldap/v3"
)

// Role is a panel permission level.
type Role string

const (
	// RoleNone means the user authenticated but is in no panel group.
	RoleNone Role = ""
	// RoleViewer can read everything but change nothing.
	RoleViewer Role = "viewer"
	// RoleAdmin can also make changes.
	RoleAdmin Role = "admin"
)

// AtLeast reports whether r grants at least the permissions of min.
func (r Role) AtLeast(min Role) bool {
	rank := map[Role]int{RoleNone: 0, RoleViewer: 1, RoleAdmin: 2}
	return rank[r] >= rank[min]
}

// Identity is an authenticated user as reported by a provider.
type Identity struct {
	Username    string
	DisplayName string
	Email       string
	// Groups the user belongs to, as the provider names them (DNs for LDAP).
	// Providers may limit this to the groups relevant to role mapping.
	Groups []string
}

// Errors returned by providers. Callers must show the same message for
// ErrInvalidCredentials regardless of cause, to avoid user enumeration.
var (
	// ErrInvalidCredentials covers unknown users and wrong passwords.
	ErrInvalidCredentials = errors.New("invalid username or password")
	// ErrUnavailable means the provider could not be reached or failed.
	ErrUnavailable = errors.New("identity provider unavailable")
)

// Provider authenticates a username and password.
type Provider interface {
	// Name identifies the provider in logs and the audit trail ("ldap", "local").
	Name() string
	// Authenticate verifies the credentials. It returns ErrInvalidCredentials
	// for bad credentials and wraps ErrUnavailable for infrastructure failures.
	Authenticate(ctx context.Context, username, password string) (*Identity, error)
}

// MaxUsernameLen and MaxPasswordLen bound login input.
const (
	MaxUsernameLen = 256
	MaxPasswordLen = 1024
)

// ValidateInput rejects inputs no provider should ever see. In particular an
// empty password must never reach an LDAP bind: an LDAP "unauthenticated
// bind" with an empty password succeeds on many servers.
func ValidateInput(username, password string) error {
	if username == "" || password == "" ||
		len(username) > MaxUsernameLen || len(password) > MaxPasswordLen ||
		!utf8.ValidString(username) || strings.ContainsAny(username, "\x00\r\n") {
		return ErrInvalidCredentials
	}
	return nil
}

// RoleMap resolves group membership to a role.
type RoleMap struct {
	Admin  []string
	Viewer []string
}

// Groups returns every group mentioned in the map (for providers that must
// test membership group by group).
func (m RoleMap) Groups() []string {
	out := make([]string, 0, len(m.Admin)+len(m.Viewer))
	out = append(out, m.Admin...)
	return append(out, m.Viewer...)
}

// Resolve returns the highest role any of groups grants.
func (m RoleMap) Resolve(groups []string) Role {
	if anyMatch(groups, m.Admin) {
		return RoleAdmin
	}
	if anyMatch(groups, m.Viewer) {
		return RoleViewer
	}
	return RoleNone
}

func anyMatch(have, want []string) bool {
	for _, w := range want {
		for _, h := range have {
			if SameGroup(h, w) {
				return true
			}
		}
	}
	return false
}

// SameGroup compares group identifiers. Distinguished names are compared
// structurally and case-insensitively (as LDAP does); plain names
// case-insensitively.
func SameGroup(a, b string) bool {
	if strings.EqualFold(a, b) {
		return true
	}
	da, errA := ldap.ParseDN(a)
	db, errB := ldap.ParseDN(b)
	if errA != nil || errB != nil || len(da.RDNs) == 0 || len(db.RDNs) == 0 {
		return false
	}
	return da.EqualFold(db)
}
