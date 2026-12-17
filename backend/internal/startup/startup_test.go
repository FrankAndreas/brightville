package startup

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/db"
)

func logged(t *testing.T) *bytes.Buffer {
	t.Helper()
	var out bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &out
}

// start is what the server does before it takes requests: open the database, check the mode, say how people log in.
func start(t *testing.T) error {
	t.Helper()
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
	return Run(context.Background(), conn)
}

func setup(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("DATABASE_URL", "")
	t.Setenv("HUB_URL", "http://hub.test")
	t.Setenv("HUB_PUBLIC_URL", "https://home.local.example")
	t.Setenv("LOCAL_PEOPLE", "")
	t.Setenv("LOCAL_MODE", "")
}

func TestTheDatabaseRemembersTheModeItWasMadeIn(t *testing.T) {
	setup(t)
	t.Setenv("HUB_URL", "")
	t.Setenv("LOCAL_MODE", "1")
	if err := start(t); err != nil {
		t.Fatal(err)
	}
	// The same database, now with the hub: its people's numbers don't match the hub's, so the server doesn't start
	t.Setenv("HUB_URL", "http://hub.test")
	t.Setenv("LOCAL_MODE", "")
	log := logged(t)
	err := start(t)
	if err == nil || err.Error() != "The database was made in the other mode (see the line above)" {
		t.Fatalf("start with the hub on a local database: %v", err)
	}
	if text := log.String(); !strings.Contains(text, "was made without the family hub (LOCAL_MODE), and this start is with the family hub:") ||
		!strings.Contains(text, "its people's numbers don't match, so the Stars would go to the wrong person.") ||
		!strings.Contains(text, "delete its 'mode' row from the table settings") || !strings.Contains(text, "level=ERROR") {
		t.Errorf("the log: %s", text)
	}
	// Back as it was made: fine
	t.Setenv("HUB_URL", "")
	t.Setenv("LOCAL_MODE", "1")
	if err := start(t); err != nil {
		t.Fatal(err)
	}
}

func TestADatabaseMadeWithTheHubIsRefusedWithoutIt(t *testing.T) {
	setup(t)
	if err := start(t); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HUB_URL", "")
	t.Setenv("LOCAL_MODE", "1")
	log := logged(t)
	if err := start(t); err == nil {
		t.Fatal("a database made with the hub started in local mode")
	}
	if text := log.String(); !strings.Contains(text, "was made with the family hub, and this start is without it (LOCAL_MODE):") {
		t.Errorf("the log: %s", text)
	}
}

func TestTheStartSaysHowPeopleLogIn(t *testing.T) {
	setup(t)
	log := logged(t)
	if err := start(t); err != nil {
		t.Fatal(err)
	}
	if text := log.String(); !strings.Contains(text, "Login: the family hub at http://hub.test") || !strings.Contains(text, "level=INFO") {
		t.Errorf("hub: %s", text)
	}

	setup(t)
	t.Setenv("HUB_URL", "")
	t.Setenv("LOCAL_MODE", "1")
	t.Setenv("LOCAL_PEOPLE", "Mia:CHILD,Papa:parent")
	log = logged(t)
	if err := start(t); err != nil {
		t.Fatal(err)
	}
	if text := log.String(); !strings.Contains(text, "No HUB_URL: playing without a login. Anybody who opens the page can pick: Mia (CHILD), Papa (PARENT)") ||
		!strings.Contains(text, "level=WARN") {
		t.Errorf("local: %s", text)
	}

	// Neither: the start goes on (every request says not_configured), with an error in the log, and the database
	// is not claimed for a mode
	setup(t)
	t.Setenv("HUB_URL", "")
	log = logged(t)
	if err := start(t); err != nil {
		t.Fatal(err)
	}
	if text := log.String(); !strings.Contains(text, "Neither HUB_URL nor LOCAL_MODE=1 is set: nobody can play. Set HUB_URL (see docs/deploy-nas.md)") ||
		!strings.Contains(text, "level=ERROR") {
		t.Errorf("neither: %s", text)
	}
}
