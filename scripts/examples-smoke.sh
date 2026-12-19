#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN="/tmp/ai-gateway-smoke-bin"
CFG="/tmp/ai-gateway-smoke-config.yaml"
LOG="/tmp/ai-gateway-smoke.log"
PORT="${PORT:-18080}"

cat > "$CFG" <<YAML
server:
  host: 127.0.0.1
  port: ${PORT}
  mode: standalone
storage:
  driver: sqlite
  dsn: /tmp/ai-gateway-smoke.db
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
logging:
  level: error
YAML

cd "$ROOT"
CGO_ENABLED=0 /usr/local/go/bin/go build -o "$BIN" ./cmd/ai-gateway
"$BIN" start --config "$CFG" >"$LOG" 2>&1 &
PID=$!
cleanup() { kill "$PID" >/dev/null 2>&1 || true; wait "$PID" >/dev/null 2>&1 || true; }
trap cleanup EXIT

for i in $(seq 1 50); do
  if curl -sf "http://127.0.0.1:${PORT}/healthz" >/dev/null; then break; fi
  sleep 0.2
done

echo "== curl =="
AI_GATEWAY_BASE_URL="http://127.0.0.1:${PORT}/v1" AI_GATEWAY_API_KEY=dev bash examples/curl.sh | sed -n '1,5p'

echo "== python stdlib =="
python3 - <<PY
import json, urllib.request
req = urllib.request.Request(
    'http://127.0.0.1:${PORT}/v1/chat/completions',
    data=json.dumps({"model":"mock","messages":[{"role":"user","content":"Hello from Python stdlib"}]}).encode(),
    headers={"Content-Type":"application/json","Authorization":"Bearer dev"}
)
resp = urllib.request.urlopen(req, timeout=10)
body = json.loads(resp.read())
print(body["choices"][0]["message"]["content"])
PY

echo "== node fetch =="
node - <<JS
const resp = await fetch('http://127.0.0.1:${PORT}/v1/chat/completions', {
  method:'POST',
  headers:{'Content-Type':'application/json','Authorization':'Bearer dev'},
  body: JSON.stringify({model:'mock', messages:[{role:'user', content:'Hello from Node fetch'}]})
});
const body = await resp.json();
console.log(body.choices[0].message.content);
JS

echo "SMOKE_OK"
