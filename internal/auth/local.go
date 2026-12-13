package auth

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/crypto/bcrypt"
	"gopkg.in/yaml.v3"
)

// LocalUser is one entry of the local users file.
type LocalUser struct {
	Username     string   `yaml:"username"`
	DisplayName  string   `yaml:"display_name"`
	Email        string   `yaml:"email"`
	PasswordHash string   `yaml:"password_hash"` // bcrypt
	Groups       []string `yaml:"groups"`
	Disabled     bool     `yaml:"disabled"`
}

// Local authenticates against a static list of users with bcrypt hashes.
// Intended for development, small installations and break-glass access.
type Local struct {
	users map[string]LocalUser // key: lower-case username
}

// dummyHash is compared against when the user does not exist, so unknown and
// known users take the same time to reject.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("hs-panel-dummy"), bcrypt.DefaultCost)

// MinBcryptCost is the lowest accepted bcrypt cost in a users file.
const MinBcryptCost = 10

// LoadLocal reads a users file:
//
//	users:
//	  - username: admin
//	    password_hash: $2a$12$...
//	    groups: [admins]
func LoadLocal(path string) (*Local, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("local users: %w", err)
	}
	var f struct {
		Users []LocalUser `yaml:"users"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("local users %s: %w", path, err)
	}
	return NewLocal(f.Users)
}

// NewLocal validates users and builds the provider.
func NewLocal(users []LocalUser) (*Local, error) {
	l := &Local{users: map[string]LocalUser{}}
	for i, u := range users {
		key := strings.ToLower(u.Username)
		if key == "" {
			return nil, fmt.Errorf("local users: entry %d has no username", i)
		}
		if _, dup := l.users[key]; dup {
			return nil, fmt.Errorf("local users: duplicate username %q", u.Username)
		}
		cost, err := bcrypt.Cost([]byte(u.PasswordHash))
		if err != nil {
			return nil, fmt.Errorf("local users: %q: password_hash is not a bcrypt hash", u.Username)
		}
		if cost < MinBcryptCost {
			return nil, fmt.Errorf("local users: %q: bcrypt cost %d below %d", u.Username, cost, MinBcryptCost)
		}
		l.users[key] = u
	}
	return l, nil
}

// HashPassword returns a bcrypt hash suitable for the users file.
func HashPassword(password string) (string, error) {
	if len(password) < 12 {
		return "", errors.New("password must be at least 12 characters")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	return string(h), err
}

// Name implements Provider.
func (l *Local) Name() string { return "local" }

// Authenticate implements Provider.
func (l *Local) Authenticate(_ context.Context, username, password string) (*Identity, error) {
	if err := ValidateInput(username, password); err != nil {
		return nil, err
	}
	u, ok := l.users[strings.ToLower(username)]
	hash := []byte(u.PasswordHash)
	if !ok {
		hash = dummyHash
	}
	match := bcrypt.CompareHashAndPassword(hash, []byte(password)) == nil
	if !ok || !match || u.Disabled {
		return nil, ErrInvalidCredentials
	}
	name := u.DisplayName
	if name == "" {
		name = u.Username
	}
	return &Identity{Username: u.Username, DisplayName: name, Email: u.Email, Groups: u.Groups}, nil
}
