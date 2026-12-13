package config

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"
)

type fakeFS map[string]string

func (f fakeFS) read(p string) ([]byte, error) {
	if s, ok := f[p]; ok {
		return []byte(s), nil
	}
	return nil, fs.ErrNotExist
}

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

// minimal is the smallest valid config (local provider, so no LDAP secrets).
const minimal = `
auth:
  provider: local
  local: {users_file: /etc/users.yaml}
  roles: {admin: [admins]}
`

func withKey(m map[string]string) map[string]string {
	if m == nil {
		m = map[string]string{}
	}
	m["HS_PANEL_API_KEY"] = "secret-key"
	return m
}

func mustLoad(t *testing.T, yml string, e map[string]string, extra fakeFS) *Config {
	t.Helper()
	files := fakeFS{"/c.yaml": yml}
	for k, v := range extra {
		files[k] = v
	}
	c, err := load("/c.yaml", env(e), files.read)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestDefaults(t *testing.T) {
	c := mustLoad(t, minimal, withKey(nil), nil)
	if c.Headscale.GRPCAddr != "127.0.0.1:50443" || c.Headscale.Timeout.Std() != 10*time.Second {
		t.Fatalf("unexpected headscale defaults: %+v", c.Headscale)
	}
	s := c.Auth.Session
	if !s.CookieSecure || s.CookieName == "" || s.IdleTimeout.Std() != 2*time.Hour || s.MaxLifetime.Std() != 12*time.Hour {
		t.Fatalf("unexpected session defaults: %+v", s)
	}
	if c.Auth.LoginLimit.MaxFailures != 5 {
		t.Fatalf("unexpected login limit: %+v", c.Auth.LoginLimit)
	}
	if c.Headscale.APIKey != "secret-key" {
		t.Fatal("API key not read from env")
	}
	if c.Events.PollInterval.Std() != 15*time.Second || c.Events.Retention.Std() != 90*24*time.Hour {
		t.Fatalf("unexpected events defaults: %+v", c.Events)
	}
}

func TestFullLDAPConfig(t *testing.T) {
	yml := `
listen: 0.0.0.0:8480
data_dir: /var/lib/hs-panel
trusted_proxies: [172.18.0.0/16, 10.0.0.1/32]
headscale:
  grpc_addr: headscale:50443
  grpc_insecure: true
  url: http://headscale:8080/
  db_path: /data/db.sqlite
  api_key_file: /run/secrets/key
  timeout: 3s
auth:
  provider: ldap
  roles:
    admin: ["CN=panel-admins,OU=Groups,DC=example,DC=com"]
    viewer: ["CN=panel-viewers,OU=Groups,DC=example,DC=com"]
  session: {idle_timeout: 30m, max_lifetime: 8h, cookie_secure: false}
  login_limit: {max_failures: 3, window: 10m}
  ldap:
    url: ldaps://dc1.example.com:636
    ca_file: /etc/ssl/corp-ca.pem
    bind_dn: CN=svc-panel,CN=Users,DC=example,DC=com
    bind_password_file: /run/secrets/ldap
    base_dn: DC=example,DC=com
    group_mode: ad_chain
`
	c := mustLoad(t, yml, map[string]string{"HS_PANEL_API_KEY": "env-key"},
		fakeFS{"/run/secrets/key": "file-key\n", "/run/secrets/ldap": "ldap-pass\n"})
	if c.Headscale.APIKey != "file-key" || c.Auth.LDAP.BindPassword != "ldap-pass" {
		t.Fatal("secret files not applied or not trimmed")
	}
	if c.Headscale.URL != "http://headscale:8080" || c.Auth.LDAP.GroupMode != "ad_chain" ||
		c.Auth.Session.CookieSecure || c.Auth.LoginLimit.MaxFailures != 3 {
		t.Fatalf("YAML not applied: %+v", c)
	}
	if !strings.Contains(c.Auth.LDAP.UserFilter, "{username}") {
		t.Fatal("default user_filter lost")
	}
	if got := c.TrustedProxyPrefixes(); len(got) != 2 || got[1].String() != "10.0.0.1/32" {
		t.Fatalf("trusted proxies: %v", got)
	}
}

func TestEnvOverrides(t *testing.T) {
	c := mustLoad(t, minimal+"headscale:\n  grpc_addr: a:1\n",
		withKey(map[string]string{"HS_PANEL_GRPC_ADDR": "b:2", "HS_PANEL_DATA_DIR": "/d"}), nil)
	if c.Headscale.GRPCAddr != "b:2" || c.DataDir != "/d" {
		t.Fatalf("env override ignored: %+v", c)
	}
}

func TestRejected(t *testing.T) {
	ldap := `
auth:
  provider: ldap
  roles: {admin: [x]}
  ldap: {url: %s, bind_dn: a, base_dn: b, bind_password_file: /pw%s}
`
	cases := map[string]string{
		"unknown field":         minimal + "headscale:\n  grpc_adr: typo:1\n",
		"inline api key":        minimal + "headscale:\n  api_key: inline\n",
		"bad duration":          minimal + "headscale:\n  timeout: soon\n",
		"no roles":              "auth:\n  provider: local\n  local: {users_file: /u}\n",
		"bad provider":          "auth:\n  provider: oidc\n  roles: {admin: [x]}\n",
		"bad proxy":             minimal + "trusted_proxies: [not-a-cidr]\n",
		"idle > lifetime":       minimal + "  session: {idle_timeout: 9h, max_lifetime: 1h}\n",
		"plain ldap":            sprintf(ldap, "ldap://dc:389", ""),
		"no scheme":             sprintf(ldap, "dc:636", ""),
		"filter w/o username":   sprintf(ldap, "ldaps://dc", ", user_filter: '(uid=x)'"),
		"bad group mode":        sprintf(ldap, "ldaps://dc", ", group_mode: magic"),
		"inline ldap password":  sprintf(ldap, "ldaps://dc", ", bind_password: x"),
		"bad debug url":         minimal + "headscale:\n  debug_url: 127.0.0.1:9090\n",
		"poll too often":        minimal + "events: {poll_interval: 1s}\n",
		"negative retention":    minimal + "events: {retention: -1h}\n",
		"missing password file": strings.Replace(sprintf(ldap, "ldaps://dc", ""), "/pw", "/nope", 1),
	}
	for name, yml := range cases {
		t.Run(name, func(t *testing.T) {
			files := fakeFS{"/c.yaml": yml, "/pw": "p"}
			if _, err := load("/c.yaml", env(withKey(nil)), files.read); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestLDAPStartTLSAccepted(t *testing.T) {
	yml := `
auth:
  provider: ldap
  roles: {viewer: [x]}
  ldap: {url: "ldap://dc:389", start_tls: true, bind_dn: a, base_dn: b}
`
	mustLoad(t, yml, withKey(map[string]string{"HS_PANEL_LDAP_BIND_PASSWORD": "p"}), nil)
}

func TestMissingAPIKey(t *testing.T) {
	if _, err := load("/c.yaml", env(nil), fakeFS{"/c.yaml": minimal}.read); err == nil {
		t.Fatal("expected error without API key")
	}
}

func TestMissingKeyFile(t *testing.T) {
	_, err := load("/c.yaml", env(map[string]string{"HS_PANEL_API_KEY_FILE": "/nope"}), fakeFS{"/c.yaml": minimal}.read)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("want ErrNotExist, got %v", err)
	}
}

func TestStringMasksSecrets(t *testing.T) {
	yml := `
auth:
  provider: ldap
  roles: {admin: [x]}
  ldap: {url: "ldaps://dc", bind_dn: a, base_dn: b}
`
	c := mustLoad(t, yml, map[string]string{"HS_PANEL_API_KEY": "very-secret-123", "HS_PANEL_LDAP_BIND_PASSWORD": "ldap-secret-456"}, nil)
	s := c.String()
	if strings.Contains(s, "very-secret-123") || strings.Contains(s, "ldap-secret-456") {
		t.Fatal("String() leaks a secret")
	}
}

func sprintf(format string, a ...any) string {
	return strings.TrimSpace(fmt.Sprintf(format, a...)) + "\n"
}
