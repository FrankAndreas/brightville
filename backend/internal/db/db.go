// Package db is the database: SQLite in DATA_DIR, with the numbered migration steps of db.py. A few small tables, so
// plain SQL with sqlc's typed queries and no ORM.
//
//   - people: a copy of who may play (from the hub, or LOCAL_PEOPLE), so a parent sees children who never played yet and
//     someone who left is hidden, not deleted.
//   - players: Stars, the numbers of `day`, and the parent's settings.
//   - events: every earning visit, round bought and visit to Malen or Ausmalen, under the key the page made up, so a
//     request sent twice counts once.
//   - settings: what the database itself must remember, e.g. `mode` (see ClaimMode).
//
// and the tables of the later areas (films, paintings, stickers, looks, furniture, the lessons): see migrations/.
package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	_ "github.com/mattn/go-sqlite3"

	"github.com/frankandreas/brightville/backend-go/internal/config"
	"github.com/frankandreas/brightville/backend-go/internal/db/q"
	"github.com/frankandreas/brightville/backend-go/internal/pytext"
)

// migrations/NNNN.sql are the steps of db.py's MIGRATIONS, the SQL text as it was there, one file per step. Each step
// brings the database from the version before it to its own number; `user_version` says how far it is. A step that is
// already in a database is never changed: add a new file.
//
//go:embed migrations/*.sql
var migrationFiles embed.FS

var (
	stepsOnce sync.Once
	steps     []string
)

// Steps are the migration steps, in order.
func Steps() []string {
	stepsOnce.Do(func() {
		entries, err := migrationFiles.ReadDir("migrations")
		if err != nil {
			panic(err)
		}
		for i, entry := range entries { // sorted by name
			if want := fmt.Sprintf("%04d.sql", i+1); entry.Name() != want {
				panic("db: migration files must be numbered without gaps: found " + entry.Name() + ", want " + want)
			}
			text, err := migrationFiles.ReadFile("migrations/" + entry.Name())
			if err != nil {
				panic(err)
			}
			steps = append(steps, string(text))
		}
	})
	return steps
}

// Version is the user_version of a database that is up to date: the number of steps.
var Version = len(Steps())

// Path is the file of the database: DATABASE_URL (sqlite:///<file>, as in the other family apps; the NAS update script
// backs it up from there), or brightville.db in DATA_DIR. Its folder is made.
func Path() (string, error) {
	file, isSQLite := strings.CutPrefix(config.DatabaseURL(), "sqlite:///")
	if !isSQLite || file == "" {
		file = filepath.Join(config.DataDir(), "brightville.db")
	}
	file = filepath.Clean(file)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", fmt.Errorf("db: %w", err)
	}
	return file, nil
}

// Open opens the database file. There is exactly one connection, which serialises all access (SQLite allows one writer
// anyway: one handle avoids "database is locked" without retries), in WAL mode. A transaction takes the write lock at
// its start (BEGIN IMMEDIATE, as db.py's `writing`), waiting up to ten seconds for another process.
func Open(path string) (*sql.DB, error) {
	// A path with "?" or "#" is not supported (the driver would read it as DSN options)
	conn, err := sql.Open("sqlite3", "file:"+path+"?_busy_timeout=10000&_txlock=immediate&_journal_mode=WAL")
	if err != nil {
		return nil, fmt.Errorf("db: %w", err)
	}
	conn.SetMaxOpenConns(1)
	if err := conn.Ping(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("db: %w", err)
	}
	return conn, nil
}

// Statements are the statements of a migration, one by one. Split where SQLite says a statement is complete, so a `;` in a
// string or inside a trigger doesn't cut it.
func Statements(script string) ([]string, error) {
	var found []string
	current := ""
	pieces := strings.Split(script, ";")
	for _, piece := range pieces[:len(pieces)-1] {
		current += piece + ";"
		if complete(current) {
			if pytext.Strip(current) != ";" {
				found = append(found, pytext.Strip(current))
			}
			current = ""
		}
	}
	current += pieces[len(pieces)-1]
	if pytext.Strip(current) != "" {
		cut := pytext.Strip(current)
		if len([]rune(cut)) > 60 {
			cut = string([]rune(cut)[:60])
		}
		return nil, fmt.Errorf("a migration ends in the middle of a statement: %s", cut)
	}
	return found, nil
}

// Setup brings the database up to date: the steps it has not had yet, in one transaction, then user_version. A database
// from a newer backend (a higher user_version) is refused and left as it is.
func Setup(conn *sql.DB) error {
	ctx := context.Background()
	version, err := userVersion(ctx, conn)
	if err != nil {
		return err
	}
	if version > Version {
		return fmt.Errorf("db: the database is at version %d, this backend knows up to %d: it was made by a newer one",
			version, Version)
	}
	if version == Version {
		return nil
	}
	tx, err := conn.BeginTx(ctx, nil) // BEGIN IMMEDIATE
	if err != nil {
		return fmt.Errorf("db: %w", err)
	}
	defer tx.Rollback()
	// Another process may have brought it up to date while this one waited for the lock
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("db: %w", err)
	}
	if version > Version {
		return fmt.Errorf("db: the database is at version %d, this backend knows up to %d: it was made by a newer one",
			version, Version)
	}
	for number, step := range Steps()[version:] {
		statements, err := Statements(step)
		if err != nil {
			return fmt.Errorf("db: step %d: %w", version+number+1, err)
		}
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("db: step %d: %w", version+number+1, err)
			}
		}
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", Version)); err != nil {
		return fmt.Errorf("db: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("db: %w", err)
	}
	return nil
}

func userVersion(ctx context.Context, conn *sql.DB) (int, error) {
	var version int
	if err := conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return 0, fmt.Errorf("db: %w", err)
	}
	return version, nil
}

// ClaimMode is the mode ("hub" or "local") the database was made in; the first start notes the one given.
//
// Both number their people from 1: a database from playing without the hub, moved to the NAS, would give "Kind"'s Stars
// to whoever is person 1 in the hub. The caller refuses to start when the answer isn't `mode`.
func ClaimMode(ctx context.Context, conn *sql.DB, mode string) (string, error) {
	var made string
	err := InTx(ctx, conn, func(tx *q.Queries) error {
		if err := tx.NoteModeIfNew(ctx, mode); err != nil {
			return err
		}
		var err error
		made, err = tx.Mode(ctx)
		return err
	})
	return made, err
}

// InTx runs fn in a transaction: committed when fn returns nil, rolled back when it returns an error or panics (the
// panic goes on); db.py's `writing`. There is one database connection: inside fn use the tx, never the *sql.DB, which
// would wait for the connection the transaction holds. And nothing slow inside (bcrypt, pictures, HTTP, files). When ctx
// ends before the commit, the error is ctx's.
func InTx(ctx context.Context, conn *sql.DB, fn func(tx *q.Queries) error) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	done := false
	defer func() {
		if !done {
			_ = tx.Rollback()
		}
	}()
	if err := fn(q.New(tx)); err != nil {
		return err
	}
	done = true
	err = tx.Commit()
	if errors.Is(err, sql.ErrTxDone) && ctx.Err() != nil {
		// database/sql has rolled back already because ctx ended, and says only that the transaction is over
		return ctx.Err()
	}
	return err
}
