#!/bin/zsh
# Deep Thinker v3 LaunchAgent 入口
#   launchd 不读 ~/.zshrc，这里先加载用户环境（DEEPSEEK_API_KEY / workbuddy node PATH 等），
#   确保 Docker 已就绪（开机自启时 Docker Desktop 可能还没起来），再交给 scripts/run-v3.sh
#   启动 im-core / api-gateway / Adapter Host / Vite。
set -u

[ -f "$HOME/.zshrc" ] && source "$HOME/.zshrc" >/dev/null 2>&1

export PATH="$HOME/.local/bin:/usr/local/go/bin:/usr/local/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin:$PATH"

# Docker 未就绪：尝试拉起 Docker Desktop 并等待（最多 120s）；仍未就绪则退出，由 launchd 稍后重试
if ! docker info >/dev/null 2>&1; then
  open -a Docker >/dev/null 2>&1 || true
  for _i in {1..60}; do
    docker info >/dev/null 2>&1 && break
    sleep 2
  done
fi
if ! docker info >/dev/null 2>&1; then
  echo "[run-v3-daemon] Docker 未就绪，交给 launchd 稍后重试" >&2
  exit 1
fi

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
exec /bin/bash "$ROOT/scripts/run-v3.sh"
