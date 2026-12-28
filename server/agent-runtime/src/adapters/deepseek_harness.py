"""DeepSeek Harness（DSH）适配器（v3.1）。

`dsh --profile headless --json` 按行输出 JSON 事件（NDJSON）：
session / status / thinking / text / final。

- `parse_dsh_headless_output` 解析 NDJSON 输出，取最终文本与 session_id
- 调用形态：
      dsh --profile <profile> --json --permission-mode <mode>
          --approval-policy never <prompt>
- provision 在 workspace 写出 SOUL.md / 角色文档
- 执行前默认走审批往返（placement.config.require_approval=false
  或 DSH_REQUIRE_APPROVAL=0 可关闭）
- 会话连续性：按（员工 × 频道）持久化 session_id，续聊时传 `--session-id`；
  旧 session 失效时去掉该参数重跑一次
"""

from __future__ import annotations

import asyncio
import json
import logging
import os
import re
import shutil
import tempfile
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
    approval_mode_off,
    build_reply,
    collab_channel_hint,
    envelope_channel,
    envelope_history,
    envelope_target,
    envelope_text,
    format_documents_for_prompt,
    format_review_for_prompt,
    progress_heartbeat,
    register_adapter,
    requester_report_hint,
    review_auto_approve,
    stage_report_hint,
    wrapup_report_hint,
)
from adapters.docs import write_role_docs

DEFAULT_DSH_BIN = "/Applications/DeepSeek Harness.app/Contents/Resources/runtime/cli/bin/dsh"
DEFAULT_PROFILE = "headless"
DEFAULT_PERMISSION_MODE = "workspace-write"
DEFAULT_TIMEOUT_S = 1800.0
UNAVAILABLE_MSG = "本机未找到 DeepSeek Harness CLI（dsh 不可用）"

RunnerFn = Callable[[list[str], str, str], Awaitable[tuple[int, str, str]]]

logger = logging.getLogger(__name__)

_ANSI_RE = re.compile(r"\x1b\[[0-9;?]*[ -/]*[@-~]")

_SESSION_MISSING_MARKERS = (
    "omit --session-id",
    "unknown session",
    "session not found",
    "no such session",
)


def _is_executable_file(path: str) -> bool:
    try:
        return bool(path) and os.path.isfile(path) and os.access(path, os.X_OK)
    except OSError:  # pragma: no cover - defensive
        return False


def _is_stale_session_error(stdout: str, stderr: str) -> bool:
    """判断 dsh 失败输出是否表示旧 session 不存在（仅此时才去掉 --session-id 重试）。"""
    combined = _ANSI_RE.sub("", f"{stdout or ''}\n{stderr or ''}").lower()
    if any(marker in combined for marker in _SESSION_MISSING_MARKERS):
        return True
    return "does not exist" in combined and "session" in combined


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


# ── 会话状态（员工 × 频道）────────────────────────────────────────────────────

def _session_state_path(data_dir: str, agent_id: str) -> str:
    return os.path.join(data_dir, "deepseek_harness", agent_id, "sessions.json")


def load_session_state(data_dir: str, agent_id: str) -> dict[str, str]:
    """读取 `<data_dir>/deepseek_harness/<agent_id>/sessions.json`（不存在/损坏 → {}）。"""
    try:
        with open(_session_state_path(data_dir, agent_id), encoding="utf-8") as f:
            raw = json.load(f)
    except (OSError, ValueError):
        return {}
    if not isinstance(raw, dict):
        return {}
    return {
        str(channel_id): sid
        for channel_id, sid in raw.items()
        if isinstance(sid, str) and sid
    }


def save_session_state(data_dir: str, agent_id: str, state: dict[str, str]) -> None:
    """原子写入会话状态（临时文件 + os.replace）；失败只记日志不抛。"""
    path = _session_state_path(data_dir, agent_id)
    tmp_path = ""
    try:
        directory = os.path.dirname(path)
        os.makedirs(directory, exist_ok=True)
        fd, tmp_path = tempfile.mkstemp(prefix="sessions.", suffix=".tmp", dir=directory)
        with os.fdopen(fd, "w", encoding="utf-8") as f:
            json.dump(state, f, ensure_ascii=False)
        os.replace(tmp_path, path)
        tmp_path = ""
    except Exception as exc:
        logger.warning("save session state failed (%s): %s", agent_id, exc)
    finally:
        if tmp_path:
            try:
                os.unlink(tmp_path)
            except OSError:
                pass


