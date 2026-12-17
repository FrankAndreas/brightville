package db

import (
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Backup writes a consistent copy of the database at path to dest, or to out when dest is "-": SQLite's VACUUM INTO,
// which reads one snapshot while the server may go on writing (the update script's backup). The database is opened
// read-only and must exist; the copy is made beside dest (in the temporary folder for "-") first, so dest is either the
// whole copy or untouched.
func Backup(path, dest string, out io.Writer) error {
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	dir := os.TempDir()
	if dest != "-" {
		dir = filepath.Dir(dest)
	}
	tmp, err := os.MkdirTemp(dir, ".brightville-backup-")
	if err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	defer os.RemoveAll(tmp)
	copyPath := filepath.Join(tmp, "brightville.db")

	conn, err := sql.Open("sqlite3", "file:"+path+"?mode=ro&_busy_timeout=5000")
	if err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	defer conn.Close()
	if _, err := conn.Exec("VACUUM INTO ?", copyPath); err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	if err := quickCheck(copyPath); err != nil {
		return fmt.Errorf("backup: the copy is damaged: %w", err)
	}
	if dest != "-" {
		if err := os.Rename(copyPath, dest); err != nil {
			return fmt.Errorf("backup: %w", err)
		}
		return nil
	}
	f, err := os.Open(copyPath)
	if err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	defer f.Close()
	if _, err := io.Copy(out, f); err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	return nil
}

// quickCheck runs PRAGMA quick_check on the database file at path (as the update script's Python backup does), so a
// damaged database never becomes the "good" nightly backup.
func quickCheck(path string) error {
	conn, err := sql.Open("sqlite3", "file:"+path+"?mode=ro")
	if err != nil {
		return err
	}
	defer conn.Close()
	var found string
	if err := conn.QueryRow("PRAGMA quick_check(1)").Scan(&found); err != nil {
		return err
	}
	if found != "ok" {
		return fmt.Errorf("%s", found)
	}
	return nil
}
