package db

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// connect is db.connect() of the Python backend: the database of DATA_DIR / DATABASE_URL, brought up to date.
func connect(t *testing.T) *sql.DB {
	t.Helper()
	path, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := Setup(conn); err != nil {
		t.Fatal(err)
	}
	return conn
}

// older makes the database of DATA_DIR as it was after the first `steps` migrations, with user_version `version`.
func older(t *testing.T, dir string, steps int, version int) *sql.DB {
	t.Helper()
	old, err := sql.Open("sqlite3", filepath.Join(dir, "brightville.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range Steps()[:steps] {
		if _, err := old.Exec(step); err != nil {
			t.Fatal(err)
		}
	}
	return old
}

func TestTheGoalDaysFromBeforeTheyWereKeptAreWrittenDownOnce(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	t.Setenv("DATABASE_URL", "")
	old := older(t, dir, 5, 5)
	// Mia (goal 3): three visits on the 10th, one on the 11th. Ben (no row in players: the default 2): two on the 10th
	if _, err := old.Exec("INSERT INTO players (person_id, daily_goal) VALUES (2, 3)"); err != nil {
		t.Fatal(err)
	}
	visits := [][2]string{{"2", "10"}, {"2", "10"}, {"2", "10"}, {"2", "11"}, {"3", "10"}, {"3", "10"}}
	for i, visit := range visits {
		if _, err := old.Exec(
			"INSERT INTO events (person_id, key, kind, building, stars, at) VALUES (?, ?, 'visit', 'school', 3, ?)",
			visit[0], fmt.Sprintf("k%d", i), "2026-11-"+visit[1]+"T16:00:00+01:00"); err != nil {
			t.Fatal(err)
		}
	}
	// A round bought is no learning visit
	if _, err := old.Exec(
		"INSERT INTO events (person_id, key, kind, building, stars, at) VALUES (2, 'p', 'play', 'arcade', -3, ?)",
		"2026-11-11T17:00:00+01:00"); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec("PRAGMA user_version = 5"); err != nil {
		t.Fatal(err)
	}
	old.Close()

	conn := connect(t)
	rows, err := conn.Query("SELECT person_id, day, goal FROM goal_days ORDER BY person_id, day")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var person, goal int
		var day string
		if err := rows.Scan(&person, &day, &goal); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%d %s %d", person, day, goal))
	}
	if want := []string{"2 2026-11-10 3", "3 2026-11-10 2"}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("goal_days = %v, want %v", got, want)
	}
}

func TestAMigrationIsSplitWhereSqliteSaysAStatementEnds(t *testing.T) {
	script := `
CREATE TABLE a (x TEXT DEFAULT 'semi;colon'); CREATE TABLE b (y INTEGER);
CREATE TRIGGER t AFTER INSERT ON a BEGIN
    INSERT INTO b (y) VALUES (1);
END;
`
	found, err := Statements(script)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, s := range found {
		kinds = append(kinds, strings.Fields(s)[1])
	}
	if strings.Join(kinds, " ") != "TABLE TABLE TRIGGER" {
		t.Errorf("statements: %v", kinds)
	}
	if !strings.Contains(found[0], "'semi;colon'") {
		t.Errorf("the first statement lost its string: %s", found[0])
	}
	if _, err := Statements("CREATE TABLE c (z TEXT)"); err == nil {
		t.Error("a migration that ends in the middle of a statement was accepted")
	}
}

func TestADatabaseFromStage4IsBroughtUpToDateAndKeepsEverything(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	t.Setenv("DATABASE_URL", "")
	old := older(t, dir, 1, 1)
	if _, err := old.Exec("INSERT INTO players (person_id, stars) VALUES (2, 41)"); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec("PRAGMA user_version = 1"); err != nil {
		t.Fatal(err)
	}
	old.Close()

	conn := connect(t)
	var version, stars, films int
	if err := conn.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != Version {
		t.Errorf("user_version = %d (%v), want %d", version, err, Version)
	}
	if err := conn.QueryRow("SELECT stars FROM players WHERE person_id = 2").Scan(&stars); err != nil || stars != 41 {
		t.Errorf("stars = %d (%v), want 41", stars, err)
	}
	if err := conn.QueryRow("SELECT COUNT(*) FROM films").Scan(&films); err != nil || films != 0 {
		t.Errorf("films = %d (%v), want 0", films, err)
	}
	conn.Close()
	// A second start changes nothing
	again := connect(t)
	if err := again.QueryRow("SELECT stars FROM players WHERE person_id = 2").Scan(&stars); err != nil || stars != 41 {
		t.Errorf("stars after the second start = %d (%v), want 41", stars, err)
	}
}

