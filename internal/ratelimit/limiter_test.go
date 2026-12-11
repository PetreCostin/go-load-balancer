package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time          { return c.t }
func (c *fakeClock) Advance(d time.Duration) { c.t = c.t.Add(d) }
func newFakeClock() *fakeClock               { return &fakeClock{t: time.Unix(1_700_000_000, 0)} }

func TestBurstThenBlock(t *testing.T) {
	clock := newFakeClock()
	l := New(1, 3, clock.Now)

	for i := 0; i < 3; i++ {
		if !l.Allow("ip") {
			t.Fatalf("request %d within burst should pass", i)
		}
	}
	if l.Allow("ip") {
		t.Fatal("4th request should be blocked")
	}
}

func TestTokensRefillOverTime(t *testing.T) {
	clock := newFakeClock()
	l := New(2, 2, clock.Now) // 2 tokens/second

	l.Allow("ip")
	l.Allow("ip")
	if l.Allow("ip") {
		t.Fatal("bucket should be empty")
	}

	clock.Advance(500 * time.Millisecond) // +1 token
	if !l.Allow("ip") {
		t.Fatal("one token should have refilled")
	}
	if l.Allow("ip") {
		t.Fatal("only one token should have refilled")
	}

	clock.Advance(time.Hour)
	l.Allow("ip")
	l.Allow("ip")
	if l.Allow("ip") {
		t.Fatal("refill must be capped at burst size")
	}
}

func TestKeysAreIndependent(t *testing.T) {
	l := New(1, 1, newFakeClock().Now)
	if !l.Allow("a") || !l.Allow("b") {
		t.Fatal("different clients should have separate buckets")
	}
	if l.Allow("a") {
		t.Fatal("client a should be limited")
	}
}

func TestCleanupRemovesIdleBuckets(t *testing.T) {
	clock := newFakeClock()
	l := New(1, 1, clock.Now)
	l.Allow("old")
	clock.Advance(10 * time.Minute)
	l.Allow("new")

	if removed := l.Cleanup(5 * time.Minute); removed != 1 {
		t.Fatalf("removed %d buckets, want 1", removed)
	}
	if _, ok := l.buckets["new"]; !ok {
		t.Fatal("recent bucket should be kept")
	}
}

func TestMiddlewareReturns429(t *testing.T) {
	l := New(1, 1, newFakeClock().Now)
	handler := l.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))

	send := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = "10.0.0.1:5555"
		handler.ServeHTTP(rec, req)
		return rec
	}

	if code := send().Code; code != http.StatusOK {
		t.Fatalf("first request: %d", code)
	}
	rec := send()
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("second request: %d, Retry-After=%q", rec.Code, rec.Header().Get("Retry-After"))
	}
}

func BenchmarkAllow(b *testing.B) {
	l := New(1e9, 1e9, nil)
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			l.Allow("client")
		}
	})
}
