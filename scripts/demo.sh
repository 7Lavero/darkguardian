#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/dg-demo.XXXXXX")"
cleanup() {
  if [[ -n "${SERVER_PID:-}" ]] && kill -0 "$SERVER_PID" 2>/dev/null; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  rm -rf "$WORK"
}
trap cleanup EXIT

echo "+ go build -o dg ./cmd/dg"
(cd "$ROOT" && go build -o "$WORK/dg" ./cmd/dg)

cat > "$WORK/darkguardian.yaml" <<'YAML'
version: 1
rules:
  - name: demo
    match_host: "*"
    match_path: "*"
    faults:
      - type: http_error
        probability: 1.0
        status_codes: [503]
YAML

mkdir -p "$WORK/site"
cat > "$WORK/site/index.html" <<'HTML'
ok
HTML

echo "+ python3 -m http.server 18080 --bind 127.0.0.1"
(cd "$WORK/site" && python3 -m http.server 18080 --bind 127.0.0.1 >"$WORK/server.log" 2>&1) &
SERVER_PID=$!
sleep 1

cd "$WORK"
echo "+ ./dg run --include-local --seed 42 -- curl --fail -sS http://127.0.0.1:18080/"
set +e
./dg run --include-local --seed 42 -- curl --fail -sS http://127.0.0.1:18080/
RUN_STATUS=$?
set -e
echo "run exit: $RUN_STATUS"

echo "+ ./dg replay .dg-trace.json"
set +e
./dg replay .dg-trace.json
REPLAY_STATUS=$?
set -e
echo "replay exit: $REPLAY_STATUS"

echo "+ ./dg replay --shrink .dg-trace.json"
set +e
./dg replay --shrink .dg-trace.json
SHRINK_STATUS=$?
set -e
echo "shrink exit: $SHRINK_STATUS"
