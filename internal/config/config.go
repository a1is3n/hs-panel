// Package config loads hs-panel settings from a YAML file plus environment
// overrides.
//
// Secrets (Headscale API key, LDAP bind password) are read from files or the
// environment, never from the YAML file itself, and are masked by String().
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"

	"gopkg.in/yaml.v3"
)

// EnvPrefix is the prefix of every environment variable hs-panel reads.
const EnvPrefix = "HS_PANEL_"

// Config is the panel configuration.
type Config struct {
	// Listen is the panel's HTTP listen address.
	Listen string `yaml:"listen"`
	// DataDir holds the panel's own database (panel.db).
	DataDir string `yaml:"data_dir"`
	// TrustedProxies are CIDRs whose X-Forwarded-For header is believed.
	TrustedProxies []string `yaml:"trusted_proxies"`
	// Headscale holds how the panel reaches Headscale.
	Headscale Headscale `yaml:"headscale"`
	// Auth configures login, sessions and roles.
	Auth Auth `yaml:"auth"`
	// Events configures the poller and the node event history.
	Events Events `yaml:"events"`
	// Locations maps networks seen in client endpoints to places.
	Locations []Location `yaml:"locations"`
	// Cleanup configures the cleanup report and node deletion backups.
	Cleanup Cleanup `yaml:"cleanup"`
	// Versions configures client version tracking.
	Versions Versions `yaml:"versions"`

	trustedPrefixes []netip.Prefix
}

// Location is a place recognised by the networks in a client's endpoints
// (the addresses the client reports, private LAN addresses and its public
// address). The most specific matching network wins.
type Location struct {
	Name string `yaml:"name"`
	// Kind is office, branch, vpn or other.
	Kind     string   `yaml:"kind"`
	Networks []string `yaml:"networks"`
	// OnlineUnexpected marks places where the client should not be connected
	// (e.g. Tailscale is meant to be off inside the office); such nodes are
	// listed in the location report.
	OnlineUnexpected bool `yaml:"online_unexpected"`

	prefixes []netip.Prefix
}

// Prefixes returns the parsed networks (valid after Load).
func (l Location) Prefixes() []netip.Prefix { return l.prefixes }

// LocationKinds are the accepted location kinds.
var LocationKinds = []string{"office", "branch", "vpn", "other"}

// Cleanup configures the cleanup report.
type Cleanup struct {
	// OfflineWarn lists nodes offline for longer than this.
	OfflineWarn Duration `yaml:"offline_warn"`
	// OfflineRemove marks nodes offline for longer than this as removal candidates.
	OfflineRemove Duration `yaml:"offline_remove"`
	// DuplicateStale: a pair of similarly named nodes is a duplicate candidate
	// only if at least one of them has been offline for longer than this.
	DuplicateStale Duration `yaml:"duplicate_stale"`
	// BackupDir holds the Headscale database backups taken before deletions
	// (default: <data_dir>/backups). The backups contain Headscale's keys.
	BackupDir string `yaml:"backup_dir"`
	// KeepBackups is how many backups are kept (oldest are removed).
	KeepBackups int `yaml:"keep_backups"`
}

// Versions configures client version tracking.
type Versions struct {
	// LatestURL returns Tailscale's current stable release as JSON
	// (pkgs.tailscale.com). Empty disables the daily check.
	LatestURL string `yaml:"latest_url"`
	// Latest pins the version to compare with (e.g. 1.106.5); it overrides LatestURL.
	Latest string `yaml:"latest"`
}

// Events configures the poller that records node events.
type Events struct {
	// PollInterval is how often Headscale's node list is read (one call per
	// interval, whatever the number of open browsers).
	PollInterval Duration `yaml:"poll_interval"`
	// Retention is how long node events are kept; 0 keeps them forever.
	Retention Duration `yaml:"retention"`
}

