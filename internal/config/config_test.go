package config

import (
	"errors"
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

func TestDefaultsWithKeyFromEnv(t *testing.T) {
	c, err := load("", env(map[string]string{"HS_PANEL_API_KEY": "secret-key"}), fakeFS{}.read)
	if err != nil {
		t.Fatal(err)
	}
	if c.Headscale.GRPCAddr != "127.0.0.1:50443" || c.Headscale.GRPCInsecure || c.Headscale.Timeout.Std() != 10*time.Second {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if c.Headscale.APIKey != "secret-key" {
		t.Fatal("API key not read from env")
	}
}

func TestYAMLAndKeyFile(t *testing.T) {
	files := fakeFS{
		"/etc/hs-panel/config.yaml": `
listen: 0.0.0.0:8480
headscale:
  grpc_addr: headscale:50443
  grpc_insecure: true
  url: http://headscale:8080/
  db_path: /data/db.sqlite
  api_key_file: /run/secrets/key
  timeout: 3s
`,
		"/run/secrets/key": "file-key\n",
	}
	c, err := load("/etc/hs-panel/config.yaml", env(map[string]string{"HS_PANEL_API_KEY": "env-key"}), files.read)
	if err != nil {
		t.Fatal(err)
	}
	h := c.Headscale
	if h.GRPCAddr != "headscale:50443" || !h.GRPCInsecure || h.URL != "http://headscale:8080" ||
		h.DBPath != "/data/db.sqlite" || h.Timeout.Std() != 3*time.Second {
		t.Fatalf("YAML not applied: %+v", h)
	}
	if h.APIKey != "file-key" {
		t.Fatalf("key file must win over env and be trimmed, got %q", h.APIKey)
	}
}

func TestEnvOverridesYAML(t *testing.T) {
	files := fakeFS{"/c.yaml": "headscale:\n  grpc_addr: a:1\n"}
	c, err := load("/c.yaml", env(map[string]string{"HS_PANEL_GRPC_ADDR": "b:2", "HS_PANEL_API_KEY": "k"}), files.read)
	if err != nil {
		t.Fatal(err)
	}
	if c.Headscale.GRPCAddr != "b:2" {
		t.Fatalf("env override ignored: %s", c.Headscale.GRPCAddr)
	}
}

func TestEmptyYAMLIsDefaults(t *testing.T) {
	if _, err := load("/c.yaml", env(map[string]string{"HS_PANEL_API_KEY": "k"}), fakeFS{"/c.yaml": ""}.read); err != nil {
		t.Fatal(err)
	}
}

func TestUnknownFieldRejected(t *testing.T) {
	files := fakeFS{"/c.yaml": "headscale:\n  grpc_adr: typo:1\n"}
	if _, err := load("/c.yaml", env(map[string]string{"HS_PANEL_API_KEY": "k"}), files.read); err == nil {
		t.Fatal("typo in config key was accepted")
	}
}

func TestAPIKeyNotAcceptedFromYAML(t *testing.T) {
	files := fakeFS{"/c.yaml": "headscale:\n  api_key: inline\n"}
	if _, err := load("/c.yaml", env(nil), files.read); err == nil {
		t.Fatal("inline api_key in YAML must be rejected")
	}
}

func TestMissingKey(t *testing.T) {
	if _, err := load("", env(nil), fakeFS{}.read); err == nil {
		t.Fatal("expected error without API key")
	}
}

func TestMissingKeyFile(t *testing.T) {
	_, err := load("", env(map[string]string{"HS_PANEL_API_KEY_FILE": "/nope"}), fakeFS{}.read)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("want ErrNotExist, got %v", err)
	}
}

func TestBadDuration(t *testing.T) {
	files := fakeFS{"/c.yaml": "headscale:\n  timeout: soon\n"}
	if _, err := load("/c.yaml", env(map[string]string{"HS_PANEL_API_KEY": "k"}), files.read); err == nil {
		t.Fatal("bad duration accepted")
	}
}

func TestStringMasksSecret(t *testing.T) {
	c, err := load("", env(map[string]string{"HS_PANEL_API_KEY": "very-secret-123"}), fakeFS{}.read)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(c.String(), "very-secret-123") {
		t.Fatal("String() leaks the API key")
	}
}
