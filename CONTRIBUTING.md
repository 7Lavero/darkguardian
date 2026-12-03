# Contributing to DarkGuardian

Thanks for helping improve `dg`.

## Requirements

- Go 1.22 or newer. CI runs the test suite with Go 1.22.x and Go 1.27.x.
- Optional, for the real-client tests: `curl`, `python`, and `node` on `PATH`.
  Tests skip a client when its executable is missing.
- A C compiler (`gcc` or equivalent) for `go test -race`; CI provides one.

## Build and test

```bash
git clone https://github.com/7Lavero/darkguardian.git
cd darkguardian
go mod download
go build ./...
go vet ./...
go test ./...
gofmt -l .
```

Run the race detector when a C toolchain is available:

```bash
go test -race ./...
```

The Windows smoke test uses a temporary Python HTTP server:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\test.ps1
```

## Reproducibility rules

Changes must preserve trace compatibility and deterministic replay:

- Trace version 2 records a stable fault ID derived from ordered fields, plus
  the request fingerprint and occurrence.
- Replay must not use a PRNG. It reapplies recorded faults by
  `(fingerprint, occurrence)` and reports warnings for unmatched entries.
- Random decisions must stay deterministic for a given seed, independent of
  request arrival order under concurrency.
- Any trace-format change needs validation, round-trip tests, and a version
  decision.

## Code style

- Run `gofmt`. The CI workflow rejects unformatted Go files.
- Keep changes focused; avoid unrelated refactors.
- Add tests for behavior changes, especially replay, shrinking, proxy
  forwarding, and environment construction.
- Error messages should be actionable and should not leak credentials, CA
  private keys, or full environment dumps.

## Commits and pull requests

Use Conventional Commit prefixes, for example:

```text
fix: stable fault identity across concurrency
feat: allow loopback traffic through the proxy
ci: add test workflow and release configuration
docs: document local traffic and client coverage
test: cover replay warnings
```

A pull request should:

1. Build and pass `go vet ./...` and `go test ./...`.
2. Include tests for new behavior.
3. Update the README (English and French) when user-facing behavior changes.
4. Avoid committing generated traces, `dg.exe`, temporary CA files, or secrets.

## Releases

Release configuration lives in `.goreleaser.yaml`. Releases are built from
tags and stay as drafts by default. Do not publish a release or push tags from
a pull request.

## Security

Do not open a public issue for a vulnerability. Follow [SECURITY.md](SECURITY.md).

## License

By contributing, you agree that your contribution is licensed under the MIT
License in [LICENSE](LICENSE).
