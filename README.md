# go-load-balancer

![CI](https://github.com/PetreCostin/go-load-balancer/actions/workflows/ci.yml/badge.svg)

An HTTP load balancer in Go with **no dependencies outside the standard library**. It spreads traffic across backend servers, detects failures with active health checks, retries failed requests on a healthy server and rate-limits each client with a token bucket.

```
clients ──► rate limiter ──► strategy ──► backend 1
                                │    └──► backend 2
                                └───────► backend 3
                 retry on another backend if one fails
        health checker polls /health on every backend
```

## Features

- **Two strategies:** round-robin (lock-free atomic counter) and least-connections (ties rotate so traffic is shared)
- **Active health checks:** every backend is polled concurrently. Unhealthy ones leave the rotation and come back automatically when they recover
- **Passive failover:** if a backend refuses a connection, it is marked down and the request is retried on another one. Only idempotent requests (GET/HEAD/OPTIONS without a body) are retried, so a POST is never sent twice
- **Per-client rate limiting:** token bucket with a burst size, `429` plus a `Retry-After` header, and periodic cleanup of idle buckets so memory doesn't grow
- `/lb/status` JSON endpoint with health, active connections, served and failed counts for each backend
- Graceful shutdown on SIGINT/SIGTERM, structured JSON logs (`log/slog`), server timeouts
- Tested with `-race` and includes benchmarks

## Quick start

```bash
# three demo backends
go run ./examples/backend -port 9001 -name one &
go run ./examples/backend -port 9002 -name two &
go run ./examples/backend -port 9003 -name three &

# the load balancer
go run ./cmd/lb -config config.json

curl localhost:8080/          # hello from one
curl localhost:8080/          # hello from two
curl localhost:8080/lb/status # health and counters
```

Or run everything in Docker:

```bash
docker compose up --build
```

Stop one backend (`docker compose stop backend2`) and watch traffic shift to the other two.

## Configuration

```json
{
  "listen": ":8080",
  "strategy": "round-robin",
  "backends": ["http://localhost:9001", "http://localhost:9002"],
  "healthCheck": { "path": "/health", "intervalSeconds": 5 },
  "rateLimit": { "enabled": true, "requestsPerSecond": 20, "burst": 40 }
}
```

The config is validated at startup, and every error is reported at once.

## Project layout

```
cmd/lb/                 entry point: wiring, graceful shutdown
internal/balancer/      Backend, Strategy (round-robin, least-connections), Pool
internal/ratelimit/     token bucket limiter and HTTP middleware
internal/config/        JSON config loading and validation
examples/backend/       demo upstream server
```

## Design notes

- **How retries work:** `httputil.ReverseProxy` reports upstream errors through `ErrorHandler`. The pool puts a pointer in the request context, the proxy writes the error into it, and the pool decides whether to retry. Nothing is written to the client until a backend succeeds.
- **Concurrency:** counters and health flags are `sync/atomic` values, so choosing a backend never takes a lock. The rate limiter uses one mutex around a map, which is enough for this scale. A sharded map would be the next step.
- **Security:** the rate limiter keys on `RemoteAddr`, not `X-Forwarded-For`, because clients can forge headers.

## Testing

```bash
go test -race ./...
go test -bench=. ./...
```

## License

MIT
