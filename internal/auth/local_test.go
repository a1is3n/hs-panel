package auth

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func hash(t *testing.T, pw string) string {
	t.Helper()
	h, err := bcrypt.GenerateFromPassword([]byte(pw), MinBcryptCost)
	if err != nil {
		t.Fatal(err)
	}
	return string(h)
}

func TestLocal(t *testing.T) {
	l, err := NewLocal([]LocalUser{
		{Username: "Admin", PasswordHash: hash(t, "admin-password"), Groups: []string{"admins"}},
		{Username: "gone", PasswordHash: hash(t, "gone-password"), Disabled: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	id, err := l.Authenticate(context.Background(), "admin", "admin-password")
	if err != nil {
		t.Fatal(err)
	}
	if id.Username != "Admin" || id.DisplayName != "Admin" || (RoleMap{Admin: []string{"admins"}}).Resolve(id.Groups) != RoleAdmin {
		t.Fatalf("identity: %+v", id)
	}
	for _, c := range [][2]string{{"admin", "wrong"}, {"nobody", "x"}, {"gone", "gone-password"}, {"admin", ""}} {
		if _, err := l.Authenticate(context.Background(), c[0], c[1]); !errors.Is(err, ErrInvalidCredentials) {
			t.Errorf("%v: want ErrInvalidCredentials, got %v", c, err)
		}
	}
}

func TestNewLocalValidates(t *testing.T) {
	weak, _ := bcrypt.GenerateFromPassword([]byte("x"), bcrypt.MinCost)
	bad := [][]LocalUser{
		{{Username: "", PasswordHash: hash(t, "p")}},
		{{Username: "a", PasswordHash: "plaintext"}},
		{{Username: "a", PasswordHash: string(weak)}},
		{{Username: "a", PasswordHash: hash(t, "p")}, {Username: "A", PasswordHash: hash(t, "q")}},
	}
	for i, users := range bad {
		if _, err := NewLocal(users); err == nil {
			t.Errorf("case %d accepted", i)
		}
	}
}

func TestLoadLocalFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "users.yaml")
	body := "users:\n  - username: viewer\n    password_hash: '" + hash(t, "viewer-password") + "'\n    groups: [viewers]\n"
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := LoadLocal(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Authenticate(context.Background(), "viewer", "viewer-password"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("users:\n  - username: x\n    password: plain\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadLocal(p); err == nil {
		t.Fatal("unknown field (plain password) accepted")
	}
}

func TestHashPassword(t *testing.T) {
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("short password accepted")
	}
	h, err := HashPassword("a long enough password")
	if err != nil || bcrypt.CompareHashAndPassword([]byte(h), []byte("a long enough password")) != nil {
		t.Fatal("hash does not verify")
	}
}
