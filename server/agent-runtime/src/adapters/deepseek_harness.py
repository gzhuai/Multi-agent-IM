"""DeepSeek Harness（DSH）输出解析器（v3.1）。

`dsh --profile headless --json` 按行输出 JSON 事件（NDJSON）：
session / status / thinking / text / final。本模块先提供常量与纯解析函数，
适配器类在后续任务补齐。
"""

from __future__ import annotations

import json
import re
from typing import Any

DEFAULT_DSH_BIN = "/Applications/DeepSeek Harness.app/Contents/Resources/runtime/cli/bin/dsh"
DEFAULT_PROFILE = "headless"
DEFAULT_PERMISSION_MODE = "workspace-write"
DEFAULT_TIMEOUT_S = 1800.0
UNAVAILABLE_MSG = "本机未找到 DeepSeek Harness CLI（dsh 不可用）"

_ANSI_RE = re.compile(r"\x1b\[[0-9;?]*[ -/]*[@-~]")


def parse_dsh_headless_output(stdout: str) -> dict[str, Any]:
    """解析 `dsh --profile headless --json` 的 NDJSON 输出。"""
    session_id = ""
    texts: list[str] = []
    usage: dict[str, Any] = {}
    final_text = ""
    reason = ""
    clean = _ANSI_RE.sub("", stdout or "")
    for line in clean.splitlines():
        line = line.strip()
        if not line.startswith("{"):
            continue
        try:
            ev = json.loads(line)
        except json.JSONDecodeError:
            continue
        if not isinstance(ev, dict):
            continue
        typ = ev.get("type")
        if typ == "session":
            session_id = str(ev.get("sessionId") or ev.get("session_id") or session_id)
        elif typ == "text":
            t = str(ev.get("text") or "").strip()
            if t:
                texts.append(t)
        elif typ == "status":
            if ev.get("phase") == "step_end" and isinstance(ev.get("usage"), dict):
                usage = ev["usage"]
        elif typ == "final":
            session_id = str(ev.get("sessionId") or ev.get("session_id") or session_id)
            final_text = str(ev.get("text") or "").strip()
            raw_reason = ev.get("reason")
            if isinstance(raw_reason, dict):
                reason = str(raw_reason.get("kind") or "")
            elif raw_reason is not None:
                reason = str(raw_reason)
    text = final_text or "\n".join(texts).strip()
    return {"text": text, "session_id": session_id, "usage": usage, "reason": reason}
