package hsdb

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "db.sqlite")
	w, err := sql.Open("sqlite", "file:"+p)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for _, q := range []string{
		`PRAGMA journal_mode=WAL`,
		`CREATE TABLE nodes (id INTEGER PRIMARY KEY, hostname TEXT)`,
		`INSERT INTO nodes (hostname) VALUES ('node-a'), ('node-b')`,
	} {
		if _, err := w.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func TestOpenReadsData(t *testing.T) {
	d, err := Open(context.Background(), fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	n, err := d.NodeCount(context.Background())
	if err != nil || n != 2 {
		t.Fatalf("NodeCount = %d, %v", n, err)
	}
}

// The core safety guarantee: the panel cannot write to Headscale's database.
func TestWritesAreRejected(t *testing.T) {
	d, err := Open(context.Background(), fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for _, q := range []string{
		`INSERT INTO nodes (hostname) VALUES ('evil')`,
		`UPDATE nodes SET hostname='x'`,
		`DELETE FROM nodes`,
		`CREATE TABLE t (x)`,
	} {
		if _, err := d.db.Exec(q); err == nil {
			t.Fatalf("write succeeded on read-only handle: %s", q)
		}
	}
	if n, _ := d.NodeCount(context.Background()); n != 2 {
		t.Fatalf("data changed: %d nodes", n)
	}
}

func TestRejectsNonHeadscaleDB(t *testing.T) {
	p := filepath.Join(t.TempDir(), "other.sqlite")
	w, _ := sql.Open("sqlite", "file:"+p)
	_, _ = w.Exec(`CREATE TABLE something (x)`)
	_ = w.Close()
	if _, err := Open(context.Background(), p); err == nil {
		t.Fatal("non-Headscale database accepted")
	}
}

func TestMissingFile(t *testing.T) {
	if _, err := Open(context.Background(), filepath.Join(t.TempDir(), "missing.sqlite")); err == nil {
		t.Fatal("missing file accepted (mode=ro must not create it)")
	}
}