// The schema a new database gets is what Python makes of the same steps: testdata/schema.golden is the sqlite_master
// of a database made by the Python backend (db.connect()), with its user_version.
func TestANewDatabaseHasExactlyTheSchemaPythonMakes(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("DATABASE_URL", "")
	conn := connect(t)
	rows, err := conn.Query("SELECT type, name, tbl_name, sql FROM sqlite_master ORDER BY type, name")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out strings.Builder
	for rows.Next() {
		var kind, name, table string
		var text sql.NullString
		if err := rows.Scan(&kind, &name, &table, &text); err != nil {
			t.Fatal(err)
		}
		value := "NULL"
		if text.Valid {
			value = text.String
		}
		fmt.Fprintf(&out, "-- %s %s on %s\n%s\n", kind, name, table, value)
	}
	var version int
	if err := conn.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(&out, "-- user_version %d\n", version)
	want, err := os.ReadFile("testdata/schema.golden")
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != string(want) {
		t.Errorf("the schema differs from Python's:\n%s\n--- want\n%s", out.String(), want)
	}
}

func TestADatabaseIsInWriteAheadMode(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("DATABASE_URL", "")
	conn := connect(t)
	var mode string
	if err := conn.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Errorf("journal_mode = %q (%v), want wal", mode, err)
	}
}

func TestADatabaseFromANewerBackendIsRefused(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	t.Setenv("DATABASE_URL", "")
	conn := connect(t)
	if _, err := conn.Exec(fmt.Sprintf("PRAGMA user_version = %d", Version+1)); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	path, _ := Path()
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	err = Setup(again)
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("%d", Version+1)) {
		t.Fatalf("Setup of a newer database: %v", err)
	}
	var version int
	if err := again.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != Version+1 {
		t.Errorf("the refused database was changed: user_version = %d (%v)", version, err)
	}
}

func TestTheDatabaseCanBeNamedAsInTheOtherFamilyApps(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATABASE_URL", "sqlite:///"+dir+"/other/game.db")
	path, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(dir, "other", "game.db") {
		t.Errorf("Path() = %s", path)
	}
	if info, err := os.Stat(filepath.Dir(path)); err != nil || !info.IsDir() {
		t.Errorf("the folder of the database was not made: %v", err)
	}
}

func TestWithoutADatabaseUrlTheDatabaseIsBrightvilleDbInTheDataFolder(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATABASE_URL", "")
	t.Setenv("DATA_DIR", filepath.Join(dir, "d"))
	path, err := Path()
	if err != nil || path != filepath.Join(dir, "d", "brightville.db") {
		t.Errorf("Path() = %s (%v)", path, err)
	}
	// Not a sqlite:/// URL: the folder, as in Python
	t.Setenv("DATABASE_URL", "postgres://x")
	if path, err = Path(); err != nil || path != filepath.Join(dir, "d", "brightville.db") {
		t.Errorf("Path() with a foreign URL = %s (%v)", path, err)
	}
	// Relative to the working directory
	t.Setenv("DATABASE_URL", "sqlite:///./data/brightville.db")
	if path, err = Path(); err != nil || path != "data/brightville.db" {
		t.Errorf("Path() relative = %s (%v)", path, err)
	}
}

func TestTheModeIsNotedOnceAndTheFirstOneStays(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("DATABASE_URL", "")
	conn := connect(t)
	for _, step := range []struct{ ask, made string }{
		{"local", "local"}, {"hub", "local"}, {"local", "local"},
	} {
		made, err := ClaimMode(context.Background(), conn, step.ask)
		if err != nil || made != step.made {
			t.Errorf("ClaimMode(%s) = %s (%v), want %s", step.ask, made, err, step.made)
		}
	}
}

