# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project aims to follow Semantic Versioning.

## [v0.1.2] - 2026-12-14

### Fixed
- Stale CA temp-file cleanup is now ownership-based: the owner PID is embedded
  in the temp file name, and a leftover `dg-ca-<pid>-<digits>.pem` is removed
  only when the recorded owner process is no longer running and the file is
  older than 24 hours. Symlinks are skipped (not followed), and files with
  unparseable or legacy names are left untouched. This prevents deleting the
  live CA file of a running `dg` (for example a fuzz session older than 24
  hours) or of a concurrent `dg`.
- Windows process-liveness checks are fail-safe: only
  `ERROR_INVALID_PARAMETER` ("no such process") counts as dead; any other
  `OpenProcess` error counts as alive, so stale cleanup keeps the file.

### Added
- Automated test that forces a panic on the main run path (the goroutine that
  runs `executeOnce`) and verifies deferred cleanup still removes the CA file.

### Known limitations
- A panic in the proxy background `Serve` goroutine is not recovered; it
  terminates the process before deferred cleanup runs, so the CA file remains
  until the next run's stale cleanup.

## [v0.1.1] - 2026-12-10

### Added
- Stale CA temp files left by hard-killed runs are removed on a later run after 24 hours.

### Changed
- Added automated cancellation cleanup coverage for Ctrl-C-style shutdowns.

## [v0.1.0] - 2026-12-04

### Added
- Local HTTP/HTTPS chaos proxy CLI (`dg`) wrapping arbitrary child commands.
- Deterministic fault injection with seed control for latency, HTTP error, connection reset, and corrupt/truncated response bodies.
- Trace v2 recording with stable fault IDs, `(fingerprint, occurrence)` replay keys, and JSON trace save/load.
- Strict replay from trace and ddmin trace shrinking to a minimal failing fault subset.
- `fuzz` command for multi-seed runs with trace capture on failures.
- `--include-local` option and trace-persisted local-traffic behavior.
- CA generation in memory with child-process CA environment injection for supported clients.
- Real-client coverage/tests for curl, Python urllib, Node fetch; Go net/http loopback behavior documented as observed.
- CI workflow, GoReleaser config, and bilingual documentation.

### Fixed
- Plain HTTP requests tunneled through `CONNECT` by Node.js 22/24 are handled instead of failing the TLS handshake.

[Unreleased]: https://github.com/7Lavero/darkguardian/compare/v0.1.2...HEAD
[v0.1.2]: https://github.com/7Lavero/darkguardian/compare/v0.1.1...v0.1.2
[v0.1.1]: https://github.com/7Lavero/darkguardian/releases/tag/v0.1.1
[v0.1.0]: https://github.com/7Lavero/darkguardian/releases/tag/v0.1.0
