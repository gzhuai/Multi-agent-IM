"""HermesAdapter — 本机 Hermes Agent CLI 适配器（v3.1 联调）。

调用本机 Hermes Agent（NousResearch hermes-agent）的 headless 单次查询模式：

    hermes chat -q <prompt> -Q --max-turns N [--provider P] [-m MODEL]

- `-Q` 安静模式：stdout 只保留最终回复（可能带一条 tirith 告警噪音，解析时过滤）
- session_id 输出在 stderr：`session_id: 20261224_...`
- 一员工一 Hermes profile：provision 调 `hermes profile create <name> --clone`
  创建隔离实例（独立配置/记忆/session/skills/SOUL.md，落在 ~/.hermes/profiles/<name>），
  并把员工 soul 写入该 profile 的 SOUL.md；send 用 `hermes --profile <name> chat ...` 调用
- 同时仍在 workspace 写入 SOUL.md / 角色文档，send 把员工 soul 拼进 prompt
- 执行前默认走审批往返（与 claude_code 一致；placement.config.require_approval=false
  或环境变量 HERMES_REQUIRE_APPROVAL=0 可关闭）
"""

from __future__ import annotations

import asyncio
import logging
import os
import re
import shutil
import time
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

DEFAULT_MAX_TURNS = 4
DEFAULT_TIMEOUT_S = 1800.0
UNAVAILABLE_MSG = "本机未找到 hermes CLI（hermes --version 不可用）"

RunnerFn = Callable[[list[str], str, str], Awaitable[tuple[int, str, str]]]

_ANSI_RE = re.compile(r"\x1b\[[0-9;?]*[ -/]*[@-~]")
_SESSION_RE = re.compile(r"session_id:\s*([^\s]+)")
_PROFILE_RE = re.compile(r"^[a-z0-9]+$")


def hermes_profile_name(agent_id: str) -> str:
    """为员工生成合法的 Hermes profile 名（小写字母数字，v3<agent_id 去符号后前40位>）。"""
    clean = re.sub(r"[^a-z0-9]", "", (agent_id or "").lower())
    if not clean:
        clean = "employee"
    return "v3" + clean[:40]


def parse_hermes_cli_output(stdout: str, stderr: str = "") -> dict[str, str]:
    """解析 `hermes chat -Q` 输出：去 ANSI / 去 ⚠ 告警与工具预览噪音；从 stderr 取 session_id。"""
    clean = _ANSI_RE.sub("", stdout or "").replace("\r\n", "\n").replace("\r", "\n")
    lines: list[str] = []
    skip_diff = False
    for raw in clean.split("\n"):
        s = raw.strip()
        if not s:
            skip_diff = False
            continue
        if s.startswith("⚠") or "tirith security scanner enabled" in s:
            continue
        # Hermes CLI 会在写文件工具后打印本地 diff 预览（`┊ review diff` + unified diff），
        # 不属于最终回复；丢弃，避免污染 IM 消息。
        if s.startswith("┊"):
            skip_diff = "review diff" in s
            continue
        if skip_diff:
            if s.startswith(("@@", "a/", "b/", "+", "-", "… omitted")) or raw.startswith((" ", "\t")):
                continue
            skip_diff = False
        lines.append(s)
    text = "\n".join(lines).strip()
    m = _SESSION_RE.search(stderr or "")
    return {"text": text, "session_id": m.group(1) if m else ""}


