// Command kept is the server of the personal finance app: the API, the web app
// and the scheduled work in one process.
//
//	kept                         serve
//	kept health                  exit 0 when the server on this machine answers (for container health checks)
//	kept reset-password <user>   set a new password for someone who is locked out
//	kept version
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	_ "time/tzdata"

	"github.com/OrellBuehler/kept/server/internal/bg"
	"github.com/OrellBuehler/kept/server/internal/crypto"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/dist"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/jobs"
	"github.com/OrellBuehler/kept/server/internal/storage"
	"github.com/OrellBuehler/kept/server/internal/version"
	"github.com/OrellBuehler/kept/server/internal/web"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	if v := dist.Version(); v != "" {
		version.Version = v
	}
	command := ""
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	var err error
	switch command {
	case "", "serve":
		if err := serve(); err != nil {
			log.Fatal(err)
		}
	case "health":
		err = health()
	case "version", "--version":
		fmt.Println(version.Version)
	default:
		run, ok := commands[command]
		if !ok {
			fmt.Fprintln(os.Stderr, "Usage: kept [serve | health | reset-password <username> | version]")
			os.Exit(2)
		}
		err = run(os.Args[2:])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func seconds(name string, fallback int) (time.Duration, error) {
	v, ok := os.LookupEnv(name)
	if !ok {
		return time.Duration(fallback) * time.Second, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("invalid value for environment variable %s: %q (expected a whole number of seconds)", name, v)
	}
	return time.Duration(n) * time.Second, nil
}

func openDatabase(ctx context.Context) (*db.DB, error) {
	cfg, err := db.ReadConfig(os.Getenv)
	if err != nil {
		return nil, err
	}
	d, err := db.Open(cfg)
	if err != nil {
		return nil, err
	}
	db.Use(d)
	return d, nil
}

func serve() error {
	if err := crypto.CheckKey(); err != nil {
		return err
	}
	if _, err := storage.Get(); err != nil {
		return err
	}
	config, err := web.ReadConfig()
	if err != nil {
		return err
	}
	drain, err := seconds("SHUTDOWN_TIMEOUT", 30)
	if err != nil {
		return err
	}
	web.WarnIfAddressHeaderUnset()

	ctx := context.Background()
	d, err := openDatabase(ctx)
	if err != nil {
		return fmt.Errorf("opening the database failed: %s", errs.Describe(err))
	}
	if err := d.Migrate(ctx); err != nil {
		return fmt.Errorf("migrating the database failed: %s", errs.Describe(err))
	}

	if dist.Assets() == nil {
		log.Print("This program was built without the web app (bun run build:spa), only the API works.")
	}
	handler := &web.Server{Config: config, Assets: assets()}
	listener, address, err := listen()
	if err != nil {
		return err
	}
	idle := config.Idle
	if idle == 0 {
		idle = 2 * time.Minute
	}
	server := &http.Server{
		Handler: handler,
		// No write timeout: a large download may take long. Slow headers and idle connections are cut.
		ReadHeaderTimeout: 20 * time.Second,
		IdleTimeout:       idle,
		// Held in memory before anyone is signed in, so far less than the usual megabyte.
		MaxHeaderBytes: 64 << 10,
		ErrorLog:       log.New(quiet{}, "", 0),
	}
	stops, err := startJobs(ctx)
	if err != nil {
		return err
	}

	stopped := make(chan os.Signal, 1)
	signal.Notify(stopped, os.Interrupt, syscall.SIGTERM)
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	log.Printf("Kept %s listening on %s", version.Version, address)

	select {
	case err := <-failed:
		return err
	case <-stopped:
	}
	log.Print("shutting down: stopping background jobs")
	for _, stop := range stops {
		stop()
	}
	shutdown, cancel := context.WithTimeout(ctx, drain)
	defer cancel()
	if err := server.Shutdown(shutdown); err != nil {
		log.Printf("shutdown: %d request(s) still running after %s, closing anyway", handler.Busy(), drain)
		_ = server.Close()
	}
	if !bg.Drain(10 * time.Second) {
		log.Print("shutdown: background work still running after 10s, closing anyway")
	}
	if err := jobs.CloseLocks(); err != nil {
		log.Printf("shutdown: closing job locks failed: %s", errs.Describe(err))
	}
	if err := d.Close(); err != nil {
		log.Printf("shutdown: closing the database failed: %s", errs.Describe(err))
	}
	log.Print("shutdown complete")
	return nil
}

// quiet passes on what net/http reports about the listener and drops the rest:
// it reports every broken client connection, with the client's address.
type quiet struct{}

func (quiet) Write(b []byte) (int, error) {
	if bytes.HasPrefix(b, []byte("http: Accept error")) {
		log.Print(strings.TrimSpace(string(b)))
	}
	return len(b), nil
}

func listen() (net.Listener, string, error) {
	if path := os.Getenv("SOCKET_PATH"); path != "" {
		// What an unclean stop left behind; never a file that happens to be there.
		if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSocket != 0 {
			_ = os.Remove(path)
		}
		l, err := net.Listen("unix", path)
		return l, path, err
	}
	address := net.JoinHostPort(env("HOST", "0.0.0.0"), env("PORT", "3000"))
	l, err := net.Listen("tcp", address)
	return l, "http://" + address, err
}

func health() error {
	client := &http.Client{Timeout: 3 * time.Second}
	target := "http://" + net.JoinHostPort("127.0.0.1", env("PORT", "3000")) + "/api/health"
	if path := os.Getenv("SOCKET_PATH"); path != "" {
		client.Transport = &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", path)
		}}
	}
	res, err := client.Get(target)
	if err != nil {
		return errors.New("the server does not answer")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the server answers with status %d", res.StatusCode)
	}
	return nil
}
