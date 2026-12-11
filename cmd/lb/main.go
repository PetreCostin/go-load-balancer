// Command lb is an HTTP load balancer with health checks and rate limiting.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/PetreCostin/go-load-balancer/internal/balancer"
	"github.com/PetreCostin/go-load-balancer/internal/config"
	"github.com/PetreCostin/go-load-balancer/internal/ratelimit"
)

func main() {
	configPath := flag.String("config", "config.json", "path to the JSON config file")
	flag.Parse()

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(*configPath, logger); err != nil {
		logger.Error("load balancer stopped", "error", err)
		os.Exit(1)
	}
}

func run(configPath string, logger *slog.Logger) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}

	backends := make([]*balancer.Backend, 0, len(cfg.Backends))
	for _, raw := range cfg.Backends {
		b, err := balancer.NewBackend(raw)
		if err != nil {
			return err
		}
		backends = append(backends, b)
	}

	strategy, err := balancer.NewStrategy(cfg.Strategy)
	if err != nil {
		return err
	}
	pool := balancer.NewPool(backends, strategy, cfg.HealthCheck.Path, logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool.StartHealthChecks(ctx, cfg.Interval())

	var handler http.Handler = pool
	if cfg.RateLimit.Enabled {
		limiter := ratelimit.New(cfg.RateLimit.RequestsPerSecond, cfg.RateLimit.Burst, nil)
		go cleanupLoop(ctx, limiter)
		handler = limiter.Middleware(pool)
	}

	mux := http.NewServeMux()
	mux.Handle("/lb/status", pool.StatusHandler())
	mux.Handle("/", handler)

	server := &http.Server{
		Addr:              cfg.Listen,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("load balancer listening", "addr", cfg.Listen,
			"strategy", strategy.Name(), "backends", len(backends))
		errCh <- server.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		logger.Info("shutting down gracefully")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	}
}

func cleanupLoop(ctx context.Context, limiter *ratelimit.Limiter) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			limiter.Cleanup(5 * time.Minute)
		}
	}
}
