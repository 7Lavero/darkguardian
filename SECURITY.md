# Security Policy

## Reporting a vulnerability

Please use GitHub's **private vulnerability reporting** feature: open the
repository's **Security** tab and choose **Report a vulnerability**. Do not
open a public issue for security problems.

## Security model

DarkGuardian is a local development tool. It intentionally acts as a TLS
man-in-the-middle for the child process it wraps.

Verified behaviour of the current implementation:

- A new ECDSA P-256 CA key pair and CA certificate are generated **in memory**
  for each run.
- The **CA private key is never written to disk**. Only the public CA
  certificate is exported, to a temporary PEM file created with
  `os.CreateTemp("", "dg-ca-<pid>-*.pem")`. The owner PID of the creating `dg`
  process is embedded in the file name.
- The temporary CA certificate file is created in the operating system temp
  directory (Go `os.CreateTemp` default), not in the repository or current
  working directory. On Unix-like systems, `dg` requests mode `0600`; on
  Windows, POSIX permission bits are not enforced the same way.
- Automated tests verify that the file is removed after normal command
  completion, after the child process exits non-zero, after context
  cancellation (Ctrl-C-style), and after a forced panic on the goroutine that
  runs `executeOnce` (the normal run path; `defer` cleanup during unwinding).
  In the CLI this is the main goroutine.
- A panic in a proxy goroutine is not covered by those tests. The proxy
  handlers have no custom `recover`; `net/http` recovers request-handler
  panics itself, but an unrecovered panic in the background proxy `Serve`
  goroutine terminates the process before the deferred CA-file removal runs.
- Residue from a hard kill (for example SIGKILL or Task Manager) cannot be
  cleaned by the killed process. A later run removes a residue file only when
  all of these hold: its name matches `dg-ca-<pid>-<digits>.pem`, it is a
  regular file (symlinks are inspected with `os.Lstat` and skipped, never
  followed), its modification time is older than 24 hours, and the recorded
  owner PID is no longer running. Files without a parseable owner PID,
  including legacy `dg-ca-<random>.pem` names, are never deleted, so a live
  process started by an older `dg` binary cannot lose its CA file.
- Owner liveness is checked with `OpenProcess` + `GetExitCodeProcess` on
  Windows (a terminated process that still has an open handle is reported
  dead) and with `kill(pid, 0)` on Unix-like systems (`EPERM` counts as
  alive). Tests were executed on Windows. Linux and macOS builds were
  cross-compiled but not executed in this environment.
- Stale-file cleanup relies on PIDs, so processes in separate PID namespaces
  sharing one temp directory are not distinguished.
- The CA is not created in or installed into any system trust store, and no OS
  command is invoked to install it.
- The CA is injected **only into the child process environment**, through
  `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE`,
  `NODE_EXTRA_CA_CERTS` and `GIT_SSL_CAINFO`. The child also receives
  `HTTP_PROXY`, `HTTPS_PROXY` and `ALL_PROXY` pointing at the local proxy.
- If any of those CA bundle variables already points to an existing file, its
  contents are appended to the temporary PEM. The original file is read only
  and is never modified.
- Leaf certificates are generated in memory, cached per normalized hostname
  for the lifetime of the run, and are not persisted.
- The proxy listens on `127.0.0.1` on an ephemeral port. By default loopback
  hosts are added to `NO_PROXY` for the child, so local services are not
  intercepted. `--include-local` removes those defaults while preserving any
  user-provided `NO_PROXY`/`no_proxy` entries.
- Traces are written to local JSON files. They contain commands, URLs and
  injected fault parameters, but no certificate private keys.

## Trust boundary

Any process launched through `dg` is given a CA that trusts the local proxy.
Do not use `dg` to wrap commands that handle production credentials unless you
understand that their TLS traffic is being terminated locally. Clients that
use the operating system trust store instead of the environment variables
listed above are not covered; see the README for verified client support.