// tests/test_wardrobe.py: test_migration_notes_savings
func TestMigrationNotesSavings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	t.Setenv("DATABASE_URL", "")
	old := older(t, dir, 6, 6)
	if _, err := old.Exec("INSERT INTO players (person_id, stars) VALUES (2, 140)"); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec("PRAGMA user_version = 6"); err != nil {
		t.Fatal(err)
	}
	old.Close()
	conn := connect(t)
	var savings int
	if err := conn.QueryRow("SELECT savings FROM players WHERE person_id = 2").Scan(&savings); err != nil || savings != 140 {
		t.Errorf("savings = %d (%v), want 140", savings, err)
	}
}

// tests/test_room.py: test_migration_adds_the_tables
func TestMigrationAddsTheTables(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	t.Setenv("DATABASE_URL", "")
	old := older(t, dir, 7, 7)
	if _, err := old.Exec("PRAGMA user_version = 7"); err != nil {
		t.Fatal(err)
	}
	old.Close()
	conn := connect(t)
	rows, err := conn.Query("SELECT name FROM sqlite_master WHERE type = 'table'")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	tables := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables[name] = true
	}
	if !tables["furniture"] || !tables["rooms"] {
		t.Errorf("tables: %v", tables)
	}
}

// stepsUpToDatesProgress is the number of steps up to the one that makes dates_progress (the films level came before it).
func stepsUpToDatesProgress(t *testing.T) int {
	t.Helper()
	for i, step := range Steps() {
		if strings.Contains(step, "CREATE TABLE dates_progress") {
			return i + 1
		}
	}
	t.Fatal("no step makes dates_progress")
	return 0
}

func TestTheMigrationKeepsExistingFilmsAsKindergarten(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	t.Setenv("DATABASE_URL", "")
	version := stepsUpToDatesProgress(t)
	old := older(t, dir, version, version)
	if _, err := old.Exec("INSERT INTO films (id, youtube_id, title) VALUES (5, 'aaaaaaaaaaa', 'Tiere'), (9, 'bbbbbbbbbbb', 'Lieder')"); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(fmt.Sprintf("PRAGMA user_version = %d", version)); err != nil {
		t.Fatal(err)
	}
	old.Close()
	conn := connect(t)
	rows, err := conn.Query("SELECT id, youtube_id, title, level FROM films ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var id int
		var youtube, title, level string
		if err := rows.Scan(&id, &youtube, &title, &level); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%d %s %s %s", id, youtube, title, level))
	}
	if want := "5 aaaaaaaaaaa Tiere kindergarten|9 bbbbbbbbbbb Lieder kindergarten"; strings.Join(got, "|") != want {
		t.Errorf("films %q, want %q", strings.Join(got, "|"), want)
	}
}

func TestTheMigrationNeverGivesADeletedFilmIdAgain(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	t.Setenv("DATABASE_URL", "")
	version := stepsUpToDatesProgress(t)
	old := older(t, dir, version, version)
	for i := 1; i <= 5; i++ {
		if _, err := old.Exec("INSERT INTO films (youtube_id, title) VALUES (?, '')", fmt.Sprintf("%011d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := old.Exec("DELETE FROM films WHERE id >= 4"); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(fmt.Sprintf("PRAGMA user_version = %d", version)); err != nil {
		t.Fatal(err)
	}
	old.Close()
	conn := connect(t)
	// What films.Add does: the next id is the counter's
	result, err := conn.Exec("INSERT INTO films (youtube_id, title, level) VALUES ('zzzzzzzzzzz', 'Neu', 'kindergarten')")
	if err != nil {
		t.Fatal(err)
	}
	if id, _ := result.LastInsertId(); id != 6 {
		t.Errorf("the new film has id %d, want 6", id)
	}
}

// tests/test_writing.py: test_migration_keeps_existing_write_keys_for_their_time
func TestMigrationKeepsExistingWriteKeysForTheirTime(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	t.Setenv("DATABASE_URL", "")
	old := older(t, dir, 9, 9)
	if _, err := old.Exec("PRAGMA user_version = 9"); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec("INSERT INTO writing_keys (person_id, key) VALUES (2, 'before')"); err != nil {
		t.Fatal(err)
	}
	old.Close()
	conn := connect(t)
	var day string
	if err := conn.QueryRow("SELECT day FROM writing_keys WHERE key = 'before'").Scan(&day); err != nil {
		t.Fatal(err)
	}
	if day == "" {
		t.Error("the key has no day")
	}
}
