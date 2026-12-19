#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
GO_BIN="${GO_BIN:-$(command -v go || echo /usr/local/go/bin/go)}"
TMPDIR_BASE="${TMPDIR:-/tmp}/ai-gateway-e2e"
mkdir -p "$TMPDIR_BASE"
BIN="$TMPDIR_BASE/ai-gateway-e2e"
CFG="$TMPDIR_BASE/aigw-dashboard-e2e.yaml"
DB="$TMPDIR_BASE/aigw-dashboard-e2e.db"
LOG="$TMPDIR_BASE/aigw-dashboard-e2e.log"
ADDR="127.0.0.1:18099"

rm -f "$DB" "$LOG"
cat > "$CFG" <<YAML
server:
  host: 127.0.0.1
  port: 18099
admin:
  token: "test-admin-token"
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
DOM=$("$CHROME_PATH" --headless=new --no-sandbox --disable-gpu --virtual-time-budget=3000 --dump-dom "http://$ADDR/dashboard/" 2>/dev/null)
echo "$DOM" | grep -q "AI Gateway"
echo "$DOM" | grep -q "Admin login"
echo "dashboard-e2e: ok"
