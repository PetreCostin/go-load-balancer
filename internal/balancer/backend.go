package balancer

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync/atomic"
)

// failureKey is the context key the reverse proxy uses to report a failed
// upstream call back to the pool, so the pool can retry another backend.
type failureKey struct{}

// Backend is one upstream server behind the load balancer.
type Backend struct {
	URL    *url.URL
	proxy  *httputil.ReverseProxy
	alive  atomic.Bool
	active atomic.Int64
	served atomic.Uint64
	failed atomic.Uint64
}

// NewBackend parses rawURL and prepares a reverse proxy for it.
func NewBackend(rawURL string) (*Backend, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parse backend url: %w", err)
	}
	if u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid backend url %q: scheme and host are required", rawURL)
	}

	proxy := httputil.NewSingleHostReverseProxy(u)
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		if slot, ok := r.Context().Value(failureKey{}).(*error); ok {
			*slot = err // let the pool decide whether to retry
			return
		}
		http.Error(w, "bad gateway", http.StatusBadGateway)
	}

	b := &Backend{URL: u, proxy: proxy}
	b.alive.Store(true)
	return b, nil
}

// Alive reports whether the backend passed its last health check.
func (b *Backend) Alive() bool { return b.alive.Load() }

// SetAlive marks the backend healthy or unhealthy and reports whether it changed.
func (b *Backend) SetAlive(alive bool) (changed bool) {
	return b.alive.Swap(alive) != alive
}

// ActiveConnections is the number of requests currently being proxied.
func (b *Backend) ActiveConnections() int64 { return b.active.Load() }

// serve proxies one request and returns the upstream error, if any.
func (b *Backend) serve(w http.ResponseWriter, r *http.Request) error {
	var upstreamErr error
	ctx := context.WithValue(r.Context(), failureKey{}, &upstreamErr)

	b.active.Add(1)
	defer b.active.Add(-1)
	b.proxy.ServeHTTP(w, r.WithContext(ctx))

	if upstreamErr != nil {
		b.failed.Add(1)
	} else {
		b.served.Add(1)
	}
	return upstreamErr
}
