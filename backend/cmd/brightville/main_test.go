package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/shared"
)

func TestTheServerWaitsForARunningRequestAtTheStop(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("DATABASE_URL", "")
	path, _ := db.Path()
	conn, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	var finished atomic.Bool
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		time.Sleep(300 * time.Millisecond)
		finished.Store(true)
		io.WriteString(w, "done")
	})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- (&app{conn: conn, handler: handler}).serve(ctx, listener, 5*time.Second) }()
	answered := make(chan string, 1)
	go func() {
		resp, err := http.Get("http://" + listener.Addr().String() + "/")
		if err != nil {
			answered <- err.Error()
			return
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		answered <- string(body)
	}()
	<-started
	stop()
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	if !finished.Load() {
		t.Error("serve returned before the running request was finished")
	}
	if got := <-answered; got != "done" {
		t.Errorf("the request was answered %q", got)
	}
	if err := conn.Ping(); err == nil {
		t.Error("the database was not closed")
	}
}

func TestServeAddr(t *testing.T) {
	for args, want := range map[string]string{"": ":8000", "--port=9001": ":9001"} {
		var in []string
		if args != "" {
			in = []string{args}
		}
		if got, err := serveAddr(in); err != nil || got != want {
			t.Errorf("serveAddr(%v) = %s (%v), want %s", in, got, err, want)
		}
	}
	for _, bad := range [][]string{{"--port=0"}, {"--port=70000"}, {"extra"}} {
		if _, err := serveAddr(bad); err == nil {
			t.Errorf("serveAddr(%v) accepted", bad)
		}
	}
}

// The health check asks the port serve was given.
func TestTheHealthCheckAsksTheSamePortAsServe(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			w.WriteHeader(http.StatusNotFound)
		}
	})}
	go srv.Serve(listener)
	defer srv.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	if err := healthcheck([]string{"--port", strconv.Itoa(port)}); err != nil {
		t.Errorf("the server on port %d is healthy: %v", port, err)
	}
	if err := healthcheck([]string{"--port=" + strconv.Itoa(port) + "0"}); err == nil && port*10 < 65536 {
		t.Error("another port answered")
	}
	if err := healthcheck([]string{"extra"}); err == nil {
		t.Error("an argument was accepted")
	}
}

// The files of shared/ are found at ../shared from the working directory (/srv/backend in the image): without them there is
// no start, and the database is left alone.
func TestTheStartIsRefusedWithoutTheSharedFiles(t *testing.T) {
	data := t.TempDir()
	t.Setenv("DATA_DIR", data)
	t.Setenv("DATABASE_URL", "")
	work := t.TempDir() // no ../shared next to it
	t.Chdir(work)
	err := serve(context.Background(), []string{"--port=18765"})
	if err == nil || !strings.Contains(err.Error(), "shared") {
		t.Fatalf("serve: %v", err)
	}
	if entries, _ := os.ReadDir(data); len(entries) != 0 {
		t.Errorf("the data folder was touched: %v", entries)
	}
}

func TestTheStartIsRefusedWithABrokenSharedFile(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "shared"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "backend"), 0o755); err != nil {
		t.Fatal(err)
	}
	source, err := shared.Find(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"buildings", "stickers", "outfits", "furniture"} {
		raw, err := os.ReadFile(filepath.Join(source, file+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if file == "outfits" {
			raw = []byte("[{")
		}
		if err := os.WriteFile(filepath.Join(root, "shared", file+".json"), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("DATABASE_URL", "")
	t.Chdir(filepath.Join(root, "backend"))
	if err := serve(context.Background(), []string{"--port=18765"}); err == nil || !strings.Contains(err.Error(), "outfits.json") {
		t.Fatalf("serve: %v", err)
	}
}

func TestBackupAndRestoreCommandsCopyTheDatabaseOfDATABASE_URL(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATABASE_URL", "sqlite:///"+filepath.Join(dir, "own.db"))
	path, _ := db.Path()
	conn, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Setup(conn); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ClaimMode(context.Background(), conn, "hub"); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	var copied strings.Builder
	if err := backup([]string{"-"}, &copied); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(copied.String(), "SQLite format 3\x00") {
		t.Fatalf("not an SQLite file: %q", copied.String()[:min(16, copied.Len())])
	}
	if err := restore([]string{"-"}, strings.NewReader(copied.String())); err != nil {
		t.Fatal(err)
	}
	if err := restore([]string{"-"}, strings.NewReader("no database")); err == nil {
		t.Error("restored something that is no database")
	}
	if backup(nil, io.Discard) == nil || restore([]string{"a", "b"}, nil) == nil {
		t.Error("a wrong number of arguments was taken")
	}
}