@register_adapter("deepseek_harness")
class DeepSeekHarnessAdapter(AgentPlatformAdapter):
    name = "deepseek_harness"
    capabilities = {CAP_CHAT, CAP_PROVISION, CAP_EVENTS}

    def __init__(
        self,
        context: AdapterContext | None = None,
        *,
        which=shutil.which,
        runner: RunnerFn | None = None,
        dsh_bin: str | None = None,
        timeout_s: float = DEFAULT_TIMEOUT_S,
    ):
        super().__init__(context)
        self._which = which
        self._runner = runner
        self._dsh_bin = dsh_bin
        self.timeout_s = timeout_s

    def _resolve_explicit(self, candidate: str) -> str:
        """解析显式指定的 dsh 路径（必须可执行；bare 命令名走 which）。"""
        candidate = (candidate or "").strip()
        if not candidate:
            return ""
        if os.path.isfile(candidate):
            return candidate if os.access(candidate, os.X_OK) else ""
        if os.sep not in candidate and (os.altsep is None or os.altsep not in candidate):
            try:
                found = self._which(candidate)
            except Exception:  # pragma: no cover - defensive
                found = None
            found_path = str(found or "")
            return found_path if _is_executable_file(found_path) else ""
        return ""

    def resolve_dsh_bin(self) -> str:
        """按 env DSH_BIN → dsh_bin → which("dsh") → DEFAULT_DSH_BIN（存在且可执行）解析 CLI 路径。"""
        env_bin = (os.getenv("DSH_BIN") or "").strip()
        if env_bin:
            return self._resolve_explicit(env_bin)
        cfg_bin = (self._dsh_bin or "").strip()
        if cfg_bin:
            return self._resolve_explicit(cfg_bin)
        try:
            found = self._which("dsh")
        except Exception:  # pragma: no cover - defensive
            found = None
        if found:
            found_path = str(found)
            if _is_executable_file(found_path):
                return found_path
        if _is_executable_file(DEFAULT_DSH_BIN):
            return DEFAULT_DSH_BIN
        return ""

    def is_available(self) -> bool:
        return self._runner is not None or bool(self.resolve_dsh_bin())

    async def health_check(self) -> bool:
        return self.is_available()

    # ── 安置 ────────────────────────────────────────────────────

    async def provision(self, spec: dict[str, Any]) -> dict[str, Any]:
        agent_id = str(spec.get("agent_id") or "").strip()
        if not agent_id:
            raise AdapterError("agent_id is required for deepseek_harness provision")
        if not self.is_available():
            raise AdapterUnavailableError(UNAVAILABLE_MSG)
        workspace = spec.get("workspace") or os.path.join(
            self.ctx.data_dir, "deepseek_harness", agent_id, "workspace",
        )
        try:
            written = write_role_docs(workspace, spec)
        except OSError as exc:
            raise AdapterError(f"cannot write workspace: {exc}") from exc
        # im-core 将 placement.config 嵌套在 spec["config"] 下发；顶层 spec 键优先覆盖。
        prev_cfg = spec.get("config") if isinstance(spec.get("config"), dict) else {}
        profile = spec.get("dsh_profile") or prev_cfg.get("dsh_profile") or DEFAULT_PROFILE
        permission_mode = (
            spec.get("permission_mode")
            or prev_cfg.get("permission_mode")
            or DEFAULT_PERMISSION_MODE
        )
        if "require_approval" in spec:
            require_approval = spec.get("require_approval")
        else:
            require_approval = prev_cfg.get("require_approval", True)
        timeout_s = (
            spec.get("timeout_s")
            if spec.get("timeout_s") is not None
            else prev_cfg.get("timeout_s")
        )
        config: dict[str, Any] = {
            "dsh_profile": profile,
            "permission_mode": permission_mode,
            "require_approval": require_approval,
            "docs": written,
        }
        if timeout_s is not None:
            config["timeout_s"] = timeout_s
        return {
            "agent_id": agent_id,
            "platform": "deepseek_harness",
            "endpoint": "cli://local/deepseek-harness",
            "workspace": workspace,
            "channels": spec.get("channels") or ["内部 IM"],
            "status": "active",
            "config": config,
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
        profile = str(cfg.get("dsh_profile") or DEFAULT_PROFILE)
        permission_mode = str(cfg.get("permission_mode") or DEFAULT_PERMISSION_MODE)
        try:
            timeout_s = float(cfg.get("timeout_s") or self.timeout_s)
        except (TypeError, ValueError):
            timeout_s = float(self.timeout_s)
        workspace = str(placement.get("workspace") or os.path.join(
            self.ctx.data_dir, "deepseek_harness", agent_id, "workspace",
        ))
        try:
            os.makedirs(workspace, exist_ok=True)
        except OSError as exc:
            raise AdapterError(f"cannot create workspace: {exc}") from exc

        prompt = self._build_prompt(envelope, workspace)

        # HIGH 风险操作需人类审批：默认开启
        if self._approval_required(cfg) and not review_auto_approve(envelope) and not approval_mode_off(envelope):
            approved = await self.ctx.approvals.request(
                agent_id=agent_id,
                agent_name=agent_name,
                channel_id=channel_id,
                tool_name="dsh headless",
                action_description=f"执行 DeepSeek Harness 任务：{(envelope_text(envelope) or '').strip()[:120]}",
                risk_level="high",
                tool_params={
                    "prompt": prompt[:300],
                    "workspace": workspace,
                    "profile": profile,
                },
                timeout_s=cfg.get("approval_timeout_s"),
            )
            if not approved:
                reply_text = "❌ 操作未获人类批准（已拒绝或超时），本次任务已取消。"
                await self.ctx.event(agent_id, agent_name, "agent_done", {"channel_id": channel_id})
                await self.ctx.reply(build_reply(envelope, agent_id, agent_name, reply_text))
                return {"dispatched": False, "approved": False, "reply_text": reply_text}

        session_state = load_session_state(self.ctx.data_dir, agent_id)
        sid = session_state.get(channel_id, "")

        dsh = self.resolve_dsh_bin() or "dsh"
        base_args = [
            dsh, "--profile", profile, "--json",
            "--permission-mode", permission_mode,
            "--approval-policy", "never",
        ]
        args = list(base_args)
        if sid:
            args.extend(["--session-id", sid])
        args.append(prompt)

        await self.ctx.event(
            agent_id, agent_name, "thinking",
            {"channel_id": channel_id, "connector": "deepseek_harness", "profile": profile},
        )
        runner = self._runner
        if runner is None:
            async def _run(args: list[str], stdin_text: str, cwd: str) -> tuple[int, str, str]:
                return await self._default_run(args, stdin_text, cwd, timeout_s=timeout_s)

            runner = _run

        async def _run_once(run_args: list[str]) -> tuple[int, str, str]:
            hb = asyncio.create_task(progress_heartbeat(
                self.ctx, agent_id=agent_id, agent_name=agent_name,
                channel_id=channel_id, connector="deepseek_harness",
            ))
            try:
                return await runner(run_args, "", workspace)
            except AdapterError:
                raise
            except Exception as exc:
                raise AdapterError(f"dsh CLI 执行失败: {exc}") from exc
            finally:
                hb.cancel()

        async def _emit_agent_error(err: Exception) -> None:
            await self.ctx.event(
                agent_id, agent_name, "agent_error",
                {"channel_id": channel_id, "error": str(err)[:300]},
            )

        started = time.monotonic()
        try:
            rc, stdout, stderr = await _run_once(args)
            parsed = parse_dsh_headless_output(stdout)
            text = parsed["text"]
            if sid and rc != 0 and not text and _is_stale_session_error(stdout, stderr):
                # 旧 session 失效：去掉 --session-id 重跑一次（仅一次）
                rc, stdout, stderr = await _run_once([*base_args, prompt])
                parsed = parse_dsh_headless_output(stdout)
                text = parsed["text"]
        except AdapterError as exc:
            await _emit_agent_error(exc)
            raise
        except Exception as exc:
            err = AdapterError(f"dsh CLI 执行失败: {exc}")
            await _emit_agent_error(err)
            raise err from exc
        dur_s = max(0.0, time.monotonic() - started)

        if rc != 0 and not text:
            detail = _ANSI_RE.sub("", (stderr or stdout or "")).strip()[:500]
            err = AdapterError(f"dsh CLI 退出码 {rc}: {detail}")
            await _emit_agent_error(err)
            raise err
        if not text:
            text = "（空输出）"
        session_id = parsed["session_id"]
        if session_id and session_id != sid:
            session_state[channel_id] = session_id
            save_session_state(self.ctx.data_dir, agent_id, session_state)

        target = f"session {session_id}" if session_id else f"profile {profile}"
        tool_blocks = [{
            "type": "tool",
            "name": "dsh headless",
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
            env = (os.getenv("DSH_REQUIRE_APPROVAL") or "").strip().lower()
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

    async def _default_run(
        self, args: list[str], stdin_text: str, cwd: str, *, timeout_s: float | None = None,
    ) -> tuple[int, str, str]:
        timeout = self.timeout_s if timeout_s is None else timeout_s
        try:
            proc = await asyncio.create_subprocess_exec(
                *args,
                stdin=asyncio.subprocess.DEVNULL,
                stdout=asyncio.subprocess.PIPE,
                stderr=asyncio.subprocess.PIPE,
                cwd=cwd,
            )
        except (FileNotFoundError, PermissionError) as exc:
            raise AdapterUnavailableError(UNAVAILABLE_MSG) from exc
        try:
            out, err = await asyncio.wait_for(proc.communicate(), timeout=timeout)
        except asyncio.TimeoutError:
            proc.kill()
            raise AdapterError(f"dsh CLI 超时（{timeout:.0f}s）")
        return (
            proc.returncode or 0,
            out.decode("utf-8", "replace"),
            err.decode("utf-8", "replace"),
        )
