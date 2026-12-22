//go:build graphdev

// Local graph validation harness, excluded from production builds.
package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"personal-memory/internal/memory"
	"personal-memory/internal/server"
)

func main() {
	dbPath := flag.String("db", "data/graph-dev/memory.sqlite", "Private local SQLite working copy")
	assets := flag.String("assets", "internal/server/web", "Editable frontend sources")
	addr := flag.String("listen", "127.0.0.1:13001", "IPv4 loopback address")
	metadata := flag.String("metadata", "data/graph-dev/server.json", "Private startup metadata")
	write := flag.Bool("write", false, "Enable targeted edits on the local working copy")
	rateLimit := flag.Int("requests-per-minute", 0, "Graph API requests allowed per minute (0 keeps the production default)")
	flag.Parse()
	if err := run(*dbPath, *assets, *addr, *metadata, *write, *rateLimit); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(dbPath, assets, addr, metadata string, write bool, rateLimit int) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host != "127.0.0.1" {
		return fmt.Errorf("development listener must bind to 127.0.0.1")
	}
	info, err := os.Lstat(dbPath)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("an existing regular local SQLite copy is required")
	}
	absolute, err := filepath.Abs(dbPath)
	if err != nil {
		return err
	}
	uri := (&url.URL{Scheme: "file", Path: absolute}).String()
	check, err := sql.Open("sqlite3", uri+"?mode=ro")
	if err != nil {
		return err
	}
	var owner string
	var owners int
	err = check.QueryRow("SELECT count(DISTINCT owner), min(owner) FROM entities").Scan(&owners, &owner)
	_ = check.Close()
	if err != nil || owners != 1 || owner == "" {
		return fmt.Errorf("local snapshot must contain exactly one owner")
	}
	store, err := memory.OpenSQLite(absolute)
	if err != nil {
		return fmt.Errorf("cannot open local working copy")
	}
	defer store.Close(context.Background())
	if err := store.Ping(context.Background()); err != nil {
		return fmt.Errorf("local graph schema is not ready; no automatic migration was attempted")
	}
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return err
	}
	ticket := base64.RawURLEncoding.EncodeToString(key[:])
	c := server.Config{Host: addr, Origin: "http://" + addr, Subject: owner, WebWriteEnabled: write, WebRequestsPerMinute: rateLimit, WebClientSecret: "fictional-development-secret"}
	handler, err := server.GraphDevelopmentHandler(c, store, assets, ticket)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	launchURL := c.Origin + "/dev/login?token=" + ticket
	payload, _ := json.MarshalIndent(map[string]any{"url": launchURL, "base_url": c.Origin + "/graph/", "pid": os.Getpid(), "database": absolute, "read_only_api": !write, "started_at": time.Now().UTC().Format(time.RFC3339)}, "", "  ")
	if err := os.WriteFile(metadata, append(payload, '\n'), 0600); err != nil {
		return err
	}
	fmt.Println("Graph development ready at " + c.Origin + "/graph/ (open the private startup link in " + metadata + ")")
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	if err := srv.Serve(listener); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}
