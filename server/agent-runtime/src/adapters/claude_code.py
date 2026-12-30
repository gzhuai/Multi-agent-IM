"""ClaudeCodeAdapter — 真实执行工人适配器（P2-4）。

复用 connector/claude_code_cli.py 的命令形态：headless 调用本机 claude CLI：

    claude -p - --output-format json --max-turns N --permission-mode acceptEdits

prompt 走 stdin，cwd = placement.workspace（或默认 data/adapters/claude_code/<agent_id>）。
回复带 `real=True` 与 tool_blocks（claude -p · turns · cost · 耗时）。
"""

from __future__ import annotations

import asyncio
import json
import logging
import os
import shutil
from typing import Any, Awaitable, Callable

from adapters.base import (
    CAP_CHAT,
    CAP_EVENTS,
    CAP_PROVISION,
    AdapterContext,
    AdapterError,
    AdapterUnavailableError,
    AgentPlatformAdapter,
    build_reply,
    envelope_channel,
    envelope_target,
    envelope_text,
    format_documents_for_prompt,
    approval_mode_off,
    format_review_for_prompt,
    progress_heartbeat,
    register_adapter,
    collab_channel_hint,
    requester_report_hint,
    stage_report_hint,
    wrapup_report_hint,
    review_auto_approve,
)
from adapters.docs import write_role_docs

logger = logging.getLogger(__name__)

DEFAULT_MAX_TURNS = 4
DEFAULT_PERMISSION_MODE = "acceptEdits"
DEFAULT_TIMEOUT_S = 1800.0

RunnerFn = Callable[[list[str], str, str], Awaitable[tuple[int, str, str]]]


def parse_claude_cli_output(stdout: str) -> dict[str, Any]:
    """解析 `claude --output-format json` 输出（容忍告警前缀 / BOM）；失败返回 {}。"""
    clean = (stdout or "").lstrip("﻿").strip()
    if not clean:
        return {}
    idx = clean.find("{")
    if idx > 0:
        clean = clean[idx:]
    try:
        data = json.loads(clean)
        return data if isinstance(data, dict) else {}
    except json.JSONDecodeError:
        for line in reversed(clean.splitlines()):
            line = line.strip()
            if line.startswith("{") and line.endswith("}"):
                try:
                    data = json.loads(line)
                    if isinstance(data, dict):
                        return data
                except json.JSONDecodeError:
                    continue
    return {}


