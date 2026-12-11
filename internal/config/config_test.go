package config

import (
	"strings"
	"testing"
	"time"
)

func TestDefaultsAreApplied(t *testing.T) {
	cfg, err := Parse([]byte(`{"backends": ["http://localhost:9001"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != ":8080" || cfg.Strategy != "round-robin" ||
		cfg.HealthCheck.Path != "/health" || cfg.Interval() != 5*time.Second {
		t.Fatalf("defaults not applied: %+v", cfg)
	}
}

func TestValidationErrors(t *testing.T) {
	_, err := Parse([]byte(`{"rateLimit": {"enabled": true}}`))
	if err == nil {
		t.Fatal("expected validation error")
	}
	msg := err.Error()
	for _, want := range []string{"backend", "rateLimit"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q should mention %q", msg, want)
		}
	}
}

func TestInvalidJSON(t *testing.T) {
	if _, err := Parse([]byte(`{not json`)); err == nil {
		t.Fatal("expected parse error")
	}
}