// Headscale describes the Headscale instance the panel talks to.
type Headscale struct {
	// GRPCAddr is the Headscale gRPC address (host:port).
	GRPCAddr string `yaml:"grpc_addr"`
	// GRPCInsecure disables TLS for gRPC. Only for a private docker network or localhost.
	GRPCInsecure bool `yaml:"grpc_insecure"`
	// URL is Headscale's HTTP base URL, used for /health and /version. Optional.
	URL string `yaml:"url"`
	// PublicURL is the URL clients use (--login-server). Optional; enables
	// ready-made client commands when creating pre-auth keys.
	PublicURL string `yaml:"public_url"`
	// DebugURL is Headscale's debug listener (metrics_listen_addr), e.g.
	// http://127.0.0.1:9090. Optional; enables pinging a node from its page.
	// Headscale answers it only to loopback and Tailscale addresses.
	DebugURL string `yaml:"debug_url"`
	// DBPath is Headscale's SQLite database. Optional; it is only ever opened read-only.
	DBPath string `yaml:"db_path"`
	// APIKeyFile is a file holding the Headscale API key.
	APIKeyFile string `yaml:"api_key_file"`
	// Timeout bounds a single call to Headscale.
	Timeout Duration `yaml:"timeout"`

	// APIKey is the resolved API key. It is a secret and never comes from YAML.
	APIKey string `yaml:"-"`
}

// Auth configures authentication.
type Auth struct {
	// Provider selects the identity provider: "ldap" or "local".
	Provider string `yaml:"provider"`
	// Roles maps provider groups to panel roles.
	Roles Roles `yaml:"roles"`
	// Session controls the login cookie.
	Session Session `yaml:"session"`
	// LoginLimit throttles failed logins.
	LoginLimit LoginLimit `yaml:"login_limit"`
	// LDAP is used when Provider is "ldap".
	LDAP LDAP `yaml:"ldap"`
	// Local is used when Provider is "local".
	Local Local `yaml:"local"`
}

// Roles lists, per role, the groups granting it. For LDAP these are group
// DNs; for local users, plain group names. Admin wins over viewer.
type Roles struct {
	Admin  []string `yaml:"admin"`
	Viewer []string `yaml:"viewer"`
}

// Session controls session lifetime and the cookie.
type Session struct {
	// IdleTimeout ends a session after this long without requests.
	IdleTimeout Duration `yaml:"idle_timeout"`
	// MaxLifetime ends a session this long after login regardless of activity.
	// Role changes in the directory take effect at the next login.
	MaxLifetime Duration `yaml:"max_lifetime"`
	// CookieSecure sets the Secure flag. Only disable for plain-HTTP development.
	CookieSecure bool `yaml:"cookie_secure"`
	// CookieName is the session cookie's name.
	CookieName string `yaml:"cookie_name"`
}

// LoginLimit throttles failed logins per username and per client IP. Keep
// MaxFailures below the directory's account lockout threshold.
type LoginLimit struct {
	MaxFailures int      `yaml:"max_failures"`
	Window      Duration `yaml:"window"`
}

// LDAP configures the LDAP identity provider.
type LDAP struct {
	// URL is ldaps://host:636 or ldap://host:389 (then StartTLS is required).
	URL string `yaml:"url"`
	// StartTLS upgrades an ldap:// connection. Plain-text LDAP is never allowed.
	StartTLS bool `yaml:"start_tls"`
	// CAFile is a PEM bundle used to verify the server certificate. Empty
	// means the system trust store.
	CAFile string `yaml:"ca_file"`
	// BindDN is the read-only service account used to look users up.
	BindDN string `yaml:"bind_dn"`
	// BindPasswordFile holds the service account's password.
	BindPasswordFile string `yaml:"bind_password_file"`
	// BaseDN is where users are searched.
	BaseDN string `yaml:"base_dn"`
	// UserFilter finds a user; {username} is replaced with the escaped login name.
	UserFilter string `yaml:"user_filter"`
	// GroupMode is "member_of" (direct memberOf values) or "ad_chain"
	// (Active Directory / Samba nested membership via LDAP_MATCHING_RULE_IN_CHAIN).
	GroupMode string `yaml:"group_mode"`
	// DisplayNameAttribute and EmailAttribute are read for display only.
	DisplayNameAttribute string `yaml:"display_name_attribute"`
	EmailAttribute       string `yaml:"email_attribute"`
	// Timeout bounds each LDAP operation.
	Timeout Duration `yaml:"timeout"`

	// BindPassword is resolved from BindPasswordFile or the environment.
	BindPassword string `yaml:"-"`
}

