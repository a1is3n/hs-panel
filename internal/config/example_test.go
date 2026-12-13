package config

import (
	"os"
	"testing"
)

// The shipped example must stay loadable.
func TestExampleConfigParses(t *testing.T) {
	b, err := os.ReadFile("../../config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	files := fakeFS{
		"/c.yaml":                         string(b),
		"/run/secrets/headscale_api_key":  "k",
		"/run/secrets/ldap_bind_password": "p",
	}
	if _, err := load("/c.yaml", env(nil), files.read); err != nil {
		t.Fatal(err)
	}
}
