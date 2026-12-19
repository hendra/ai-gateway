#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
GO_BIN="${GO_BIN:-$(command -v go || echo /usr/local/go/bin/go)}"
cd "$ROOT"

echo "== Go microbenchmarks =="
CGO_ENABLED=0 /usr/local/go/bin/go test ./internal/routing -run '^$' -bench . -benchmem -count=3

echo
echo "== Local HTTP smoke benchmark (mock provider) =="
TMPDIR_BASE="${TMPDIR:-/tmp}/ai-gateway-bench"
mkdir -p "$TMPDIR_BASE"
BIN="$TMPDIR_BASE/ai-gateway-bench"
CFG="$TMPDIR_BASE/aigw-bench.yaml"
DB="$TMPDIR_BASE/aigw-bench.db"
ADDR="127.0.0.1:18100"
rm -f "$DB"
cat > "$CFG" <<YAML
server:
  host: 127.0.0.1
  port: 18100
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
  mock:
    strategy: priority
    targets:
      - provider: mock
        model: mock-model
YAML
CGO_ENABLED=0 "$GO_BIN" build -o "$BIN" ./cmd/ai-gateway
"$BIN" start --config "$CFG" >"$TMPDIR_BASE/aigw-bench.log" 2>&1 &
PID=$!
cleanup() { kill "$PID" >/dev/null 2>&1 || true; wait "$PID" >/dev/null 2>&1 || true; }
trap cleanup EXIT
for i in $(seq 1 50); do
  if curl -sf "http://$ADDR/healthz" >/dev/null; then break; fi
  sleep 0.1
done
# Simple reproducible loop (no external load tool required)
START=$(date +%s%N)
N=200
for i in $(seq 1 $N); do
  curl -sf "http://$ADDR/v1/chat/completions" \
    -H 'Content-Type: application/json' \
    -d '{"model":"mock","messages":[{"role":"user","content":"ping"}]}' >/dev/null
done
END=$(date +%s%N)
ELAPSED_MS=$(( (END-START)/1000000 ))
echo "requests=$N elapsed_ms=$ELAPSED_MS avg_ms=$((ELAPSED_MS/N))"
