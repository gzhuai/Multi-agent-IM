"""CodexAdapter — 本机 OpenAI Codex CLI 适配器（v3.1）。

调用本机 Codex CLI 的非交互执行模式：

    codex exec --json --skip-git-repo-check --sandbox <mode>
      --config 'approval_policy="never"' -C <workspace>
      --output-last-message <tmpfile> -

- prompt 走 stdin（末尾 `-`），回复优先读 `--output-last-message` 文件；
  否则解析 stdout JSONL（thread.started / item.completed[agent_message] / turn.completed）
- provision 在 workspace 写出 SOUL.md / 角色文档
- 默认执行前走审批往返（placement.config.require_approval=false 或 CODEX_REQUIRE_APPROVAL=0 可关）
"""

from __future__ import annotations

import asyncio
import json
import logging
import os
import re
import shutil
import time
import uuid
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
    envelope_history,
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

DEFAULT_SANDBOX = "workspace-write"
DEFAULT_TIMEOUT_S = 1800.0
UNAVAILABLE_MSG = "本机未找到 codex CLI（codex --version 不可用）"

RunnerFn = Callable[[list[str], str, str], Awaitable[tuple[int, str, str]]]

_ANSI_RE = re.compile(r"\x1b\[[0-9;?]*[ -/]*[@-~]")


def parse_codex_exec_output(stdout: str, output_last_message: str = "") -> dict[str, Any]:
    """解析 `codex exec --json` 的 JSONL 输出；文件最后消息优先。"""
    thread_id = ""
    texts: list[str] = []
    usage: dict[str, Any] = {}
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
        if typ == "thread.started":
            thread_id = str(ev.get("thread_id") or ev.get("threadId") or thread_id)
        elif typ == "item.completed":
            item = ev.get("item")
            if isinstance(item, dict) and item.get("type") in ("agent_message", "message"):
                t = str(item.get("text") or "").strip()
                if t:
                    texts.append(t)
        elif typ == "turn.completed":
            if isinstance(ev.get("usage"), dict):
                usage = ev["usage"]
    text = (output_last_message or "").strip() or "\n".join(texts).strip()
    return {"text": text, "thread_id": thread_id, "usage": usage}


