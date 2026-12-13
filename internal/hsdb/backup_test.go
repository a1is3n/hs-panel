package hsdb

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestBackupIncludesWALAndIsPrivate(t *testing.T) {
	ctx := context.Background()
	path := fixture(t)
	// A writer keeps the database open with a change still in the WAL, as a
	// running Headscale would.
	w, err := sql.Open("sqlite", "file:"+path+"?_pragma=wal_autocheckpoint(0)")
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := w.Exec(`INSERT INTO nodes (hostname) VALUES ('node-c')`); err != nil {
		t.Fatal(err)
	}

	d, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	dir := filepath.Join(t.TempDir(), "backups")
	got, err := d.Backup(ctx, dir, time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(got) != "headscale-20300102-030405.000.sqlite" {
		t.Fatalf("name: %s", got)
	}
	st, err := os.Stat(got)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("mode: %v %v", st.Mode(), err)
	}
	if di, _ := os.Stat(dir); di.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode: %v", di.Mode())
	}
	b, err := Open(ctx, got)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if n, err := b.NodeCount(ctx); err != nil || n != 3 {
		t.Fatalf("backup has %d nodes (%v), want 3 including the WAL change", n, err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.partial")); len(left) != 0 {
		t.Fatalf("partial files left: %v", left)
	}
	// The source is still read-only and unchanged.
	if n, _ := d.NodeCount(ctx); n != 3 {
		t.Fatalf("source changed: %d", n)
	}
}

func TestPruneBackups(t *testing.T) {
	dir := t.TempDir()
	names := []string{
		"headscale-20300101-000000.000.sqlite", "headscale-20300103-000000.000.sqlite",
		"headscale-20300102-000000.000.sqlite", "notes.txt", "other.sqlite",
	}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	removed, err := PruneBackups(dir, 2)
	if err != nil || !slices.Equal(removed, []string{"headscale-20300101-000000.000.sqlite"}) {
		t.Fatalf("removed %v %v", removed, err)
	}
	left, _ := os.ReadDir(dir)
	if len(left) != 4 {
		t.Fatalf("left: %v", left)
	}
}
