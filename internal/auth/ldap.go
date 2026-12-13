package auth

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"
)

// LDAPConfig configures the LDAP provider.
type LDAPConfig struct {
	URL          string
	StartTLS     bool
	TLS          *tls.Config
	BindDN       string
	BindPassword string
	BaseDN       string
	// UserFilter contains {username}, replaced with the escaped login name.
	UserFilter string
	// GroupMode is "member_of" or "ad_chain".
	GroupMode   string
	DisplayAttr string
	EmailAttr   string
	Timeout     time.Duration
}

// ldapConn is the subset of *ldap.Conn the provider uses (fakeable in tests).
type ldapConn interface {
	Bind(username, password string) error
	Search(req *ldap.SearchRequest) (*ldap.SearchResult, error)
	Close() error
}

// LDAP authenticates against an LDAP directory (Active Directory, Samba AD,
// OpenLDAP with memberOf).
//
// Flow: bind as the read-only service account, find exactly one user with
// UserFilter, bind as that user on a separate connection to verify the
// password, then resolve membership of the role groups.
type LDAP struct {
	cfg    LDAPConfig
	groups []string // groups relevant to role mapping
	dial   func(ctx context.Context) (ldapConn, error)
}

// adChainRule is LDAP_MATCHING_RULE_IN_CHAIN (nested group membership).
const adChainRule = "1.2.840.113556.1.4.1941"

