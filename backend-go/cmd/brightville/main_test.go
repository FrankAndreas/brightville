package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/frankandreas/brightville/backend-go/internal/db"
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
