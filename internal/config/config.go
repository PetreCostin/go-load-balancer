// Package config loads and validates the load balancer configuration.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
)

type HealthCheck struct {
	Path            string `json:"path"`
	IntervalSeconds int    `json:"intervalSeconds"`
}

type RateLimit struct {
	Enabled           bool    `json:"enabled"`
	RequestsPerSecond float64 `json:"requestsPerSecond"`
	Burst             int     `json:"burst"`
}

type Config struct {
	Listen      string      `json:"listen"`
	Strategy    string      `json:"strategy"`
	Backends    []string    `json:"backends"`
	HealthCheck HealthCheck `json:"healthCheck"`
	RateLimit   RateLimit   `json:"rateLimit"`
}

// Interval returns the health-check interval as a duration.
func (c Config) Interval() time.Duration {
	return time.Duration(c.HealthCheck.IntervalSeconds) * time.Second
}

// Load reads a JSON config file, applies defaults and validates it.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	return Parse(data)
}

// Parse decodes JSON config bytes, applies defaults and validates the result.
func Parse(data []byte) (Config, error) {
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	cfg.applyDefaults()
	return cfg, cfg.validate()
}

func (c *Config) applyDefaults() {
	if c.Listen == "" {
		c.Listen = ":8080"
	}
	if c.Strategy == "" {
		c.Strategy = "round-robin"
	}
	if c.HealthCheck.Path == "" {
		c.HealthCheck.Path = "/health"
	}
	if c.HealthCheck.IntervalSeconds == 0 {
		c.HealthCheck.IntervalSeconds = 5
	}
}

func (c Config) validate() error {
	var errs []error
	if len(c.Backends) == 0 {
		errs = append(errs, errors.New("at least one backend is required"))
	}
	if c.HealthCheck.IntervalSeconds < 1 {
		errs = append(errs, errors.New("healthCheck.intervalSeconds must be >= 1"))
	}
	if c.RateLimit.Enabled && (c.RateLimit.RequestsPerSecond <= 0 || c.RateLimit.Burst < 1) {
		errs = append(errs, errors.New("rateLimit needs requestsPerSecond > 0 and burst >= 1"))
	}
	return errors.Join(errs...)
}
