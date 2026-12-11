package balancer

import (
	"fmt"
	"sync/atomic"
)

// Strategy picks the next backend from a list of healthy candidates.
type Strategy interface {
	Next(candidates []*Backend) *Backend
	Name() string
}

// NewStrategy returns a strategy by name.
func NewStrategy(name string) (Strategy, error) {
	switch name {
	case "round-robin", "":
		return &RoundRobin{}, nil
	case "least-connections":
		return &LeastConnections{}, nil
	default:
		return nil, fmt.Errorf("unknown strategy %q (use round-robin or least-connections)", name)
	}
}

// RoundRobin cycles through the backends in order. It is lock-free.
type RoundRobin struct {
	counter atomic.Uint64
}

func (rr *RoundRobin) Name() string { return "round-robin" }

func (rr *RoundRobin) Next(candidates []*Backend) *Backend {
	if len(candidates) == 0 {
		return nil
	}
	n := rr.counter.Add(1) - 1
	return candidates[n%uint64(len(candidates))]
}

// LeastConnections sends each request to the backend with the fewest
// in-flight requests. Ties are broken by rotating the starting point so
// equally loaded backends share traffic.
type LeastConnections struct {
	offset atomic.Uint64
}

func (lc *LeastConnections) Name() string { return "least-connections" }

func (lc *LeastConnections) Next(candidates []*Backend) *Backend {
	n := len(candidates)
	if n == 0 {
		return nil
	}
	start := int(lc.offset.Add(1) % uint64(n))
	best := candidates[start]
	for i := 1; i < n; i++ {
		b := candidates[(start+i)%n]
		if b.ActiveConnections() < best.ActiveConnections() {
			best = b
		}
	}
	return best
}
