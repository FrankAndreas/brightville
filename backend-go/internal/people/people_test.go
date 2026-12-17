package people_test

import (
	"context"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/people"
)

// A colour of "" is stored as "", as Python stores what it is given: the Python backend must read what the Go one wrote
// byte for byte (a missing colour is NULL).
func TestAnEmptyColourIsStoredAsEmptyNotAsNull(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("DATABASE_URL", "")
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
	empty, red := "", "#ff0000"
	ctx := context.Background()
	if err := people.ReplaceAll(ctx, conn, []people.Person{
		{ID: 1, Name: "A", Role: "CHILD", Color: &empty},
		{ID: 2, Name: "B", Role: "CHILD"},
		{ID: 3, Name: "C", Role: "CHILD", Color: &red},
	}); err != nil {
		t.Fatal(err)
	}
	// Remember sees the same colour as already stored: nothing to write, and it stays ""
	if err := people.Remember(ctx, conn, people.Person{ID: 1, Name: "A", Role: "CHILD", Color: &empty}); err != nil {
		t.Fatal(err)
	}
	var kinds string
	if err := conn.QueryRow(
		"SELECT group_concat(typeof(color) || ':' || ifnull(color, '-'), ' ') FROM (SELECT * FROM people ORDER BY id)",
	).Scan(&kinds); err != nil {
		t.Fatal(err)
	}
	if want := "text: null:- text:#ff0000"; kinds != want {
		t.Errorf("stored colours %q, want %q", kinds, want)
	}
}
