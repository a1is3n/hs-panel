package hsdb

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"modernc.org/sqlite"
)

// BackupPrefix starts the file name of every backup the panel writes.
const BackupPrefix = "headscale-"

// Backup copies the whole database into a new file in dir with SQLite's
// online backup API, reading through the read-only handle: Headscale keeps
// running and the copy is consistent. The file is created with mode 0600
// (it holds Headscale's keys). It returns the file's path.
func (d *DB) Backup(ctx context.Context, dir string, now time.Time) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("hsdb: backup dir: %w", err)
	}
	name := BackupPrefix + now.UTC().Format("20060102-150405.000") + ".sqlite"
	final := filepath.Join(dir, name)
	tmp := final + ".partial"
	// Create the file first so SQLite inherits a private mode.
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", fmt.Errorf("hsdb: backup: %w", err)
	}
	_ = f.Close()

	conn, err := d.db.Conn(ctx)
	if err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("hsdb: backup: %w", err)
	}
	defer conn.Close()
	err = conn.Raw(func(dc any) error {
		b, ok := dc.(interface {
			NewBackup(string) (*sqlite.Backup, error)
		})
		if !ok {
			return errors.New("driver does not support backups")
		}
		bk, err := b.NewBackup("file:" + (&url.URL{Path: tmp}).EscapedPath())
		if err != nil {
			return err
		}
		if _, err := bk.Step(-1); err != nil {
			_ = bk.Finish()
			return err
		}
		return bk.Finish()
	})
	if err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("hsdb: backup: %w", err)
	}
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("hsdb: backup: %w", err)
	}
	return final, nil
}

// PruneBackups keeps the newest keep backups in dir and removes older ones.
// Only files written by Backup are considered.
func PruneBackups(dir string, keep int) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("hsdb: prune backups: %w", err)
	}
	var names []string
	for _, e := range entries {
		n := e.Name()
		if e.Type().IsRegular() && strings.HasPrefix(n, BackupPrefix) && strings.HasSuffix(n, ".sqlite") {
			names = append(names, n)
		}
	}
	slices.Sort(names) // the timestamp in the name sorts chronologically
	var removed []string
	for len(names) > keep {
		p := filepath.Join(dir, names[0])
		if err := os.Remove(p); err != nil {
			return removed, fmt.Errorf("hsdb: prune backups: %w", err)
		}
		removed = append(removed, names[0])
		names = names[1:]
	}
	return removed, nil
}
