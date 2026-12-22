package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"personal-memory/internal/buildinfo"
	"personal-memory/internal/memory"
	"personal-memory/internal/server"
	"syscall"
	"time"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)
	if len(os.Args) > 1 && os.Args[1] == "backup" {
		os.Exit(backupCommand(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		client := http.Client{Timeout: 2 * time.Second}
		r, e := client.Get("http://127.0.0.1:3000/health/ready")
		if e != nil {
			os.Exit(1)
		}
		r.Body.Close()
		if r.StatusCode != 200 {
			os.Exit(1)
		}
		return
	}
	c, e := server.Load()
	if e != nil {
		logger.Error("configuration_invalid", "reason", e.Error())
		os.Exit(1)
	}
	store, e := memory.OpenSQLite(c.SQLitePath)
	if e != nil {
		server.LogFailure(logger, "database_configuration_invalid", e)
		os.Exit(1)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	migration, end := context.WithTimeout(ctx, 90*time.Second)
	e = store.Migrate(migration)
	end()
	if e != nil {
		server.LogFailure(logger, "schema_migration_failed", e)
		os.Exit(1)
	}
	verify, e := server.Verifier(c)
	if e != nil {
		server.LogFailure(logger, "oauth_configuration_invalid", e)
		os.Exit(1)
	}
	httpServer := &http.Server{Addr: c.Listen, Handler: server.Handler(c, store, verify, logger), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	stopped := make(chan struct{})
	go func() {
		<-ctx.Done()
		shutdown, done := context.WithTimeout(context.Background(), 12*time.Second)
		defer done()
		_ = httpServer.Shutdown(shutdown)
		_ = store.Close(shutdown)
		close(stopped)
	}()
	logger.Info("server_ready", "version", buildinfo.Version, "revision", buildinfo.Current().Revision, "storage", c.StoreName)
	if e = httpServer.ListenAndServe(); e != nil && e != http.ErrServerClosed {
		server.LogFailure(logger, "http_server_failed", e)
		cancel()
	}
	<-stopped
}

func backupCommand(args []string) int {
	if len(args) != 1 {
		slog.Error("backup_usage", "usage", "memory backup /path/to/new-snapshot.sqlite")
		return 2
	}
	path := os.Getenv("MEMORY_DB_PATH")
	if path == "" {
		path = "/data/memory.sqlite"
	}
	if info, e := os.Stat(path); e != nil || !info.Mode().IsRegular() {
		slog.Error("backup_database_missing")
		return 1
	}
	store, e := memory.OpenSQLite(path)
	if e != nil {
		slog.Error("backup_open_failed")
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	defer store.Close(context.Background())
	if e = store.Backup(ctx, args[0]); e != nil {
		slog.Error("backup_failed")
		return 1
	}
	slog.Info("backup_completed")
	return 0
}