@register_adapter("claude_code")
class ClaudeCodeAdapter(AgentPlatformAdapter):
    name = "claude_code"
    capabilities = {CAP_CHAT, CAP_PROVISION, CAP_EVENTS}

    def __init__(
        self,
        context: AdapterContext | None = None,
        *,
        which=shutil.which,
        runner: RunnerFn | None = None,
        timeout_s: float = DEFAULT_TIMEOUT_S,
    ):
        super().__init__(context)
        self._which = which
        self._runner = runner
        self.timeout_s = timeout_s

    def cli_available(self) -> bool:
        try:
            return self._which("claude") is not None
        except Exception:  # pragma: no cover - defensive
            return False

    def is_available(self) -> bool:
        return self._runner is not None or self.cli_available()

    async def health_check(self) -> bool:
        return self.is_available()

    # ── 安置 ────────────────────────────────────────────────────

    async def provision(self, spec: dict[str, Any]) -> dict[str, Any]:
        agent_id = str(spec.get("agent_id") or "").strip()
        if not agent_id:
            raise AdapterError("agent_id is required for claude_code provision")
        workspace = spec.get("workspace") or os.path.join(self.ctx.data_dir, "claude_code", agent_id)
        try:
            written = write_role_docs(workspace, spec)
        except OSError as exc:
            raise AdapterError(f"cannot write workspace: {exc}") from exc
        return {
            "agent_id": agent_id,
            "platform": "claude_code",
            "endpoint": "cli://local/claude-code",
            "workspace": workspace,
            "channels": spec.get("channels") or ["内部 IM"],
            "status": "active",
            "config": {
                "max_turns": int(spec.get("max_turns") or DEFAULT_MAX_TURNS),
                "permission_mode": spec.get("permission_mode") or DEFAULT_PERMISSION_MODE,
                "require_approval": spec.get("require_approval", True),
                "docs": written,
            },
        }

    # ── 消息 ────────────────────────────────────────────────────

    async def send(self, placement: dict[str, Any], envelope: dict[str, Any]) -> dict[str, Any]:
        if not self.is_available():
            raise AdapterUnavailableError("本机未找到 claude CLI（claude --version 不可用）")

        emp_id, emp_name = envelope_target(envelope)
        agent_id = str(placement.get("agent_id") or emp_id or "")
        agent_name = emp_name or str(placement.get("agent_name") or agent_id)
        channel_id = envelope_channel(envelope)

        cfg = placement.get("config") or {}
        max_turns = int(cfg.get("max_turns") or DEFAULT_MAX_TURNS)
        perm = str(cfg.get("permission_mode") or DEFAULT_PERMISSION_MODE)
        workspace = str(placement.get("workspace") or os.path.join(self.ctx.data_dir, "claude_code", agent_id))
        try:
            os.makedirs(workspace, exist_ok=True)
        except OSError as exc:
            raise AdapterError(f"cannot create workspace: {exc}") from exc

        prompt = self._build_prompt(envelope)
        args = [
            "claude", "-p", "-",
            "--output-format", "json",
            "--max-turns", str(max_turns),
            "--permission-mode", perm,
        ]

        # HIGH 风险操作需人类审批（v3.1）：默认开启，可在 placement.config.require_approval=false 关闭
        if self._approval_required(cfg) and not review_auto_approve(envelope) and not approval_mode_off(envelope):
            approved = await self.ctx.approvals.request(
                agent_id=agent_id,
                agent_name=agent_name,
                channel_id=channel_id,
                tool_name="claude -p",
                action_description=f"执行 Claude Code 任务：{(envelope_text(envelope) or '').strip()[:120]}",
                risk_level="high",
                tool_params={
                    "prompt": prompt[:300],
                    "workspace": workspace,
                    "permission_mode": perm,
                    "max_turns": max_turns,
                },
                timeout_s=cfg.get("approval_timeout_s"),
            )
            if not approved:
                reply_text = "❌ 操作未获人类批准（已拒绝或超时），本次任务已取消。"
                await self.ctx.event(agent_id, agent_name, "agent_done", {"channel_id": channel_id})
                await self.ctx.reply(build_reply(envelope, agent_id, agent_name, reply_text))
                return {"dispatched": False, "approved": False, "reply_text": reply_text}

        await self.ctx.event(
            agent_id, agent_name, "thinking",
            {"channel_id": channel_id, "connector": "claude_code_cli"},
        )
        runner = self._runner or self._default_run
        hb = asyncio.create_task(progress_heartbeat(
            self.ctx, agent_id=agent_id, agent_name=agent_name,
            channel_id=channel_id, connector="claude_code_cli",
        ))
        try:
            _rc, stdout, stderr = await runner(args, prompt, workspace)
        except Exception as exc:
            raise AdapterError(f"claude CLI 执行失败: {exc}") from exc
        finally:
            hb.cancel()

        data = parse_claude_cli_output(stdout)
        if not data:
            # CLI 返回非 JSON：降级把 stdout/stderr 摘要当结果
            text = (stdout or stderr or "（空输出）").strip()[:1000]
            await self.ctx.event(agent_id, agent_name, "agent_done", {"channel_id": channel_id})
            await self.ctx.reply(build_reply(envelope, agent_id, agent_name, text))
            return {"dispatched": True, "reply_text": text, "parsed": False}

        if data.get("is_error"):
            err = str(data.get("result") or data.get("api_error_status") or "claude CLI error")
            raise AdapterError(err)

        text = str(data.get("result") or "")
        dur_ms = float(data.get("duration_ms") or 0)
        cost = float(data.get("total_cost_usd") or 0)
        turns = int(data.get("num_turns") or 1)
        target = f"--output-format json · {turns} turns" + (f" · ${cost:.4f}" if cost else "")
        tool_blocks = [{
            "type": "tool",
            "name": "claude -p",
            "target": target,
            "status": f"{dur_ms / 1000:.1f}s",
        }]
        await self.ctx.event(
            agent_id, agent_name, "agent_done",
            {"channel_id": channel_id, "turns": turns, "cost_usd": cost},
        )
        await self.ctx.reply(build_reply(
            envelope, agent_id, agent_name, text,
            tool_blocks=tool_blocks, real=True,
        ))
        return {"dispatched": True, "reply_text": text, "turns": turns, "cost_usd": cost}

    @staticmethod
    def _approval_required(cfg: dict[str, Any]) -> bool:
        """是否在执行前请求人类审批（默认开启；placement.config 可覆盖，环境变量可全局关）。"""
        raw = cfg.get("require_approval")
        if raw is None:
            env = (os.getenv("CLAUDE_CODE_REQUIRE_APPROVAL") or "").strip().lower()
            if env in ("0", "false", "no", "off"):
                return False
            return True
        if isinstance(raw, str):
            return raw.strip().lower() in ("1", "true", "yes", "on")
        return bool(raw)

    @staticmethod
    def _build_prompt(envelope: dict[str, Any]) -> str:
        text = envelope_text(envelope)
        sender = str((envelope.get("from") or {}).get("name") or "")
        lines = []
        docs_block = format_documents_for_prompt(envelope)
        if docs_block:
            lines.append(docs_block)
        review_block = format_review_for_prompt(envelope)
        if review_block:
            lines.append(review_block)
        if sender:
            lines.append(f"（来自 {sender} 的任务）")
        report_hint = requester_report_hint(envelope)
        if report_hint:
            lines.append(report_hint)
        lines.append(collab_channel_hint())
        lines.append(wrapup_report_hint())
        lines.append(stage_report_hint())
        lines.append(text or "（空消息）")
        return "\n".join(lines)

    async def _default_run(self, args: list[str], prompt: str, cwd: str) -> tuple[int, str, str]:
        cmd = " ".join(f'"{a}"' if " " in a else a for a in args)
        proc = await asyncio.create_subprocess_shell(
            cmd,
            stdin=asyncio.subprocess.PIPE,
            stdout=asyncio.subprocess.PIPE,
            stderr=asyncio.subprocess.PIPE,
            cwd=cwd,
        )
        try:
            out, err = await asyncio.wait_for(
                proc.communicate(input=prompt.encode("utf-8")),
                timeout=self.timeout_s,
            )
        except asyncio.TimeoutError:
            proc.kill()
            raise AdapterError(f"claude CLI 超时（{self.timeout_s:.0f}s）")
        return (proc.returncode or 0, out.decode("utf-8", "replace"), err.decode("utf-8", "replace"))
