// Command brightville is Brightville's backend: serve (default; --port for another port than 8000), healthcheck, and
// backup <path|-> and restore <path|-> (a consistent copy of the database and back, for the update script).
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // the family's time zone, also where the system has none

	"github.com/frankandreas/brightville/backend-go/internal/api"
	"github.com/frankandreas/brightville/backend-go/internal/clock"
	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/shared"
	"github.com/frankandreas/brightville/backend-go/internal/startup"
)

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "serve":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		err = serve(ctx, os.Args[2:])
	case "healthcheck":
		err = healthcheck(os.Args[2:])
	case "backup":
		err = backup(os.Args[2:], os.Stdout)
	case "restore":
		err = restore(os.Args[2:], os.Stdin)
	default:
		err = fmt.Errorf("unknown command %q (serve, healthcheck, backup, restore)", cmd)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "brightville:", err)
		os.Exit(1)
	}
}

// serve runs the backend until ctx ends (the stop signal).
func serve(ctx context.Context, args []string) error {
	addr, err := serveAddr(args)
	if err != nil {
		return err
	}
	if err := clock.Check(); err != nil {
		return err
	}
	// The files of shared/ are read once, before anything else is touched; one that is missing or broken refuses the start
	data, err := shared.Load(shared.Dir)
	if err != nil {
		return err
	}
	path, err := db.Path()
	if err != nil {
		return err
	}
	conn, err := db.Open(path)
	if err != nil {
		return err
	}
	defer conn.Close() // for a start that fails; app.serve closes it itself
	handler, err := api.New(api.Deps{DB: conn, Shared: data})
	if err != nil {
		return err
	}
	// Before the database is changed: a start that can't serve leaves it alone
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer listener.Close() // for a start that fails, as above
	// A database from a newer backend is refused here, one made in the other mode by the check that follows
	if err := db.Setup(conn); err != nil {
		return err
	}
	if err := startup.Run(ctx, conn); err != nil {
		return err
	}
	return (&app{conn: conn, handler: handler}).serve(ctx, listener, stopWithin)
}

// stopWithin is how long stopping may take in all: Docker kills the app 10 seconds after the stop signal.
const stopWithin = 8 * time.Second

// app is the running backend: the handler, and the database it uses.
type app struct {
	conn    *sql.DB
	handler http.Handler
}

// serve answers the listener's requests until ctx ends. Then it takes no more, lets those running finish within grace
// (Shutdown makes Serve return at once: it is Shutdown that is waited for), and closes the database last.
func (a *app) serve(ctx context.Context, listener net.Listener, grace time.Duration) error {
	srv := &http.Server{Handler: a.handler, ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout: 120 * time.Second}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(listener) }()
	var failed error
	select {
	case failed = <-served:
	case <-ctx.Done():
	}
	stopping, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()
	if err := srv.Shutdown(stopping); err != nil {
		slog.Warn("Requests were still running at the stop and are cut off", "error", err)
		srv.Close()
	}
	if errors.Is(failed, http.ErrServerClosed) {
		failed = nil
	}
	return errors.Join(failed, a.conn.Close())
}

// backup writes a consistent copy of the database to the path given, or to out for "-" (the update script's backup).
func backup(args []string, out io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: brightville backup <path|->")
	}
	path, err := db.Path()
	if err != nil {
		return err
	}
	return db.Backup(path, args[0], out)
}

// restore puts a backup back, from the path given or from in for "-"; the server must be stopped.
func restore(args []string, in io.Reader) error {
	if len(args) != 1 {
		return errors.New("usage: brightville restore <path|->")
	}
	path, err := db.Path()
	if err != nil {
		return err
	}
	return db.Restore(path, args[0], in)
}

// serveAddr reads serve's options: the port, 8000 unless --port says otherwise (as uvicorn's).
func serveAddr(args []string) (string, error) {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	port := flags.Int("port", 8000, "the port to listen on")
	if err := flags.Parse(args); err != nil {
		return "", err
	}
	if flags.NArg() > 0 {
		return "", fmt.Errorf("serve takes no arguments, only --port")
	}
	if *port < 1 || *port > 65535 {
		return "", fmt.Errorf("--port %d is no port", *port)
	}
	return fmt.Sprintf(":%d", *port), nil
}

// healthcheck exits 0 when the running server answers /health (for the compose healthcheck). It takes serve's options, so
// the same --port asks the server that serve started.
func healthcheck(args []string) error {
	addr, err := serveAddr(args)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("http://localhost" + addr + "/health")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health answered %s", resp.Status)
	}
	return nil
}
