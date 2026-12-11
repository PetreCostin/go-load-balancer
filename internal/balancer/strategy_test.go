package balancer

import "testing"

func mustBackends(t *testing.T, n int) []*Backend {
	t.Helper()
	out := make([]*Backend, n)
	for i := range out {
		b, err := NewBackend("http://backend-" + string(rune('a'+i)) + ".local")
		if err != nil {
			t.Fatal(err)
		}
		out[i] = b
	}
	return out
}

func TestRoundRobinCyclesInOrder(t *testing.T) {
	backends := mustBackends(t, 3)
	rr := &RoundRobin{}
	for i := 0; i < 6; i++ {
		if got, want := rr.Next(backends), backends[i%3]; got != want {
			t.Fatalf("pick %d: got %s, want %s", i, got.URL, want.URL)
		}
	}
}

func TestStrategiesReturnNilWithoutCandidates(t *testing.T) {
	for _, s := range []Strategy{&RoundRobin{}, &LeastConnections{}} {
		if s.Next(nil) != nil {
			t.Errorf("%s: expected nil for empty candidates", s.Name())
		}
	}
}

func TestLeastConnectionsPicksIdlestBackend(t *testing.T) {
	backends := mustBackends(t, 3)
	backends[0].active.Store(5)
	backends[1].active.Store(1)
	backends[2].active.Store(3)

	lc := &LeastConnections{}
	for i := 0; i < 5; i++ {
		if got := lc.Next(backends); got != backends[1] {
			t.Fatalf("got %s, want %s", got.URL, backends[1].URL)
		}
	}
}

func TestLeastConnectionsSpreadsTies(t *testing.T) {
	backends := mustBackends(t, 3)
	lc := &LeastConnections{}
	seen := map[*Backend]bool{}
	for i := 0; i < 3; i++ {
		seen[lc.Next(backends)] = true
	}
	if len(seen) != 3 {
		t.Fatalf("expected ties to rotate across all 3 backends, got %d", len(seen))
	}
}

func TestNewStrategy(t *testing.T) {
	for _, name := range []string{"round-robin", "least-connections"} {
		s, err := NewStrategy(name)
		if err != nil || s.Name() != name {
			t.Fatalf("NewStrategy(%q) = %v, %v", name, s, err)
		}
	}
	if _, err := NewStrategy("random"); err == nil {
		t.Fatal("expected error for unknown strategy")
	}
}

func TestNewBackendValidatesURL(t *testing.T) {
	for _, bad := range []string{"", "localhost:9000", "://bad"} {
		if _, err := NewBackend(bad); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

func BenchmarkRoundRobin(b *testing.B) {
	backends := make([]*Backend, 10)
	for i := range backends {
		backends[i], _ = NewBackend("http://x.local")
	}
	rr := &RoundRobin{}
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			rr.Next(backends)
		}
	})
}

func BenchmarkLeastConnections(b *testing.B) {
	backends := make([]*Backend, 10)
	for i := range backends {
		backends[i], _ = NewBackend("http://x.local")
	}
	lc := &LeastConnections{}
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			lc.Next(backends)
		}
	})
}