// Local configures the local-users provider.
type Local struct {
	// UsersFile is a YAML file of users with bcrypt password hashes
	// (create hashes with `hs-panel hash-password`).
	UsersFile string `yaml:"users_file"`
}

// Duration is a time.Duration that unmarshals from strings like "10s".
type Duration time.Duration

// UnmarshalYAML implements yaml.Unmarshaler. Besides Go durations ("15s",
// "2h") it accepts whole days ("30d").
func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	v, err := parseDuration(n.Value)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", n.Value, err)
	}
	*d = Duration(v)
	return nil
}

func parseDuration(s string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil || n < 0 || n > 36500 {
			return 0, errors.New("days must be a whole number")
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	return time.ParseDuration(s)
}

// Std returns the value as a time.Duration.
func (d Duration) Std() time.Duration { return time.Duration(d) }

// Default returns the built-in defaults.
func Default() Config {
	return Config{
		Listen:  "127.0.0.1:8480",
		DataDir: "data",
		Headscale: Headscale{
			GRPCAddr: "127.0.0.1:50443",
			Timeout:  Duration(10 * time.Second),
		},
		Events: Events{PollInterval: Duration(15 * time.Second), Retention: Duration(90 * 24 * time.Hour)},
		Cleanup: Cleanup{
			OfflineWarn:    Duration(14 * 24 * time.Hour),
			OfflineRemove:  Duration(30 * 24 * time.Hour),
			DuplicateStale: Duration(7 * 24 * time.Hour),
			KeepBackups:    20,
		},
		Versions: Versions{LatestURL: "https://pkgs.tailscale.com/stable/?mode=json"},
		Auth: Auth{
			Provider: "ldap",
			Session: Session{
				IdleTimeout:  Duration(2 * time.Hour),
				MaxLifetime:  Duration(12 * time.Hour),
				CookieSecure: true,
				CookieName:   "hs_panel_session",
			},
			LoginLimit: LoginLimit{MaxFailures: 5, Window: Duration(15 * time.Minute)},
			LDAP: LDAP{
				UserFilter:           "(&(objectClass=user)(sAMAccountName={username}))",
				GroupMode:            "member_of",
				DisplayNameAttribute: "displayName",
				EmailAttribute:       "mail",
				Timeout:              Duration(10 * time.Second),
			},
		},
	}
}

// Load reads the YAML file at path (empty means defaults only), applies
// environment overrides and validates the result.
func Load(path string) (*Config, error) {
	return load(path, os.Getenv, os.ReadFile)
}

func load(path string, getenv func(string) string, readFile func(string) ([]byte, error)) (*Config, error) {
	c := Default()
	if path != "" {
		b, err := readFile(path)
		if err != nil {
			return nil, fmt.Errorf("read config: %w", err)
		}
		dec := yaml.NewDecoder(bytes.NewReader(b))
		dec.KnownFields(true)
		if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("parse config %s: %w", path, err)
		}
	}

	env := func(k string) string { return strings.TrimSpace(getenv(EnvPrefix + k)) }
	if v := env("LISTEN"); v != "" {
		c.Listen = v
	}
	if v := env("DATA_DIR"); v != "" {
		c.DataDir = v
	}
	if v := env("GRPC_ADDR"); v != "" {
		c.Headscale.GRPCAddr = v
	}
	if v := env("API_KEY_FILE"); v != "" {
		c.Headscale.APIKeyFile = v
	}
	if v := env("LDAP_BIND_PASSWORD_FILE"); v != "" {
		c.Auth.LDAP.BindPasswordFile = v
	}
	c.Headscale.URL = strings.TrimRight(c.Headscale.URL, "/")
	c.Headscale.PublicURL = strings.TrimRight(c.Headscale.PublicURL, "/")
	c.Headscale.DebugURL = strings.TrimRight(c.Headscale.DebugURL, "/")

	var err error
	if c.Headscale.APIKey, err = secret(readFile, env, c.Headscale.APIKeyFile, "API_KEY", "API key"); err != nil {
		return nil, err
	}
	if c.Auth.Provider == "ldap" {
		if c.Auth.LDAP.BindPassword, err = secret(readFile, env, c.Auth.LDAP.BindPasswordFile, "LDAP_BIND_PASSWORD", "LDAP bind password"); err != nil {
			return nil, err
		}
	}

	if err := c.validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// secret reads a value from file if one is configured, otherwise from the
// environment variable envName. Errors name the file, never the content.
func secret(readFile func(string) ([]byte, error), env func(string) string, file, envName, what string) (string, error) {
	if file == "" {
		return env(envName), nil
	}
	b, err := readFile(file)
	if err != nil {
		return "", fmt.Errorf("read %s file %s: %w", what, file, err)
	}
	return strings.TrimSpace(string(b)), nil
}

func (c *Config) validate() error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	if c.Listen == "" {
		add("listen is empty")
	}
	c.validateLocations(add)
	cl := c.Cleanup
	if cl.OfflineWarn <= 0 || cl.OfflineRemove < cl.OfflineWarn {
		add("cleanup: offline_warn must be positive and not above offline_remove")
	}
	if cl.DuplicateStale <= 0 {
		add("cleanup.duplicate_stale must be positive")
	}
	if cl.KeepBackups < 1 {
		add("cleanup.keep_backups must be at least 1")
	}
	if u := c.Versions.LatestURL; u != "" && !strings.HasPrefix(u, "https://") {
		add("versions.latest_url must be an https URL")
	}
	if v := c.Versions.Latest; v != "" && !versionRe.MatchString(v) {
		add("versions.latest must look like 1.106.5")
	}
	if c.Events.PollInterval < Duration(5*time.Second) {
		add("events.poll_interval must be at least 5s (every poll costs Headscale a bcrypt check)")
	}
	if c.Events.Retention < 0 {
		add("events.retention must not be negative")
	}
	if c.DataDir == "" {
		add("data_dir is empty")
	}
	c.trustedPrefixes = c.trustedPrefixes[:0]
	for _, p := range c.TrustedProxies {
		pfx, err := netip.ParsePrefix(p)
		if err != nil {
			add("trusted_proxies: %q is not a CIDR", p)
			continue
		}
		c.trustedPrefixes = append(c.trustedPrefixes, pfx.Masked())
	}
	if c.Headscale.GRPCAddr == "" {
		add("headscale.grpc_addr is empty")
	}
	if c.Headscale.APIKey == "" {
		add("no Headscale API key: set headscale.api_key_file, %sAPI_KEY_FILE or %sAPI_KEY", EnvPrefix, EnvPrefix)
	}
	if c.Headscale.Timeout <= 0 {
		add("headscale.timeout must be positive")
	}
	if p := c.Headscale.PublicURL; p != "" && !strings.HasPrefix(p, "https://") && !strings.HasPrefix(p, "http://") {
		add("headscale.public_url must be an http(s) URL")
	}
	if d := c.Headscale.DebugURL; d != "" && !strings.HasPrefix(d, "https://") && !strings.HasPrefix(d, "http://") {
		add("headscale.debug_url must be an http(s) URL")
	}

	a := c.Auth
	if len(a.Roles.Admin) == 0 && len(a.Roles.Viewer) == 0 {
		add("auth.roles: at least one admin or viewer group is required")
	}
	if a.Session.IdleTimeout <= 0 || a.Session.MaxLifetime <= 0 {
		add("auth.session: idle_timeout and max_lifetime must be positive")
	}
	if a.Session.IdleTimeout > a.Session.MaxLifetime {
		add("auth.session: idle_timeout must not exceed max_lifetime")
	}
	if a.Session.CookieName == "" {
		add("auth.session.cookie_name is empty")
	}
	if a.LoginLimit.MaxFailures < 1 || a.LoginLimit.Window <= 0 {
		add("auth.login_limit: max_failures must be >= 1 and window positive")
	}

	switch a.Provider {
	case "ldap":
		l := a.LDAP
		switch {
		case strings.HasPrefix(l.URL, "ldaps://"):
		case strings.HasPrefix(l.URL, "ldap://"):
			if !l.StartTLS {
				add("auth.ldap: ldap:// requires start_tls: true (plain-text LDAP is not allowed)")
			}
		default:
			add("auth.ldap.url must start with ldaps:// or ldap://")
		}
		if l.BindDN == "" || l.BaseDN == "" {
			add("auth.ldap: bind_dn and base_dn are required")
		}
		if l.BindPassword == "" {
			add("auth.ldap: no bind password: set bind_password_file, %sLDAP_BIND_PASSWORD_FILE or %sLDAP_BIND_PASSWORD", EnvPrefix, EnvPrefix)
		}
		if !strings.Contains(l.UserFilter, "{username}") {
			add("auth.ldap.user_filter must contain {username}")
		}
		if l.GroupMode != "member_of" && l.GroupMode != "ad_chain" {
			add("auth.ldap.group_mode must be member_of or ad_chain")
		}
		if l.Timeout <= 0 {
			add("auth.ldap.timeout must be positive")
		}
		// LDAP role groups are DNs. A DN written unquoted in a YAML flow list
		// ([CN=a,DC=b]) is split at its commas into fragments that never
		// match, so nobody could log in; refuse that with a clear message.
		for role, groups := range map[string][]string{"admin": a.Roles.Admin, "viewer": a.Roles.Viewer} {
			for _, g := range groups {
				if dn, err := ldap.ParseDN(g); err != nil || len(dn.RDNs) < 2 {
					add("auth.roles.%s: %q is not a full group DN (e.g. CN=group,OU=Groups,DC=example,DC=com); in a YAML [...] list quote each DN, since commas split items", role, g)
				}
			}
		}
	case "local":
		if a.Local.UsersFile == "" {
			add("auth.local.users_file is required")
		}
	default:
		add("auth.provider must be ldap or local, got %q", a.Provider)
	}
	return errors.Join(errs...)
}

