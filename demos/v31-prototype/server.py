#!/usr/bin/env python3
"""
Deep Thinker · AI 原生 IM —— v3.1 独立可交互原型 本地服务

职责只有两件事：
  1. 托管静态原型文件（index.html / styles.css / app.js）
  2. POST /api/claude-code —— 真实调用本机 `claude` CLI（headless 模式），
     作为 Demo 里的「真实 Claude Code 员工」

运行：
  python server.py            # 默认 http://localhost:8137
  python server.py --port 9000
"""

from __future__ import annotations

import argparse
import json
import os
import shutil
import subprocess
import sys
import time
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

BASE_DIR = Path(__file__).resolve().parent
WORKSPACE_DIR = BASE_DIR / "workspace"

WORKSPACE_README = """# demo-workspace

这是 Deep Thinker 原型的演示工作目录。
Claude Code 员工被 @ 时，会在这里以 headless 模式真实执行。
"""

WORKSPACE_NOTES = """# 绘本相册项目 · 便签

- 四个睡前故事：小鲸鱼找妈妈 / 月亮邮差 / 云朵面包房 / 星星修理铺
- 目标：语音 → 文字切片 → 文生图 → 可翻页的网页相册
"""


def ensure_workspace() -> None:
    WORKSPACE_DIR.mkdir(parents=True, exist_ok=True)
    readme = WORKSPACE_DIR / "README.md"
    notes = WORKSPACE_DIR / "notes.md"
    if not readme.exists():
        readme.write_text(WORKSPACE_README, encoding="utf-8")
    if not notes.exists():
        notes.write_text(WORKSPACE_NOTES, encoding="utf-8")


def find_claude() -> str | None:
    for name in ("claude", "claude.cmd", "claude.exe"):
        path = shutil.which(name)
        if path:
            return path
    return None


def run_claude(prompt: str, timeout_s: int = 150) -> dict:
    """以 headless 模式调用 claude CLI，解析 JSON 输出。"""
    claude_bin = find_claude()
    if not claude_bin:
        return {"ok": False, "error": "本机未找到 claude CLI（请确认 `claude --version` 可用）"}

    # 走 shell 以兼容 npm 全局安装的 claude.cmd 包装脚本
    cmd = (
        f'"{claude_bin}" -p - '
        f'--output-format json --max-turns 4 --permission-mode acceptEdits'
    )
    t0 = time.monotonic()
    try:
        proc = subprocess.run(
            cmd,
            input=prompt,
            capture_output=True,
            text=True,
            encoding="utf-8",
            errors="replace",
            cwd=str(WORKSPACE_DIR),
            shell=True,
            timeout=timeout_s,
        )
    except subprocess.TimeoutExpired:
        return {"ok": False, "error": f"执行超时（{timeout_s}s）"}
    except Exception as exc:  # pragma: no cover - defensive
        return {"ok": False, "error": f"启动 claude CLI 失败：{exc}"}

    elapsed_ms = int((time.monotonic() - t0) * 1000)
    stdout = (proc.stdout or "").strip()
    stderr = (proc.stderr or "").strip()

    if not stdout:
        return {
            "ok": False,
            "error": f"claude CLI 无输出（exit={proc.returncode}）：{stderr[:300]}",
            "duration_ms": elapsed_ms,
        }

    # 输出里可能带有告警前缀，取第一个 JSON 对象
    clean = stdout
    brace = clean.find("{")
    if brace > 0:
        clean = clean[brace:]
    try:
        data = json.loads(clean)
    except json.JSONDecodeError:
        # 尝试逐行解析最后一个 JSON 行
        data = None
        for line in reversed(stdout.splitlines()):
            line = line.strip()
            if line.startswith("{") and line.endswith("}"):
                try:
                    data = json.loads(line)
                    break
                except json.JSONDecodeError:
                    continue
        if data is None:
            return {
                "ok": False,
                "error": f"无法解析 claude CLI 输出：{stdout[:300]}",
                "duration_ms": elapsed_ms,
            }

    if data.get("is_error"):
        return {
            "ok": False,
            "error": str(data.get("result") or "claude CLI 返回错误"),
            "duration_ms": elapsed_ms,
        }

    return {
        "ok": True,
        "text": data.get("result", ""),
        "duration_ms": data.get("duration_ms", elapsed_ms),
        "cost_usd": data.get("total_cost_usd", 0),
        "turns": data.get("num_turns", 0),
        "stop_reason": data.get("stop_reason", ""),
    }


class DemoHandler(SimpleHTTPRequestHandler):
    """静态文件 + /api/* 路由。"""

    def __init__(self, *args, **kwargs):
        super().__init__(*args, directory=str(BASE_DIR), **kwargs)

    # ── helpers ────────────────────────────────────────────────
    def _send_json(self, status: int, payload: dict) -> None:
        body = json.dumps(payload, ensure_ascii=False).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(body)

    def _read_json(self) -> dict:
        length = int(self.headers.get("Content-Length") or 0)
        if not length:
            return {}
        raw = self.rfile.read(length)
        try:
            return json.loads(raw.decode("utf-8"))
        except Exception:
            return {}

    def end_headers(self):
        # 原型演示：禁用缓存，便于反复修改
        if self.path.endswith((".js", ".css", ".html")) or self.path == "/":
            self.send_header("Cache-Control", "no-store")
        super().end_headers()

    # ── GET ────────────────────────────────────────────────────
    def do_GET(self):
        if self.path == "/api/health":
            self._send_json(200, {
                "ok": True,
                "claude": find_claude() is not None,
                "workspace": str(WORKSPACE_DIR),
            })
            return
        if self.path == "/":
            self.path = "/index.html"
        super().do_GET()

    # ── POST ───────────────────────────────────────────────────
    def do_POST(self):
        if self.path == "/api/claude-code":
            body = self._read_json()
            prompt = str(body.get("prompt") or "").strip()
            if not prompt:
                self._send_json(400, {"ok": False, "error": "prompt 不能为空"})
                return
            # 给 Claude Code 一点点工作目录上下文
            full_prompt = (
                "你正在 Deep Thinker 原型里当一名「执行工人」AI 员工，"
                "工作目录是 demo-workspace（里面有 README.md 和 notes.md）。"
                "请用简洁的中文回复，不要提及你是被 API 调用的，直接给出工作结果即可。\n\n"
                f"任务：{prompt}"
            )
            result = run_claude(full_prompt)
            self._send_json(200 if result.get("ok") else 200, result)
            return
        self._send_json(404, {"ok": False, "error": "not found"})

    def log_message(self, fmt, *args):
        sys.stdout.write("[demo] " + (fmt % args) + "\n")


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--port", type=int, default=8137)
    parser.add_argument("--host", default="127.0.0.1")
    args = parser.parse_args()

    ensure_workspace()
    if not find_claude():
        print("[warn] 未找到 claude CLI —— 真实 Claude Code 员工将不可用；静态界面仍可演示。")

    server = ThreadingHTTPServer((args.host, args.port), DemoHandler)
    print(f"Deep Thinker · AI 原生 IM 原型已启动： http://localhost:{args.port}")
    print(f"Claude Code 工作目录： {WORKSPACE_DIR}")
    print("Ctrl+C 停止")
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        print("\n已停止")


if __name__ == "__main__":
    main()