@register_adapter("codex")
class CodexAdapter(AgentPlatformAdapter):
    name = "codex"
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
            return self._which("codex") is not None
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
            raise AdapterError("agent_id is required for codex provision")
        if not self.is_available():
            raise AdapterUnavailableError(UNAVAILABLE_MSG)
        workspace = spec.get("workspace") or os.path.join(self.ctx.data_dir, "codex", agent_id)
        try:
            written = write_role_docs(workspace, spec)
        except OSError as exc:
            raise AdapterError(f"cannot write workspace: {exc}") from exc
        return {
            "agent_id": agent_id,
            "platform": "codex",
            "endpoint": "cli://local/codex",
            "workspace": workspace,
            "channels": spec.get("channels") or ["内部 IM"],
            "status": "active",
            "config": {
                "require_approval": spec.get("require_approval", True),
                "sandbox": spec.get("sandbox") or DEFAULT_SANDBOX,
                "codex_model": spec.get("codex_model") or "",
                "docs": written,
            },
        }

    # ── 消息 ────────────────────────────────────────────────────

    async def send(self, placement: dict[str, Any], envelope: dict[str, Any]) -> dict[str, Any]:
        if not self.is_available():
            raise AdapterUnavailableError(UNAVAILABLE_MSG)

        emp_id, emp_name = envelope_target(envelope)
        agent_id = str(placement.get("agent_id") or emp_id or "")
        agent_name = emp_name or str(placement.get("agent_name") or agent_id)
        channel_id = envelope_channel(envelope)

        cfg = placement.get("config") or {}
        sandbox = str(cfg.get("sandbox") or DEFAULT_SANDBOX)
        workspace = str(placement.get("workspace") or os.path.join(self.ctx.data_dir, "codex", agent_id))
        try:
            os.makedirs(workspace, exist_ok=True)
        except OSError as exc:
            raise AdapterError(f"cannot create workspace: {exc}") from exc

        prompt = self._build_prompt(envelope, workspace)
        out_file = os.path.join(workspace, f".codex-last-{uuid.uuid4().hex}.txt")
        args = [
            "codex", "exec", "--json", "--skip-git-repo-check",
            "--sandbox", sandbox,
            "--config", 'approval_policy="never"',
            "-C", workspace,
            "--output-last-message", out_file,
            "-",
        ]
        model = str(cfg.get("codex_model") or "").strip()
        if model:
            args += ["--model", model]

        if self._approval_required(cfg) and not review_auto_approve(envelope) and not approval_mode_off(envelope):
            approved = await self.ctx.approvals.request(
                agent_id=agent_id,
                agent_name=agent_name,
                channel_id=channel_id,
                tool_name="codex exec",
                action_description=f"执行 Codex 任务：{(envelope_text(envelope) or '').strip()[:120]}",
                risk_level="high",
                tool_params={
                    "prompt": prompt[:300],
                    "workspace": workspace,
                    "sandbox": sandbox,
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
            {"channel_id": channel_id, "connector": "codex_cli", "sandbox": sandbox},
        )
        runner = self._runner or self._default_run
        started = time.monotonic()
        hb = asyncio.create_task(progress_heartbeat(
            self.ctx, agent_id=agent_id, agent_name=agent_name,
            channel_id=channel_id, connector="codex_cli",
        ))
        try:
            rc, stdout, stderr = await runner(args, prompt, workspace)
        except AdapterError:
            raise
        except Exception as exc:
            raise AdapterError(f"codex CLI 执行失败: {exc}") from exc
        finally:
            hb.cancel()
        dur_s = max(0.0, time.monotonic() - started)

        last_message = ""
        try:
            if os.path.isfile(out_file):
                with open(out_file, encoding="utf-8") as f:
                    last_message = f.read()
        except OSError:
            last_message = ""
        finally:
            try:
                if os.path.isfile(out_file):
                    os.remove(out_file)
            except OSError:
                pass

        parsed = parse_codex_exec_output(stdout, last_message)
        text = parsed["text"]
        if rc != 0 and not text:
            detail = _ANSI_RE.sub("", (stderr or stdout or "")).strip()[:500]
            raise AdapterError(f"codex CLI 退出码 {rc}: {detail}")
        if not text:
            text = _ANSI_RE.sub("", stdout or stderr or "").strip()[:1000] or "（空输出）"
        thread_id = parsed["thread_id"]

        target = f"thread {thread_id}" if thread_id else f"sandbox {sandbox}"
        tool_blocks = [{
            "type": "tool",
            "name": "codex exec",
            "target": target,
            "status": f"{dur_s:.1f}s",
        }]
        await self.ctx.event(
            agent_id, agent_name, "agent_done",
            {"channel_id": channel_id, "thread_id": thread_id, "duration_s": round(dur_s, 3)},
        )
        await self.ctx.reply(build_reply(
            envelope, agent_id, agent_name, text,
            tool_blocks=tool_blocks, real=True,
        ))
        return {
            "dispatched": True,
            "reply_text": text,
            "thread_id": thread_id,
            "duration_s": round(dur_s, 3),
        }

    @staticmethod
    def _approval_required(cfg: dict[str, Any]) -> bool:
        raw = cfg.get("require_approval")
        if raw is None:
            env = (os.getenv("CODEX_REQUIRE_APPROVAL") or "").strip().lower()
            if env in ("0", "false", "no", "off"):
                return False
            return True
        if isinstance(raw, str):
            return raw.strip().lower() in ("1", "true", "yes", "on")
        return bool(raw)

    @staticmethod
    def _build_prompt(envelope: dict[str, Any], workspace: str) -> str:
        text = envelope_text(envelope)
        sender = str((envelope.get("from") or {}).get("name") or "")
        soul = str((envelope.get("to_employee") or {}).get("soul") or "").strip()
        if not soul:
            soul_path = os.path.join(workspace, "SOUL.md")
            if os.path.isfile(soul_path):
                try:
                    with open(soul_path, encoding="utf-8") as f:
                        soul = f.read().strip()[:1500]
                except OSError:
                    soul = ""
        lines: list[str] = []
        if soul:
            lines.append(f"（你的身份设定，回复时请保持这个角色：{soul}）")
        docs_block = format_documents_for_prompt(envelope)
        if docs_block:
            lines.append(docs_block)
        review_block = format_review_for_prompt(envelope)
        if review_block:
            lines.append(review_block)
        history = envelope_history(envelope)[-4:]
        if history:
            lines.append("（最近对话，供参考）")
            for h in history:
                lines.append(str(h.get("content") or "")[:200])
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

    async def _default_run(self, args: list[str], stdin_text: str, cwd: str) -> tuple[int, str, str]:
        try:
            proc = await asyncio.create_subprocess_exec(
                *args,
                stdin=asyncio.subprocess.PIPE,
                stdout=asyncio.subprocess.PIPE,
                stderr=asyncio.subprocess.PIPE,
                cwd=cwd,
            )
        except FileNotFoundError as exc:
            raise AdapterUnavailableError(UNAVAILABLE_MSG) from exc
        try:
            out, err = await asyncio.wait_for(
                proc.communicate(input=(stdin_text or "").encode("utf-8")),
                timeout=self.timeout_s,
            )
        except asyncio.TimeoutError:
            proc.kill()
            raise AdapterError(f"codex CLI 超时（{self.timeout_s:.0f}s）")
        return (
            proc.returncode or 0,
            out.decode("utf-8", "replace"),
            err.decode("utf-8", "replace"),
        )
