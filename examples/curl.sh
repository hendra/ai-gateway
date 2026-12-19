#!/usr/bin/env bash
set -euo pipefail

curl -sS http://127.0.0.1:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer ${AI_GATEWAY_API_KEY:-YOUR_PROJECT_API_KEY}" \
  -d '{
    "model": "mock",
    "messages": [{"role":"user","content":"Hello from curl"}]
  }'