@register_adapter("hermes")
class HermesAdapter(AgentPlatformAdapter):
    name = "hermes"
    capabilities = {CAP_CHAT, CAP_PROVISION, CAP_EVENTS}

    def __init__(
        self,
        context: AdapterContext | None = None,
        *,
        which=shutil.which,
        runner: RunnerFn | None = None,
        profile_runner: RunnerFn | None = None,
        hermes_home: str | None = None,
        timeout_s: float = DEFAULT_TIMEOUT_S,
    ):
        super().__init__(context)
        self._which = which
        self._runner = runner
        self._profile_runner = profile_runner
        self._hermes_home = hermes_home
        self.timeout_s = timeout_s

    def cli_available(self) -> bool:
        try:
            return self._which("hermes") is not None
        except Exception:  # pragma: no cover - defensive
            return False

    def is_available(self) -> bool:
        return (
            self._runner is not None
            or self._profile_runner is not None
            or self.cli_available()
        )

    def hermes_home(self) -> str:
        return (
            self._hermes_home
            or os.getenv("HERMES_HOME")
            or os.path.expanduser("~/.hermes")
        )

    def profile_dir(self, profile: str) -> str:
        return os.path.join(self.hermes_home(), "profiles", profile)

    async def health_check(self) -> bool:
        return self.is_available()

    # ── 安置 ────────────────────────────────────────────────────

    async def provision(self, spec: dict[str, Any]) -> dict[str, Any]:
        agent_id = str(spec.get("agent_id") or "").strip()
        if not agent_id:
            raise AdapterError("agent_id is required for hermes provision")
        if not self.is_available():
            raise AdapterUnavailableError(UNAVAILABLE_MSG)
        workspace = spec.get("workspace") or os.path.join(self.ctx.data_dir, "hermes", agent_id)
        try:
            written = write_role_docs(workspace, spec)
        except OSError as exc:
            raise AdapterError(f"cannot write workspace: {exc}") from exc

        # 一员工一 profile：每个员工在 Hermes 侧是独立隔离实例
        prev_cfg = spec.get("config") if isinstance(spec.get("config"), dict) else {}
        prev_profile = str(prev_cfg.get("profile") or "").strip().lower()
        profile = prev_profile if _PROFILE_RE.match(prev_profile) else hermes_profile_name(agent_id)
        profile_dir = self.profile_dir(profile)
        if not os.path.isdir(profile_dir):
            create_runner = self._profile_runner or self._default_run
            args = ["hermes", "profile", "create", profile, "--clone", "--no-alias"]
            try:
                rc, out, err = await create_runner(args, "", workspace)
            except AdapterUnavailableError:
                raise
            except Exception as exc:
                raise AdapterError(f"create hermes profile failed: {exc}") from exc
            if rc != 0 and not os.path.isdir(profile_dir):
                detail = (err or out or "").strip()[:300]
                raise AdapterError(f"create hermes profile failed (exit {rc}): {detail}")
        try:
            os.makedirs(profile_dir, exist_ok=True)
        except OSError as exc:
            raise AdapterError(f"cannot create hermes profile dir: {exc}") from exc
        # 把员工 soul 写入该 profile 的 SOUL.md（Hermes 原生人格文件）
        soul = str(spec.get("soul") or "").strip()
        if soul:
            soul_path = os.path.join(profile_dir, "SOUL.md")
            try:
                with open(soul_path, "w", encoding="utf-8") as f:
                    f.write(f"# {(spec.get('name') or agent_id)} 的灵魂设定\n\n{soul}\n")
            except OSError as exc:
                raise AdapterError(f"cannot write profile SOUL.md: {exc}") from exc

        return {
            "agent_id": agent_id,
            "platform": "hermes",
            "endpoint": "cli://local/hermes",
            "workspace": workspace,
            "channels": spec.get("channels") or ["内部 IM"],
            "status": "active",
            "config": {
                "max_turns": int(spec.get("max_turns") or DEFAULT_MAX_TURNS),
                "require_approval": spec.get("require_approval", True),
                "model": spec.get("model") or "",
                "provider": spec.get("provider") or "",
                "profile": profile,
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
        max_turns = int(cfg.get("max_turns") or DEFAULT_MAX_TURNS)
        workspace = str(placement.get("workspace") or os.path.join(self.ctx.data_dir, "hermes", agent_id))
        try:
            os.makedirs(workspace, exist_ok=True)
        except OSError as exc:
            raise AdapterError(f"cannot create workspace: {exc}") from exc

        prompt = self._build_prompt(envelope, workspace)
        profile = str(cfg.get("profile") or "").strip().lower()
        args = ["hermes"]
        if profile:
            args += ["--profile", profile]
        args += [
            "chat", "-q", prompt,
            "-Q", "--max-turns", str(max_turns),
        ]
        if cfg.get("provider"):
            args += ["--provider", str(cfg["provider"])]
        if cfg.get("model"):
            args += ["-m", str(cfg["model"])]

        # HIGH 风险操作需人类审批：默认开启
        if self._approval_required(cfg) and not review_auto_approve(envelope) and not approval_mode_off(envelope):
            approved = await self.ctx.approvals.request(
                agent_id=agent_id,
                agent_name=agent_name,
                channel_id=channel_id,
                tool_name="hermes chat",
                action_description=f"执行 Hermes Agent 任务：{(envelope_text(envelope) or '').strip()[:120]}",
                risk_level="high",
                tool_params={
                    "prompt": prompt[:300],
                    "workspace": workspace,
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
            {"channel_id": channel_id, "connector": "hermes_cli", "max_turns": max_turns},
        )
        runner = self._runner or self._default_run
        started = time.monotonic()
        hb = asyncio.create_task(progress_heartbeat(
            self.ctx, agent_id=agent_id, agent_name=agent_name,
            channel_id=channel_id, connector="hermes_cli",
        ))
        try:
            rc, stdout, stderr = await runner(args, prompt, workspace)
        except AdapterError:
            raise
        except Exception as exc:
            raise AdapterError(f"hermes CLI 执行失败: {exc}") from exc
        finally:
            hb.cancel()
        dur_s = max(0.0, time.monotonic() - started)

        parsed = parse_hermes_cli_output(stdout, stderr)
        text = parsed["text"]
        if rc != 0 and not text:
            detail = (stderr or stdout or "").strip()[:500]
            raise AdapterError(f"hermes CLI 退出码 {rc}: {detail}")
        if not text:
            text = (stdout or stderr or "（空输出）").strip()[:1000]
        session_id = parsed["session_id"]

        target = f"session {session_id}" if session_id else f"--max-turns {max_turns}"
        tool_blocks = [{
            "type": "tool",
            "name": "hermes chat",
            "target": target,
            "status": f"{dur_s:.1f}s",
        }]
        await self.ctx.event(
            agent_id, agent_name, "agent_done",
            {"channel_id": channel_id, "session_id": session_id, "duration_s": round(dur_s, 3)},
        )
        await self.ctx.reply(build_reply(
            envelope, agent_id, agent_name, text,
            tool_blocks=tool_blocks, real=True,
        ))
        return {
            "dispatched": True,
            "reply_text": text,
            "session_id": session_id,
            "duration_s": round(dur_s, 3),
        }

    @staticmethod
    def _approval_required(cfg: dict[str, Any]) -> bool:
        raw = cfg.get("require_approval")
        if raw is None:
            env = (os.getenv("HERMES_REQUIRE_APPROVAL") or "").strip().lower()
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

    async def _default_run(self, args: list[str], prompt: str, cwd: str) -> tuple[int, str, str]:
        try:
            proc = await asyncio.create_subprocess_exec(
                *args,
                stdin=asyncio.subprocess.DEVNULL,
                stdout=asyncio.subprocess.PIPE,
                stderr=asyncio.subprocess.PIPE,
                cwd=cwd,
            )
        except FileNotFoundError as exc:
            raise AdapterUnavailableError(UNAVAILABLE_MSG) from exc
        try:
            out, err = await asyncio.wait_for(proc.communicate(), timeout=self.timeout_s)
        except asyncio.TimeoutError:
            proc.kill()
            raise AdapterError(f"hermes CLI 超时（{self.timeout_s:.0f}s）")
        return (
            proc.returncode or 0,
            out.decode("utf-8", "replace"),
            err.decode("utf-8", "replace"),
        )
