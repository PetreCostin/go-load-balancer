package balancer

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// upstream starts a test server that answers with its name.
func upstream(t *testing.T, name string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			return
		}
		fmt.Fprint(w, name)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newPool(t *testing.T, urls ...string) *Pool {
	t.Helper()
	backends := make([]*Backend, len(urls))
	for i, u := range urls {
		b, err := NewBackend(u)
		if err != nil {
			t.Fatal(err)
		}
		backends[i] = b
	}
	return NewPool(backends, &RoundRobin{}, "/health", nil)
}

func get(t *testing.T, h http.Handler, method string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, "/", nil))
	body, _ := io.ReadAll(rec.Body)
	return rec.Code, strings.TrimSpace(string(body))
}

func TestPoolDistributesRoundRobin(t *testing.T) {
	a, b, c := upstream(t, "a"), upstream(t, "b"), upstream(t, "c")
	pool := newPool(t, a.URL, b.URL, c.URL)

	var got []string
	for i := 0; i < 6; i++ {
		code, body := get(t, pool, http.MethodGet)
		if code != http.StatusOK {
			t.Fatalf("status %d", code)
		}
		got = append(got, body)
	}
	if strings.Join(got, "") != "abcabc" {
		t.Fatalf("got order %v", got)
	}
}

func TestPoolFailsOverToHealthyBackend(t *testing.T) {
	dead := upstream(t, "dead")
	deadURL := dead.URL
	dead.Close() // connection refused from now on
	alive := upstream(t, "alive")
	pool := newPool(t, deadURL, alive.URL)

	for i := 0; i < 4; i++ {
		code, body := get(t, pool, http.MethodGet)
		if code != http.StatusOK || body != "alive" {
			t.Fatalf("request %d: got %d %q", i, code, body)
		}
	}
	if pool.backends[0].Alive() {
		t.Fatal("dead backend should be marked down")
	}
}

func TestPoolDoesNotRetryNonIdempotentRequests(t *testing.T) {
	dead := upstream(t, "dead")
	deadURL := dead.URL
	dead.Close()
	alive := upstream(t, "alive")
	pool := newPool(t, deadURL, alive.URL)

	code, _ := get(t, pool, http.MethodPost)
	if code != http.StatusBadGateway {
		t.Fatalf("POST to a failing backend should not be retried, got %d", code)
	}
}

func TestPoolReturns503WhenNoBackendIsAlive(t *testing.T) {
	a := upstream(t, "a")
	pool := newPool(t, a.URL)
	pool.backends[0].SetAlive(false)

	if code, _ := get(t, pool, http.MethodGet); code != http.StatusServiceUnavailable {
		t.Fatalf("got %d, want 503", code)
	}
}

func TestHealthCheckMarksBackendsDownAndUp(t *testing.T) {
	var healthy atomic.Bool
	healthy.Store(false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !healthy.Load() {
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	pool := newPool(t, srv.URL)
	pool.CheckAll(context.Background())
	if pool.backends[0].Alive() {
		t.Fatal("backend returning 500 should be down")
	}

	healthy.Store(true)
	pool.CheckAll(context.Background())
	if !pool.backends[0].Alive() {
		t.Fatal("backend should be revived after a successful check")
	}
}

func TestStatusHandlerReportsCounters(t *testing.T) {
	a := upstream(t, "a")
	pool := newPool(t, a.URL)
	get(t, pool, http.MethodGet)
	get(t, pool, http.MethodGet)

	rec := httptest.NewRecorder()
	pool.StatusHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/lb/status", nil))

	var status struct {
		Strategy string          `json:"strategy"`
		Backends []BackendStatus `json:"backends"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	if status.Strategy != "round-robin" || status.Backends[0].Served != 2 || !status.Backends[0].Alive {
		t.Fatalf("unexpected status: %+v", status)
	}
}
