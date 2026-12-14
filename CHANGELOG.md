# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project aims to follow Semantic Versioning.

## [v0.1.2] - 2026-12-14

### Fixed
- Stale CA temp-file cleanup no longer deletes the live CA file of a running
  `dg` (for example a fuzz session older than 24 hours) or of a concurrent
  `dg`. The owner PID is now embedded in the temp file name and cleanup only
  removes files whose recorded owner process is no longer running.
- Cleanup only considers regular files whose name matches
  `dg-ca-<pid>-<digits>.pem`; symlinks are not followed and unparseable or
  legacy names are left untouched.

### Added
- Automated test that forces a panic in the run path and verifies the CA file
  is still removed by deferred cleanup.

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
