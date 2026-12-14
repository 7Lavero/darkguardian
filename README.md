# DarkGuardian (`dg`)

English | [Français](README.fr.md)

[![CI](https://github.com/7Lavero/darkguardian/actions/workflows/ci.yml/badge.svg)](https://github.com/7Lavero/darkguardian/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/7Lavero/darkguardian?sort=semver)](https://github.com/7Lavero/darkguardian/releases/latest)
[![Go Reference](https://pkg.go.dev/badge/github.com/7Lavero/darkguardian.svg)](https://pkg.go.dev/github.com/7Lavero/darkguardian)
[![License: MIT](https://img.shields.io/github/license/7Lavero/darkguardian)](LICENSE)

A **local, deterministic, replayable** chaos engineering CLI. `dg` wraps any command in an HTTP/HTTPS proxy that injects network faults, records every decision in a JSON trace, replays that trace exactly, and shrinks a failing trace to the minimal fault set that still triggers the crash.

No Docker, no Kubernetes, no daemon: one binary.

## The problem

Network failures are intermittent and hard to reproduce: a 503 here, a reset there, a truncated body under load. Existing proxies can simulate faults, but once a test fails, reproducing the exact same failure is still manual. `dg` records every fault decision in a trace, replays that trace exactly, and `--shrink` reduces it to the minimal fault set that still triggers the failure.

## How is this different?

- **Toxiproxy** is a general-purpose proxy commonly used to simulate network conditions, often run as a separate service in test environments. **mitmproxy** is a general-purpose interactive HTTP(S) proxy for inspecting and modifying traffic.
- DarkGuardian focuses on deterministic replay of exact fault decisions from a recorded trace and ddmin shrinking of a failing trace to a minimal fault set, with zero infrastructure (single binary, no daemon).
- DarkGuardian does **not** inject raw TCP/UDP faults; it targets HTTP/HTTPS traffic proxied through it. HTTPS interception for clients that use the system trust store requires extra setup. It is not an interactive traffic inspection UI.

## Installation

Download a prebuilt binary from the [latest release](https://github.com/7Lavero/darkguardian/releases/latest), or use a package manager:

```bash
# macOS / Linux
brew install 7Lavero/tap/darkguardian
```

```powershell
# Windows
scoop bucket add darkguardian https://github.com/7Lavero/scoop-bucket
scoop install darkguardian
```

Or build from source:

```bash
go install github.com/7Lavero/darkguardian/cmd/dg@latest
# or, from the repository:
go build -o dg ./cmd/dg
```

On recent macOS, build with a recent Go toolchain (Go 1.24 or newer); older toolchains may produce binaries rejected by dyld.

## Quickstart (30 seconds)

Start a local target in another terminal:

```bash
python -m http.server 18080 --bind 127.0.0.1
```

Create `chaos.yaml`:

```yaml
version: 1
rules:
  - name: inject-503
    faults:
      - type: http_error
        probability: 1.0
        status_codes: [503]
```

Then run, replay, and shrink:

```bash
dg run --config chaos.yaml --include-local --seed 42 -- curl --fail -sS http://127.0.0.1:18080/
# [DG] seed=42
# [DG] #0001 GET 127.0.0.1/ (occ 1) -> INJECT status=503
# [DG] trace saved to .dg-trace.json
dg replay .dg-trace.json
dg replay --shrink .dg-trace.json
```

![DarkGuardian demo](docs/demo.gif)

`dg init` generates a commented config with probabilistic defaults. If `--seed` is omitted (and `defaults.seed` is absent from the config), a random seed is generated and printed. On a non-zero exit code, the trace is saved to `.dg-trace.json` and the replay command is printed.

## Example session

Real transcript captured on Windows by `powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\demo.ps1` (noise shortened; no lines invented):

```text
+ go build -o dg.exe ./cmd/dg
+ python -m http.server 18080 --bind 127.0.0.1
+ .\dg.exe run --include-local --seed 42 -- curl.exe --fail -sS http://127.0.0.1:18080/
[DG] seed=42
[DG] #0001 GET 127.0.0.1/ (occ 1) -> INJECT status=503
curl: (22) The requested URL returned error: 503
[DG] trace saved to .dg-trace.json
[DG] replay with: dg replay .dg-trace.json
run exit: 22
+ .\dg.exe replay .dg-trace.json
[DG] replay seed=42 command="curl.exe --fail -sS http://127.0.0.1:18080/"
[DG] #0001 GET 127.0.0.1/ (occ 1) -> INJECT status=503
curl: (22) The requested URL returned error: 503
replay exit: 22
+ .\dg.exe replay --shrink .dg-trace.json
[DG] replay seed=42 command="curl.exe --fail -sS http://127.0.0.1:18080/"
[DG] shrink #1: testing 1 fault(s)
curl: (22) The requested URL returned error: 503
[DG] shrink #2: testing 0 fault(s)
ok
[DG] reduced 1 -> 1 fault(s) in 2 replay(s)
[DG] minimal trace saved to .dg-trace.min.json
[DG] replay with: dg replay .dg-trace.min.json
[DG] #0001 GET 127.0.0.1/ (occ 1) -> INJECT status=503
curl: (22) The requested URL returned error: 503
shrink exit: 22
```

## Commands

| Command | Description |
| --- | --- |
| `dg init [--force]` | Creates a commented `darkguardian.yaml` with default rules. |
| `dg run [--seed N] [--config path] [--out trace.json] [--include-local] -- <cmd> [args...]` | Runs the command behind the proxy. |
| `dg replay [--shrink] [--include-local] <trace.json>` | Replays recorded faults; `--shrink` isolates the minimal subset. |
| `dg fuzz [--runs 20] [--concurrency 1] [--keep-going] [--include-local] -- <cmd> [args...]` | Tries multiple seeds and saves traces for failures. |

Options for `run`/`fuzz` must come before `--`; everything after it is passed through to the child command unchanged.

## Configuration

```yaml
version: 1
defaults:
  seed: 42          # optional; --seed takes precedence
rules:
  - name: "api-instability"
    match_host: "*"     # "*", wildcard (*, ?) or "re:<regex>"
    match_path: "*"     # path only, no query string
    faults:
      - type: "latency"
        probability: 0.20
        min_ms: 300
        max_ms: 2000
      - type: "http_error"
        probability: 0.10
        status_codes: [500, 502, 503, 429]
      - type: "connection_reset"
        probability: 0.05
      - type: "corrupt_body"
        probability: 0.05
        corrupt_ratio: 0.02   # fraction of returned bytes (default 0.02)
        truncate: false       # true = cut the body instead of corrupting it
```

| Type | Parameters | Effect |
| --- | --- | --- |
| `latency` | `min_ms`, `max_ms` | Waits a random duration before forwarding. |
| `http_error` | `status_codes` | Returns an error status directly, without calling upstream. |
| `connection_reset` | — | Closes the connection abruptly. |
| `corrupt_body` | `corrupt_ratio`, `truncate` | Corrupts or truncates the upstream response body. |

All matching rules are evaluated; latencies add up, the first `http_error` wins, and a `connection_reset` short-circuits the response. A request without faults is logged as `-> PASS`.

## Replay and shrinking

The trace (version 2) stores the seed, the exact command, and for each request its `METHOD host/path` fingerprint, its per-fingerprint occurrence number, and the applied faults with a stable ID. A fault ID is a FNV-1a 64 hash over ordered fields; it depends neither on the sequence number nor on the arrival order of concurrent requests. Replay uses **no PRNG**: it strictly reapplies the recorded faults, matched by `(fingerprint, occurrence)`. A request with no recorded fault, or a fault that was never triggered, produces a warning.

`--shrink` applies the ddmin algorithm: it progressively removes blocks of faults while the application still fails, then writes `<trace>.min.json`. Each trial starts a fresh child process, so command side effects (files, databases, external calls) are replayed on every trial.

## Local traffic

By default, `localhost`, `127.0.0.1`, and `::1` are added to `NO_PROXY`: local services do not go through the proxy. `--include-local` (available on `run`, `replay`, and `fuzz`) removes those defaults while preserving any existing `NO_PROXY`/`no_proxy` values. The choice is recorded in the trace (`include_local`) and reused by `dg replay`.

```bash
dg run --include-local --seed 42 -- curl http://127.0.0.1:8080/api/users
```

Observed on Windows with `dg run --include-local` and a local Python HTTP server:

| Client | Loopback via proxy with `--include-local` | Notes |
| --- | --- | --- |
| curl | yes | Tested with `curl.exe --fail -sS http://127.0.0.1:18084/`; injected 503 observed. |
| Python `urllib` | yes | Tested with `python -c ... urllib.request ... http://127.0.0.1:18084/`; injected 503 observed. |
| Node.js `fetch` (`NODE_USE_ENV_PROXY=1`) | yes | Tested with `node -e ... fetch('http://127.0.0.1:18084/')`; injected 503 observed. |
| Go `net/http` | no (observed) | Tested with a tiny Go client (`testdata/gohttpclient/main.go`). With `--include-local`, `http://127.0.0.1:18081/` and `http://127.0.0.2:18081/` returned `200` (proxy bypassed); `http://192.168.56.1:18081/` returned injected `503`. Go's loopback proxy behavior was observed, not assumed. |
| Go `net/http` HTTPS through proxy | untested | Not covered by this local loopback matrix. |
| Java/system trust store clients | untested | Not covered; system trust store configuration is separate from injected CA env vars. |

## HTTPS

The proxy accepts normal HTTP and `CONNECT` tunnels. TLS inside a `CONNECT` tunnel is intercepted with a certificate authority generated in memory for each run. Plain HTTP inside a `CONNECT` tunnel is also supported, which is required by Node.js 22/24. The CA certificate is written to a temporary file and injected into the child environment through `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE`, `NODE_EXTRA_CA_CERTS`, and `GIT_SSL_CAINFO`. Existing bundles referenced by those variables are appended to the temporary file.

`dg` sets `NODE_USE_ENV_PROXY=1` and `NODE_EXTRA_CA_CERTS` automatically for the child process; Node.js users do not need to set anything. Built-in proxy support requires Node.js 22.21+ (or 24.5+ for `http.request`/`https.request` and 24.0+ for `fetch()`); see the [official Node.js documentation](https://nodejs.org/learn/http/enterprise-network-configuration).

| Client | HTTP through proxy | HTTPS with injected CA |
| --- | --- | --- |
| curl Schannel (Windows) | tested | not covered: uses the Windows certificate store |
| Python `urllib` | tested | tested |
| Node.js `fetch` (`NODE_USE_ENV_PROXY=1`) | tested (Node 22/24/26) | tested (Node 22/24/26) |
| curl OpenSSL | supported through environment variables | requires an OpenSSL build; not covered by local tests |
| Git OpenSSL | supported through `GIT_SSL_CAINFO` | not covered by local tests |

Clients that use the system certificate store (Java, Schannel on Windows, browsers) must be configured separately or used over HTTP.

## Known limitations

Ctrl-C cleanup is covered by an automated cancellation test. A forced panic on the goroutine that runs `executeOnce` (the normal run path; in the CLI this is the main goroutine) is covered by an automated test that verifies deferred removal of the CA file. A panic in a proxy goroutine is not covered by that test: the proxy handlers have no custom `recover`, `net/http` recovers request-handler panics itself, but an unrecovered panic in the background proxy `Serve` goroutine would terminate the process before the CA cleanup defer runs. A hard kill (or such an unrecovered panic) can still leave the public certificate file; a later run removes a leftover only if its `dg-ca-<pid>-<digits>.pem` name records an owner PID that is no longer running and the file is older than 24 hours. Files without a parseable owner PID are left untouched.

## Development

```bash
go build ./...
go test ./...
go test -race ./...   # requires cgo and a C compiler
go vet ./...
gofmt -l .
```

## Feedback

Questions and ideas: [GitHub Discussions](https://github.com/7Lavero/darkguardian/discussions). Bugs and feature requests: [issues](https://github.com/7Lavero/darkguardian/issues).

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). To report a vulnerability, follow [SECURITY.md](SECURITY.md).

## License

MIT; see [LICENSE](LICENSE).
