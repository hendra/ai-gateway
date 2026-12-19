#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
GO_BIN="${GO_BIN:-$(command -v go || echo /usr/local/go/bin/go)}"
TMPDIR_BASE="${TMPDIR:-/tmp}/ai-gateway-e2e"
mkdir -p "$TMPDIR_BASE"
BIN="$TMPDIR_BASE/ai-gateway-e2e-interactive"
CFG="$TMPDIR_BASE/aigw-dashboard-e2e-interactive.yaml"
DB="$TMPDIR_BASE/aigw-dashboard-e2e-interactive.db"
LOG="$TMPDIR_BASE/aigw-dashboard-e2e-interactive.log"
ADDR="127.0.0.1:18109"
ADMIN_TOKEN="test-admin-token"

rm -f "$DB" "$LOG"
cat > "$CFG" <<YAML
server:
  host: 127.0.0.1
  port: 18109
admin:
  token: "$ADMIN_TOKEN"
auth:
  enabled: true
  api_keys:
    - "global-test-key"
storage:
  driver: sqlite
  dsn: "$DB"
providers:
  mock:
    type: mock
    model: mock-model
routes:
  default:
    strategy: priority
    targets:
      - provider: mock
        model: mock-model
YAML

CGO_ENABLED=0 "$GO_BIN" build -o "$BIN" "$ROOT/cmd/ai-gateway"
"$BIN" start --config "$CFG" >"$LOG" 2>&1 &
PID=$!
cleanup() { kill "$PID" >/dev/null 2>&1 || true; wait "$PID" >/dev/null 2>&1 || true; }
trap cleanup EXIT

for i in $(seq 1 50); do
  if curl -sf "http://$ADDR/healthz" >/dev/null; then break; fi
  sleep 0.2
done
curl -sf "http://$ADDR/healthz" | grep -q '"status":"ok"'

export AIGW_BASE_URL="http://$ADDR"
export AIGW_ADMIN_TOKEN="$ADMIN_TOKEN"
CHROME_PATH="${CHROME_PATH:-$(command -v google-chrome || command -v google-chrome-stable || command -v chromium-browser || command -v chromium || true)}"
if [ -n "$CHROME_PATH" ] && ! command -v "$CHROME_PATH" >/dev/null 2>&1 && [ ! -x "$CHROME_PATH" ]; then
  CHROME_PATH="$(command -v google-chrome || command -v google-chrome-stable || command -v chromium-browser || command -v chromium || true)"
fi
if [ -z "$CHROME_PATH" ]; then
  echo "no chrome binary found" >&2
  exit 1
fi
if command -v "$CHROME_PATH" >/dev/null 2>&1; then
  CHROME_PATH="$(command -v "$CHROME_PATH")"
fi
export CHROME_PATH

node "$ROOT/scripts/dashboard-e2e-interactive.mjs"
