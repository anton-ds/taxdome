// Command app is the entry point of the payments service; it only wires packages together.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"taxdome/internal/bulkpay"
	"taxdome/internal/config"
	"taxdome/internal/db"
	"taxdome/internal/httpapi"
	"taxdome/internal/ledger"
)

const (
	// executionDeadline bounds one bulk payment (all retries together).
	executionDeadline = 5 * time.Second
	readTimeout       = 10 * time.Second
	// The server's write timeout starts when the request headers have been
	// read, so it covers reading the body, the execution deadline and the
	// commit, plus a margin; otherwise a slow body could leave the client
	// without an answer for a payment that was applied.
	writeTimeout = readTimeout + executionDeadline + bulkpay.CommitTimeout + 3*time.Second
	// shutdownLimit is how long graceful shutdown waits for requests in
	// flight: a request may legitimately run as long as writeTimeout.
	// docker-compose.yml gives the container a longer stop_grace_period so
	// Docker does not kill the process before this limit.
	shutdownLimit = writeTimeout
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.FromEnv(config.OSEnv)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	startCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	pool, err := db.Connect(startCtx, db.URL(cfg.DBHost, cfg.DBPort, cfg.DBUser, cfg.DBPassword, cfg.DBName))
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(startCtx, pool); err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           httpapi.New(pool, bulkpay.New(pool, executionDeadline), ledger.New(pool), log),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       60 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
	log.Info("listening", "addr", cfg.Addr)

	select {
	case err := <-errCh:
		return fmt.Errorf("http: serve: %w", err)
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutCtx, shutCancel := context.WithTimeout(context.Background(), shutdownLimit)
	defer shutCancel()
	if err := srv.Shutdown(shutCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("http: shutdown: %w", err)
	}
	return nil
}
