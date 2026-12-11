package balancer

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

// Pool distributes requests across backends, retries failed idempotent
// requests on another backend and runs periodic health checks.
type Pool struct {
	backends   []*Backend
	strategy   Strategy
	healthPath string
	client     *http.Client
	logger     *slog.Logger
}

// NewPool creates a pool. healthPath is requested on each backend by CheckAll.
func NewPool(backends []*Backend, strategy Strategy, healthPath string, logger *slog.Logger) *Pool {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Pool{
		backends:   backends,
		strategy:   strategy,
		healthPath: healthPath,
		client:     &http.Client{Timeout: 2 * time.Second},
		logger:     logger,
	}
}

// ServeHTTP implements http.Handler.
func (p *Pool) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	tried := make(map[*Backend]bool, len(p.backends))

	for range p.backends {
		backend := p.strategy.Next(p.candidates(tried))
		if backend == nil {
			break
		}
		tried[backend] = true

		err := backend.serve(w, r)
		if err == nil {
			return
		}

		if backend.SetAlive(false) {
			p.logger.Warn("backend marked down", "backend", backend.URL.String(), "error", err)
		}
		if !retryable(r) {
			http.Error(w, "bad gateway", http.StatusBadGateway)
			return
		}
	}

	http.Error(w, "service unavailable: no healthy backends", http.StatusServiceUnavailable)
}

// candidates returns healthy backends that have not been tried yet.
func (p *Pool) candidates(tried map[*Backend]bool) []*Backend {
	out := make([]*Backend, 0, len(p.backends))
	for _, b := range p.backends {
		if b.Alive() && !tried[b] {
			out = append(out, b)
		}
	}
	return out
}

// retryable reports whether a request can safely be sent to another backend.
// Requests with a body cannot be replayed because the body was already read.
func retryable(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return r.Body == nil || r.Body == http.NoBody
	}
	return false
}

// CheckAll health-checks every backend concurrently.
func (p *Pool) CheckAll(ctx context.Context) {
	var wg sync.WaitGroup
	for _, b := range p.backends {
		wg.Add(1)
		go func(b *Backend) {
			defer wg.Done()
			alive := p.ping(ctx, b)
			if b.SetAlive(alive) {
				p.logger.Info("backend health changed", "backend", b.URL.String(), "alive", alive)
			}
		}(b)
	}
	wg.Wait()
}

func (p *Pool) ping(ctx context.Context, b *Backend) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.URL.JoinPath(p.healthPath).String(), nil)
	if err != nil {
		return false
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode < 500
}

// StartHealthChecks runs CheckAll every interval until ctx is cancelled.
func (p *Pool) StartHealthChecks(ctx context.Context, interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		p.CheckAll(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				p.CheckAll(ctx)
			}
		}
	}()
}

// BackendStatus is the JSON shape returned by StatusHandler.
type BackendStatus struct {
	URL               string `json:"url"`
	Alive             bool   `json:"alive"`
	ActiveConnections int64  `json:"activeConnections"`
	Served            uint64 `json:"served"`
	Failed            uint64 `json:"failed"`
}

// Status returns a snapshot of every backend.
func (p *Pool) Status() []BackendStatus {
	out := make([]BackendStatus, len(p.backends))
	for i, b := range p.backends {
		out[i] = BackendStatus{
			URL:               b.URL.String(),
			Alive:             b.Alive(),
			ActiveConnections: b.ActiveConnections(),
			Served:            b.served.Load(),
			Failed:            b.failed.Load(),
		}
	}
	return out
}

// StatusHandler serves the pool status as JSON.
func (p *Pool) StatusHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"strategy": p.strategy.Name(),
			"backends": p.Status(),
		})
	})
}
