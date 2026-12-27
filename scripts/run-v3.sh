#!/usr/bin/env bash
# ============================================================================
# Deep Thinker · AI 原生 IM —— v3.0 本地一键启动
#   基础设施 (PG/Redis/MinIO) → 迁移 + 演示种子 → im-core → Adapter Host → 前端
# 用法: bash scripts/run-v3.sh
# ============================================================================
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

echo "[1/5] 启动基础设施 (PostgreSQL / Redis / MinIO)..."
docker compose -f deploy/docker-compose.dev.yml up -d postgres redis minio

echo "[2/5] 等待 PostgreSQL 就绪..."
for _ in $(seq 1 30); do
  if docker exec maim-postgres pg_isready -U maim -d multiagent >/dev/null 2>&1; then
    break
  fi
  sleep 1
done

echo "[3/5] 应用 v3 迁移 + 演示种子数据..."
docker exec -i maim-postgres psql -U maim -d multiagent -v ON_ERROR_STOP=1 < deploy/migrations/02-v3.sql
docker exec -i maim-postgres psql -U maim -d multiagent -v ON_ERROR_STOP=1 < scripts/seed-v3-demo.sql
docker exec -i maim-postgres psql -U maim -d multiagent -v ON_ERROR_STOP=1 < deploy/migrations/03-unread.sql
docker exec -i maim-postgres psql -U maim -d multiagent -v ON_ERROR_STOP=1 < deploy/migrations/04-approvals.sql
docker exec -i maim-postgres psql -U maim -d multiagent -v ON_ERROR_STOP=1 < deploy/migrations/05-documents.sql
docker exec -i maim-postgres psql -U maim -d multiagent -v ON_ERROR_STOP=1 < deploy/migrations/06-review-workflow.sql
docker exec -i maim-postgres psql -U maim -d multiagent -v ON_ERROR_STOP=1 < deploy/migrations/07-approval-mode.sql
docker exec -i maim-postgres psql -U maim -d multiagent -v ON_ERROR_STOP=1 < deploy/migrations/08-quick-prompts.sql

echo "[4/5] 启动 im-core (:8080)、API Gateway (:3000) 与 agent-runtime / Adapter Host (:50051)..."
( cd server/im-core && go run ./cmd/server/main.go ) &
IM_CORE_PID=$!
( cd server/api-gateway && go run ./cmd/server/main.go ) &
GATEWAY_PID=$!
( cd server/agent-runtime && PY=python; [ -x .venv/bin/python ] && PY=.venv/bin/python; IM_CORE_URL="http://localhost:8080" "$PY" -m agent_runtime.app ) &
RUNTIME_PID=$!

cleanup() {
  kill "$IM_CORE_PID" "$GATEWAY_PID" "$RUNTIME_PID" 2>/dev/null || true
}
trap cleanup EXIT INT TERM

sleep 2
echo "[5/5] 启动前端 (:5173)..."
echo ""
echo "  ✅ 打开 http://localhost:5173（登录页：dev / dev123456）"
echo "     - 消息页 @某个员工（或直接发消息让群主兜底）"
echo "     - Claude Code 工人是真实本机 claude CLI"
echo "     - Ctrl+C 停止 im-core / agent-runtime / 前端（基础设施用 docker compose down 停止）"
echo ""
( cd client/web && npm run dev )
