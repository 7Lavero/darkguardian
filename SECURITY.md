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
  `os.CreateTemp("", "dg-ca-*.pem")` (file name pattern `dg-ca-*.pem`).
- The temporary CA certificate file is created in the operating system temp
  directory (Go `os.CreateTemp` default), not in the repository or current
  working directory. On Unix-like systems, `dg` requests mode `0600`; on
  Windows, POSIX permission bits are not enforced the same way.
- The file is removed by `dg` during normal cleanup with `defer` after the run
  returns (including command failure paths covered by tests). `dg` also runs
  under a signal-aware context in `cmd/dg/main.go` (`os.Interrupt`), so normal
  Ctrl-C handling goes through the command/context path; platform-specific
  hard-kill behavior can still bypass cleanup.
- If the `dg` process is hard-killed, the public CA certificate file can remain
  in the temp directory. It is not a secret (it contains only the public
  certificate), but users may delete leftover `dg-ca-*.pem` files manually.
  DarkGuardian does not add stale-file cleanup.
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
