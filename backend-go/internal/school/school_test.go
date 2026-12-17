package school_test

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/school"
)

// tests/test_school.py: test_a_child_who_used_the_old_school_starts_rechnen_at_2. Decided once, when the ladders came: her
// School visits from before them.
func TestAChildWhoUsedTheOldSchoolStartsRechnenAt2(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	t.Setenv("DATABASE_URL", "")
	old, err := sql.Open("sqlite3", filepath.Join(dir, "brightville.db"))
	if err != nil {
		t.Fatal(err)
	}
	// Just before the ladders came
	before := -1
	for i, step := range db.Steps() {
		if strings.Contains(step, "CREATE TABLE school_ladders") {
			before = i
			break
		}
	}
	if before < 0 {
		t.Fatal("no step makes school_ladders")
	}
	for _, step := range db.Steps()[:before] {
		if _, err := old.Exec(step); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := old.Exec("INSERT INTO events (person_id, key, kind, building, stars, at) " +
		"VALUES (2, 'old', 'visit', 'school', 3, '2026-11-10T10:00:00')"); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(fmt.Sprintf("PRAGMA user_version = %d", before)); err != nil {
		t.Fatal(err)
	}
	old.Close()

	path, err := db.Path()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := db.Setup(conn); err != nil {
		t.Fatal(err)
	}
	s := &school.School{DB: conn, Ladders: apitest.Shared(t).Ladders}
	step := func(person int64, ladder string) int64 {
		state, err := s.State(context.Background(), person, true)
		if err != nil {
			t.Fatal(err)
		}
		return state[ladder].(school.SchoolLadder).Step
	}
	if got := step(2, "rechnen"); got != 2 {
		t.Errorf("rechnen of 2: %d", got)
	}
	if got := step(2, "zaehlen"); got != 1 {
		t.Errorf("zaehlen of 2: %d", got)
	}
	if got := step(3, "rechnen"); got != 1 {
		t.Errorf("rechnen of 3: %d", got)
	}
}
