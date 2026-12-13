// Package config loads hs-panel settings from a YAML file plus environment
// overrides.
//
// Secrets (the Headscale API key) are read from a file or the environment,
// never from the YAML file itself, and are masked by String().
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// EnvPrefix is the prefix of every environment variable hs-panel reads.
const EnvPrefix = "HS_PANEL_"

// Config is the panel configuration.
type Config struct {
	// Listen is the panel's HTTP listen address.
	Listen string `yaml:"listen"`
	// Headscale holds how the panel reaches Headscale.
	Headscale Headscale `yaml:"headscale"`
}

// Headscale describes the Headscale instance the panel talks to.
type Headscale struct {
	// GRPCAddr is the Headscale gRPC address (host:port).
	GRPCAddr string `yaml:"grpc_addr"`
	// GRPCInsecure disables TLS for gRPC. Only for a private docker network or localhost.
	GRPCInsecure bool `yaml:"grpc_insecure"`
	// URL is Headscale's HTTP base URL, used for /health and /version. Optional.
	URL string `yaml:"url"`
	// DBPath is Headscale's SQLite database. Optional; it is only ever opened read-only.
	DBPath string `yaml:"db_path"`
	// APIKeyFile is a file holding the Headscale API key.
	APIKeyFile string `yaml:"api_key_file"`
	// Timeout bounds a single call to Headscale.
	Timeout Duration `yaml:"timeout"`

	// APIKey is the resolved API key. It is a secret and never comes from YAML.
	APIKey string `yaml:"-"`
}

// Duration is a time.Duration that unmarshals from strings like "10s".
type Duration time.Duration

// UnmarshalYAML implements yaml.Unmarshaler.
func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	v, err := time.ParseDuration(n.Value)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", n.Value, err)
	}
	*d = Duration(v)
	return nil
}

// Std returns the value as a time.Duration.
func (d Duration) Std() time.Duration { return time.Duration(d) }

// Default returns the built-in defaults.
func Default() Config {
	return Config{
		Listen: "127.0.0.1:8480",
		Headscale: Headscale{
			GRPCAddr: "127.0.0.1:50443",
			Timeout:  Duration(10 * time.Second),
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
	if v := env("GRPC_ADDR"); v != "" {
		c.Headscale.GRPCAddr = v
	}
	if v := env("API_KEY_FILE"); v != "" {
		c.Headscale.APIKeyFile = v
	}
	c.Headscale.URL = strings.TrimRight(c.Headscale.URL, "/")

	switch {
	case c.Headscale.APIKeyFile != "":
		b, err := readFile(c.Headscale.APIKeyFile)
		if err != nil {
			// Only the path is reported, never content.
			return nil, fmt.Errorf("read API key file %s: %w", c.Headscale.APIKeyFile, err)
		}
		c.Headscale.APIKey = strings.TrimSpace(string(b))
	default:
		c.Headscale.APIKey = env("API_KEY")
	}

	if err := c.validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func (c *Config) validate() error {
	var errs []error
	if c.Listen == "" {
		errs = append(errs, errors.New("listen is empty"))
	}
	if c.Headscale.GRPCAddr == "" {
		errs = append(errs, errors.New("headscale.grpc_addr is empty"))
	}
	if c.Headscale.APIKey == "" {
		errs = append(errs, errors.New("no Headscale API key: set headscale.api_key_file, "+EnvPrefix+"API_KEY_FILE or "+EnvPrefix+"API_KEY"))
	}
	if c.Headscale.Timeout <= 0 {
		errs = append(errs, errors.New("headscale.timeout must be positive"))
	}
	return errors.Join(errs...)
}

// String summarises the config with secrets masked; safe to log.
func (c *Config) String() string {
	key := "(unset)"
	if c.Headscale.APIKey != "" {
		key = "***"
	}
	return fmt.Sprintf("listen=%s grpc=%s insecure=%t url=%q db=%q api_key=%s timeout=%s",
		c.Listen, c.Headscale.GRPCAddr, c.Headscale.GRPCInsecure, c.Headscale.URL,
		c.Headscale.DBPath, key, c.Headscale.Timeout.Std())
}