var versionRe = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

func (c *Config) validateLocations(add func(string, ...any)) {
	names := map[string]bool{}
	for i := range c.Locations {
		l := &c.Locations[i]
		l.prefixes = nil
		if l.Name == "" {
			add("locations[%d]: name is empty", i)
		} else if names[l.Name] {
			add("locations: duplicate name %q", l.Name)
		}
		names[l.Name] = true
		if !slices.Contains(LocationKinds, l.Kind) {
			add("locations[%d] (%s): kind must be one of %v", i, l.Name, LocationKinds)
		}
		if len(l.Networks) == 0 {
			add("locations[%d] (%s): no networks", i, l.Name)
		}
		for _, n := range l.Networks {
			p, err := netip.ParsePrefix(n)
			if err != nil {
				add("locations[%d] (%s): bad network %q", i, l.Name, n)
				continue
			}
			l.prefixes = append(l.prefixes, p.Masked())
		}
	}
}

// TrustedProxyPrefixes returns the parsed trusted_proxies.
func (c *Config) TrustedProxyPrefixes() []netip.Prefix { return c.trustedPrefixes }

// String summarises the config with secrets masked; safe to log.
func (c *Config) String() string {
	mask := func(s string) string {
		if s == "" {
			return "(unset)"
		}
		return "***"
	}
	return fmt.Sprintf("listen=%s data_dir=%s grpc=%s insecure=%t url=%q debug_url=%q db=%q api_key=%s auth=%s ldap_url=%q ldap_bind_password=%s",
		c.Listen, c.DataDir, c.Headscale.GRPCAddr, c.Headscale.GRPCInsecure, c.Headscale.URL,
		c.Headscale.DebugURL, c.Headscale.DBPath, mask(c.Headscale.APIKey), c.Auth.Provider, c.Auth.LDAP.URL, mask(c.Auth.LDAP.BindPassword))
}
