package db

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// withData is a database of DATA_DIR in "hub" mode with a player called Lena; it returns its file.
func withData(t *testing.T) string {
	t.Helper()
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("DATABASE_URL", "")
	conn := connect(t)
	if _, err := ClaimMode(context.Background(), conn, "hub"); err != nil {
		t.Fatal(err)
	}
	exec(t, conn, "INSERT INTO people (id, name, role) VALUES (1, 'Lena', 'child')")
	conn.Close() // the server is stopped for a restore
	path, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func exec(t *testing.T, conn *sql.DB, statement string) {
	t.Helper()
	if _, err := conn.Exec(statement); err != nil {
		t.Fatal(err)
	}
}

// nameIn reads the person's name from the database file, read-only.
func nameIn(t *testing.T, path string) string {
	t.Helper()
	conn, err := sql.Open("sqlite3", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var name string
	if err := conn.QueryRow("SELECT name FROM people").Scan(&name); err != nil {
		t.Fatal(err)
	}
	return name
}

func inode(t *testing.T, path string) uint64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Sys().(*syscall.Stat_t).Ino
}

// backedUp is a database with Lena, her backup, and then her name changed to Mia.
func backedUp(t *testing.T) (path string, backup []byte) {
	t.Helper()
	path = withData(t)
	var buf bytes.Buffer
	if err := Backup(path, "-", &buf); err != nil {
		t.Fatal(err)
	}
	conn, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	exec(t, conn, "UPDATE people SET name = 'Mia'")
	return path, buf.Bytes()
}

func TestBackupToAFileHasTheSameRows(t *testing.T) {
	path := withData(t)
	out := filepath.Join(t.TempDir(), "backup.db")
	if err := Backup(path, out, nil); err != nil {
		t.Fatal(err)
	}
	if name := nameIn(t, out); name != "Lena" {
		t.Errorf("the backup has %q", name)
	}
}

func TestBackupToStdoutIsAWholeSQLiteFileAndLeavesTheDatabaseAlone(t *testing.T) {
	path := withData(t)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := Backup(path, "-", &buf); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(buf.Bytes(), []byte("SQLite format 3\x00")) {
		t.Fatalf("not an SQLite file: %q", buf.Bytes()[:min(16, buf.Len())])
	}
	copyPath := filepath.Join(t.TempDir(), "from-stdout.db")
	if err := os.WriteFile(copyPath, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if name := nameIn(t, copyPath); name != "Lena" {
		t.Errorf("the backup has %q", name)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, before) {
		t.Errorf("the database changed: %v", err)
	}
}

func TestBackupOfAMissingDatabaseFailsAndCreatesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "none.db")
	var buf bytes.Buffer
	if err := Backup(path, "-", &buf); err == nil {
		t.Error("no error")
	}
	if buf.Len() != 0 {
		t.Errorf("wrote %d bytes", buf.Len())
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the backup made the database")
	}
}

func TestRestorePutsABackupBackIntoTheSameFile(t *testing.T) {
	path, backup := backedUp(t)
	before := inode(t, path)
	if err := Restore(path, "-", bytes.NewReader(backup)); err != nil {
		t.Fatal(err)
	}
	if name := nameIn(t, path); name != "Lena" {
		t.Errorf("the person is %q", name)
	}
	if after := inode(t, path); after != before {
		t.Errorf("inode %d, was %d: the file must keep its owner", after, before)
	}
}

func TestRestoreFromAFileLeavesTheFileAlone(t *testing.T) {
	path, backup := backedUp(t)
	src := filepath.Join(t.TempDir(), "backup.db")
	if err := os.WriteFile(src, backup, 0o400); err != nil {
		t.Fatal(err)
	}
	if err := Restore(path, src, nil); err != nil {
		t.Fatal(err)
	}
	if name := nameIn(t, path); name != "Lena" {
		t.Errorf("the person is %q", name)
	}
	if after, err := os.ReadFile(src); err != nil || !bytes.Equal(after, backup) {
		t.Errorf("the backup changed: %v", err)
	}
	if err := Restore(path, src+".none", nil); err == nil {
		t.Error("a missing backup was restored")
	}
}

// databaseWith is the file of an SQLite database made by these statements.
func databaseWith(t *testing.T, statements ...string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "other.db")
	conn, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range statements {
		exec(t, conn, s)
	}
	conn.Close()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func TestRestoreRefusesWhatIsNotABrightvilleDatabase(t *testing.T) {
	path, backup := backedUp(t)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cut := backup[:len(backup)/2]
	newer := databaseWith(t, "CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)",
		"INSERT INTO settings VALUES ('mode', 'hub')", "PRAGMA user_version = 9999")
	for name, content := range map[string][]byte{
		"empty":      nil,
		"text":       []byte("not a database at all, but longer than the magic number"),
		"cut off":    cut,
		"no tables":  databaseWith(t, "CREATE TABLE other (id INTEGER)"),
		"no mode":    databaseWith(t, "CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)"),
		"newer than": newer,
	} {
		err := Restore(path, "-", bytes.NewReader(content))
		if err == nil {
			t.Errorf("%s: no error", name)
		}
		if name == "newer than" && err != nil && !strings.Contains(err.Error(), "newer") {
			t.Errorf("%s: %v", name, err)
		}
		if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, before) {
			t.Errorf("%s: the database changed (%v)", name, err)
		}
	}
	if name := nameIn(t, path); name != "Mia" {
		t.Errorf("the person is %q", name)
	}
}

func TestRestoreReplacesADamagedDatabaseAndKeepsACopy(t *testing.T) {
	path, backup := backedUp(t)
	// Only the file is left, as after a disk fault
	if err := os.WriteFile(path, bytes.Repeat([]byte("garbage "), 1024), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		os.Remove(path + suffix)
	}
	if err := Restore(path, "-", bytes.NewReader(backup)); err != nil {
		t.Fatal(err)
	}
	if name := nameIn(t, path); name != "Lena" {
		t.Errorf("the person is %q", name)
	}
	kept, _ := filepath.Glob(path + ".damaged-*")
	if len(kept) != 1 {
		t.Fatalf("copies of the damaged database: %v", kept)
	}
	if content, err := os.ReadFile(kept[0]); err != nil || !bytes.HasPrefix(content, []byte("garbage ")) {
		t.Errorf("the kept copy is not the damaged file (%v)", err)
	}
}

func TestQuickCheckRefusesADamagedCopy(t *testing.T) {
	path := withData(t)
	if err := quickCheck(path); err != nil {
		t.Fatalf("a good database: %v", err)
	}
	damaged := filepath.Join(t.TempDir(), "damaged.db")
	if err := os.WriteFile(damaged, bytes.Repeat([]byte("garbage "), 1024), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := quickCheck(damaged); err == nil {
		t.Error("a damaged file passed")
	}
}