// NewLDAP creates the provider. groups are the role-mapping groups (DNs).
func NewLDAP(cfg LDAPConfig, groups []string) (*LDAP, error) {
	u, err := url.Parse(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("ldap: bad url: %w", err)
	}
	switch {
	case u.Scheme == "ldaps":
	case u.Scheme == "ldap" && cfg.StartTLS:
	default:
		return nil, errors.New("ldap: only ldaps:// or ldap:// with StartTLS are allowed")
	}
	if cfg.GroupMode != "member_of" && cfg.GroupMode != "ad_chain" {
		return nil, fmt.Errorf("ldap: unknown group mode %q", cfg.GroupMode)
	}
	if cfg.TLS == nil {
		cfg.TLS = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	if cfg.TLS.ServerName == "" {
		cfg.TLS = cfg.TLS.Clone()
		cfg.TLS.ServerName = u.Hostname()
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	p := &LDAP{cfg: cfg, groups: groups}
	p.dial = p.dialReal
	return p, nil
}

// LoadTLSConfig builds a TLS config trusting the PEM bundle in caFile (or the
// system pool when caFile is empty).
func LoadTLSConfig(caFile string) (*tls.Config, error) {
	c := &tls.Config{MinVersion: tls.VersionTLS12}
	if caFile == "" {
		return c, nil
	}
	pem, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("ldap: read CA file: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("ldap: no certificates in %s", caFile)
	}
	c.RootCAs = pool
	return c, nil
}

// Name implements Provider.
func (p *LDAP) Name() string { return "ldap" }

func (p *LDAP) dialReal(ctx context.Context) (ldapConn, error) {
	d := &net.Dialer{Timeout: p.cfg.Timeout}
	if dl, ok := ctx.Deadline(); ok {
		d.Deadline = dl
	}
	c, err := ldap.DialURL(p.cfg.URL, ldap.DialWithDialer(d), ldap.DialWithTLSConfig(p.cfg.TLS))
	if err != nil {
		return nil, err
	}
	c.SetTimeout(p.cfg.Timeout)
	if p.cfg.StartTLS {
		if err := c.StartTLS(p.cfg.TLS); err != nil {
			_ = c.Close()
			return nil, fmt.Errorf("starttls: %w", err)
		}
	}
	return c, nil
}

// Authenticate implements Provider.
func (p *LDAP) Authenticate(ctx context.Context, username, password string) (*Identity, error) {
	if err := ValidateInput(username, password); err != nil {
		return nil, err
	}
	return p.resolve(ctx, username, func(dn string) error { return p.verifyPassword(ctx, dn, password) })
}

// Lookup resolves a user and their role groups using only the service
// account, without a password. It is for diagnostics (`hs-panel auth-check`)
// and must never be used to log anyone in.
func (p *LDAP) Lookup(ctx context.Context, username string) (*Identity, error) {
	if err := ValidateInput(username, "-"); err != nil {
		return nil, err
	}
	return p.resolve(ctx, username, func(string) error { return nil })
}

func (p *LDAP) resolve(ctx context.Context, username string, verify func(dn string) error) (*Identity, error) {
	svc, err := p.dial(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: connect: %v", ErrUnavailable, err)
	}
	defer svc.Close()
	if err := svc.Bind(p.cfg.BindDN, p.cfg.BindPassword); err != nil {
		return nil, fmt.Errorf("%w: service bind: %v", ErrUnavailable, err)
	}

	entry, err := p.findUser(svc, username)
	if err != nil {
		return nil, err
	}
	if err := verify(entry.DN); err != nil {
		return nil, err
	}
	groups, err := p.userGroups(svc, entry)
	if err != nil {
		return nil, err
	}

	id := &Identity{
		Username:    username,
		DisplayName: entry.GetAttributeValue(p.cfg.DisplayAttr),
		Email:       entry.GetAttributeValue(p.cfg.EmailAttr),
		Groups:      groups,
	}
	if id.DisplayName == "" {
		id.DisplayName = username
	}
	return id, nil
}

func (p *LDAP) findUser(svc ldapConn, username string) (*ldap.Entry, error) {
	attrs := []string{p.cfg.DisplayAttr, p.cfg.EmailAttr}
	if p.cfg.GroupMode == "member_of" {
		attrs = append(attrs, "memberOf")
	}
	filter := strings.ReplaceAll(p.cfg.UserFilter, "{username}", ldap.EscapeFilter(username))
	res, err := svc.Search(ldap.NewSearchRequest(
		p.cfg.BaseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases,
		2, int(p.cfg.Timeout.Seconds()), false, filter, attrs, nil))
	if ldap.IsErrorWithCode(err, ldap.LDAPResultSizeLimitExceeded) {
		return nil, ErrInvalidCredentials // ambiguous login name
	}
	if err != nil {
		return nil, fmt.Errorf("%w: user search: %v", ErrUnavailable, err)
	}
	if len(res.Entries) != 1 {
		return nil, ErrInvalidCredentials
	}
	return res.Entries[0], nil
}

// verifyPassword binds as the user on a fresh connection, so the service
// connection keeps its own identity for the group lookups.
func (p *LDAP) verifyPassword(ctx context.Context, dn, password string) error {
	c, err := p.dial(ctx)
	if err != nil {
		return fmt.Errorf("%w: connect: %v", ErrUnavailable, err)
	}
	defer c.Close()
	err = c.Bind(dn, password)
	switch {
	case err == nil:
		return nil
	case ldap.IsErrorAnyOf(err,
		ldap.LDAPResultInvalidCredentials, // wrong password, disabled, expired, locked (AD sub-codes)
		ldap.LDAPResultInappropriateAuthentication,
		ldap.LDAPResultUnwillingToPerform,
		ldap.LDAPResultInsufficientAccessRights):
		return ErrInvalidCredentials
	default:
		return fmt.Errorf("%w: user bind: %v", ErrUnavailable, err)
	}
}

func (p *LDAP) userGroups(svc ldapConn, entry *ldap.Entry) ([]string, error) {
	var out []string
	if p.cfg.GroupMode == "member_of" {
		for _, g := range entry.GetAttributeValues("memberOf") {
			for _, want := range p.groups {
				if SameGroup(g, want) {
					out = append(out, want)
					break
				}
			}
		}
		return out, nil
	}

	// ad_chain: ask the directory, per role group, whether the user is a
	// (possibly nested) member.
	for _, g := range p.groups {
		res, err := svc.Search(ldap.NewSearchRequest(
			entry.DN, ldap.ScopeBaseObject, ldap.NeverDerefAliases,
			1, int(p.cfg.Timeout.Seconds()), false,
			fmt.Sprintf("(memberOf:%s:=%s)", adChainRule, ldap.EscapeFilter(g)),
			[]string{"1.1"}, nil))
		if err != nil {
			return nil, fmt.Errorf("%w: group lookup: %v", ErrUnavailable, err)
		}
		if len(res.Entries) == 1 {
			out = append(out, g)
		}
	}
	return out, nil
}
