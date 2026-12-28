"""OpenClawAdapter — 本机 OpenClaw CLI 适配器（v3.1 多员工真实联调）。

OpenClaw 原生支持「一个 gateway/CLI 下多个隔离 agent」：
  - 每个 agent 有独立 workspace、agentDir（鉴权/模型注册）、session store
  - `openclaw agents add <id> --non-interactive --workspace <dir>` 创建隔离 agent
  - `openclaw models --agent <id> auth paste-api-key --provider deepseek` 写该 agent 的鉴权
  - `openclaw agent --local --agent <id> --message <prompt> --json` 执行一轮并返回 JSON

本适配器：
  - provision：为员工生成稳定的 OpenClaw agent id（v3<agent_id 去符号>），
    调用 agents add 创建隔离实例 + 写该 agent 的 DeepSeek 鉴权 profile + 写出 SOUL.md/角色文档
  - send：`openclaw agent --local --agent <id> ...`（默认执行前走审批往返）
  - 响应解析：payloads[].text → 回复正文；meta.agentMeta.sessionId / durationMs → 工具卡
"""

from __future__ import annotations

import asyncio
import json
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
DEFAULT_TIMEOUT_S = 3600.0
DEFAULT_AUTH_PROVIDER = "deepseek"
UNAVAILABLE_MSG = "OpenClaw 未安装：未找到 openclaw CLI（openclaw --version 不可用）"

RunnerFn = Callable[[list[str], str, str], Awaitable[tuple[int, str, str]]]

_ANSI_RE = re.compile(r"\x1b\[[0-9;?]*[ -/]*[@-~]")
_AGENT_ID_RE = re.compile(r"^[a-z0-9][a-z0-9_-]{0,63}$")


def openclaw_agent_id(agent_id: str) -> str:
    """为员工生成合法的 OpenClaw agent id（小写字母数字，v3<agent_id 去符号后前32位>）。"""
    clean = re.sub(r"[^a-z0-9]", "", (agent_id or "").lower())
    if not clean:
        clean = "employee"
    return "v3" + clean[:32]


def parse_openclaw_agent_output(stdout: str) -> dict[str, Any]:
    """解析 `openclaw agent --json` 输出（容忍 ANSI / 前置日志噪音）。"""
    clean = _ANSI_RE.sub("", stdout or "")
    idx = clean.find("{")
    data: dict[str, Any] = {}
    if idx >= 0:
        try:
            obj, _ = json.JSONDecoder().raw_decode(clean[idx:])
            if isinstance(obj, dict):
                data = obj
        except json.JSONDecodeError:
            data = {}
    if not data:
        for line in reversed(clean.splitlines()):
            line = line.strip()
            if line.startswith("{") and line.endswith("}"):
                try:
                    obj = json.loads(line)
                    if isinstance(obj, dict):
                        data = obj
                        break
                except json.JSONDecodeError:
                    continue

    texts: list[str] = []
    for p in data.get("payloads") or []:
        if isinstance(p, dict):
            t = str(p.get("text") or "").strip()
            if t:
                texts.append(t)
    meta = data.get("meta") if isinstance(data.get("meta"), dict) else {}
    agent_meta = meta.get("agentMeta") if isinstance(meta.get("agentMeta"), dict) else {}
    return {
        "text": "\n".join(texts).strip(),
        "session_id": str(agent_meta.get("sessionId") or ""),
        "provider": str(agent_meta.get("provider") or ""),
        "model": str(agent_meta.get("model") or ""),
        "duration_ms": int(meta.get("durationMs") or 0),
        "stop_reason": str(meta.get("stopReason") or ""),
    }


@register_adapter("openclaw")
class OpenClawAdapter(AgentPlatformAdapter):
    name = "openclaw"
    capabilities = {CAP_CHAT, CAP_PROVISION, CAP_EVENTS}

    def __init__(
        self,
        context: AdapterContext | None = None,
        *,
        which=shutil.which,
        runner: RunnerFn | None = None,
        state_dir: str | None = None,
        api_key: str | None = None,
        timeout_s: float = DEFAULT_TIMEOUT_S,
    ):
        super().__init__(context)
        self._which = which
        self._runner = runner
        self._state_dir = state_dir
        self._api_key = api_key
        self.timeout_s = timeout_s

    def cli_available(self) -> bool:
        try:
            return self._which("openclaw") is not None
        except Exception:  # pragma: no cover - defensive
            return False

    def is_available(self) -> bool:
        return self._runner is not None or self.cli_available()

    async def health_check(self) -> bool:
        return self.is_available()

    def state_dir(self) -> str:
        return self._state_dir or os.getenv("OPENCLAW_STATE_DIR") or os.path.expanduser("~/.openclaw")

    def agent_dir(self, oc_id: str) -> str:
        return os.path.join(self.state_dir(), "agents", oc_id)

    def _resolve_api_key(self) -> str:
        if self._api_key is not None:
            return self._api_key.strip()
        for env_name in ("DEEPSEEK_API_KEY", "OPENCLAW_API_KEY"):
            val = (os.getenv(env_name) or "").strip()
            if val and not val.lower().startswith("your-"):
                return val
        return ""

    # ── 安置 ────────────────────────────────────────────────────

    async def provision(self, spec: dict[str, Any]) -> dict[str, Any]:
        agent_id = str(spec.get("agent_id") or "").strip()
        if not agent_id:
            raise AdapterError("agent_id is required for openclaw provision")
        if not self.is_available():
            raise AdapterUnavailableError(UNAVAILABLE_MSG)
        workspace = spec.get("workspace") or os.path.join(self.ctx.data_dir, "openclaw", agent_id)
        try:
            os.makedirs(workspace, exist_ok=True)
        except OSError as exc:
            raise AdapterError(f"cannot create workspace: {exc}") from exc

        prev_cfg = spec.get("config") if isinstance(spec.get("config"), dict) else {}
        prev_id = str(prev_cfg.get("openclaw_agent_id") or "").strip().lower()
        oc_id = prev_id if _AGENT_ID_RE.match(prev_id) else openclaw_agent_id(agent_id)

        runner = self._runner or self._default_run
        agent_dir = self.agent_dir(oc_id)
        if not os.path.isdir(agent_dir):
            args = [
                "openclaw", "agents", "add", oc_id,
                "--non-interactive", "--workspace", workspace, "--json",
            ]
            model = str(spec.get("openclaw_model") or prev_cfg.get("openclaw_model") or "").strip()
            if model and "/" in model:
                args += ["--model", model]
            try:
                rc, out, err = await runner(args, "", workspace)
            except AdapterUnavailableError:
                raise
            except Exception as exc:
                raise AdapterError(f"create openclaw agent failed: {exc}") from exc
            if rc != 0 and not os.path.isdir(agent_dir):
                detail = _ANSI_RE.sub("", (err or out or "")).strip()[:300]
                raise AdapterError(f"create openclaw agent failed (exit {rc}): {detail}")
            try:
                os.makedirs(os.path.join(agent_dir, "agent"), exist_ok=True)
            except OSError as exc:
                raise AdapterError(f"cannot prepare openclaw agent dir: {exc}") from exc

        # agents add 会生成默认 workspace bootstrap 文件；在其后用员工设定覆盖 SOUL.md / 角色文档
        try:
            written = write_role_docs(workspace, spec)
        except OSError as exc:
            raise AdapterError(f"cannot write workspace docs: {exc}") from exc

        # 每个隔离 agent 有独立 auth profile；把 DeepSeek key 写进该 agent 的鉴权存储
        provider = str(prev_cfg.get("auth_provider") or DEFAULT_AUTH_PROVIDER).strip() or DEFAULT_AUTH_PROVIDER
        api_key = self._resolve_api_key()
        if api_key:
            auth_args = [
                "openclaw", "models", "--agent", oc_id,
                "auth", "paste-api-key", "--provider", provider,
            ]
            try:
                rc, out, err = await runner(auth_args, api_key, workspace)
            except AdapterUnavailableError:
                raise
            except Exception as exc:
                raise AdapterError(f"openclaw auth setup failed: {exc}") from exc
            if rc != 0:
                detail = _ANSI_RE.sub("", (err or out or "")).strip()[:300]
                raise AdapterError(f"openclaw auth setup failed (exit {rc}): {detail}")

        return {
            "agent_id": agent_id,
            "platform": "openclaw",
            "endpoint": f"openclaw://local/agent-{oc_id}",
            "workspace": workspace,
            "channels": spec.get("channels") or ["内部 IM"],
            "status": "active",
            "config": {
                "openclaw_agent_id": oc_id,
                "require_approval": spec.get("require_approval", True),
                "auth_provider": provider,
                "model": spec.get("openclaw_model") or prev_cfg.get("openclaw_model") or "",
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
        oc_id = str(cfg.get("openclaw_agent_id") or "").strip().lower()
        if not _AGENT_ID_RE.match(oc_id):
            oc_id = openclaw_agent_id(agent_id)
        workspace = str(placement.get("workspace") or os.path.join(self.ctx.data_dir, "openclaw", agent_id))
        try:
            os.makedirs(workspace, exist_ok=True)
        except OSError as exc:
            raise AdapterError(f"cannot create workspace: {exc}") from exc

        prompt = self._build_prompt(envelope, workspace)
        args = [
            "openclaw", "agent", "--local", "--agent", oc_id,
            "--message", prompt, "--json",
        ]

        if self._approval_required(cfg) and not review_auto_approve(envelope) and not approval_mode_off(envelope):
            approved = await self.ctx.approvals.request(
                agent_id=agent_id,
                agent_name=agent_name,
                channel_id=channel_id,
                tool_name="openclaw agent",
                action_description=f"执行 OpenClaw 员工任务：{(envelope_text(envelope) or '').strip()[:120]}",
                risk_level="high",
                tool_params={
                    "prompt": prompt[:300],
                    "workspace": workspace,
                    "openclaw_agent_id": oc_id,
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
            {"channel_id": channel_id, "connector": "openclaw", "openclaw_agent_id": oc_id},
        )
        runner = self._runner or self._default_run
        started = time.monotonic()
        hb = asyncio.create_task(progress_heartbeat(
            self.ctx, agent_id=agent_id, agent_name=agent_name,
            channel_id=channel_id, connector="openclaw",
        ))
        session_pos = self._snapshot_session_sizes(oc_id)
        prog = asyncio.create_task(self._watch_session(
            oc_id=oc_id, agent_id=agent_id, agent_name=agent_name,
            channel_id=channel_id, started=started, initial_sizes=session_pos,
        ))
        try:
            rc, stdout, stderr = await runner(args, "", workspace)
        except Exception as exc:
            err = exc if isinstance(exc, AdapterError) else AdapterError(f"openclaw CLI 执行失败: {exc}")
            await self.ctx.event(agent_id, agent_name, "agent_error", {"channel_id": channel_id, "error": str(err)[:300]})
            raise err
        finally:
            hb.cancel()
            prog.cancel()
        dur_s = max(0.0, time.monotonic() - started)

        parsed = parse_openclaw_agent_output(stdout)
        text = parsed["text"]
        clean_stdout = _ANSI_RE.sub("", stdout or "")
        if rc != 0 and not text:
            detail = clean_stdout.strip()[:500] or (stderr or "").strip()[:500]
            err = AdapterError(f"openclaw CLI 退出码 {rc}: {detail}")
            await self.ctx.event(agent_id, agent_name, "agent_error", {"channel_id": channel_id, "error": str(err)[:300]})
            raise err
        if not text:
            # OpenClaw 正常返回但 payloads 为空（agent 选择 NO_REPLY / 只做了工具调用）：
            # 这是「员工本轮不回话」，不要把原始 CLI JSON 当成员工消息发到频道。
            if rc == 0 and '"payloads"' in clean_stdout:
                logger.info("openclaw agent %s returned empty payloads; skipping reply", oc_id)
                await self.ctx.event(
                    agent_id, agent_name, "agent_done",
                    {
                        "channel_id": channel_id,
                        "session_id": parsed["session_id"],
                        "openclaw_agent_id": oc_id,
                        "empty_reply": True,
                    },
                )
                return {
                    "dispatched": True,
                    "reply_text": "",
                    "session_id": parsed["session_id"],
                    "empty_reply": True,
                }
            text = clean_stdout.strip()[:1000] or "（空输出）"
        if parsed["duration_ms"] > 0:
            dur_s = parsed["duration_ms"] / 1000.0
        session_id = parsed["session_id"]

        target = f"agent {oc_id} · session {session_id}" if session_id else f"agent {oc_id}"
        tool_blocks = [{
            "type": "tool",
            "name": "openclaw agent",
            "target": target,
            "status": f"{dur_s:.1f}s",
        }]
        await self.ctx.event(
            agent_id, agent_name, "agent_done",
            {
                "channel_id": channel_id,
                "session_id": session_id,
                "openclaw_agent_id": oc_id,
                "duration_s": round(dur_s, 3),
            },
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

    def _sessions_dir(self, oc_id: str) -> str:
        return os.path.join(self.state_dir(), "agents", oc_id, "sessions")

    def _snapshot_session_sizes(self, oc_id: str) -> dict[str, int]:
        sizes: dict[str, int] = {}
        sdir = self._sessions_dir(oc_id)
        try:
            for f in os.listdir(sdir):
                if not f.endswith(".jsonl") or f.endswith(".trajectory.jsonl"):
                    continue
                pth = os.path.join(sdir, f)
                try:
                    sizes[f] = os.path.getsize(pth)
                except OSError:
                    pass
        except OSError:
            pass
        return sizes

    @staticmethod
    def _stage_from_session_event(obj: dict[str, Any]) -> str:
        m = obj.get("message") or {}
        if not isinstance(m, dict) or m.get("role") != "assistant":
            return ""
        content = m.get("content")
        if not isinstance(content, list):
            return ""
        for part in content:
            if not isinstance(part, dict):
                continue
            typ = part.get("type")
            if typ == "toolCall" or part.get("toolName") or part.get("name"):
                name = str(part.get("toolName") or part.get("name") or "tool")
                args = part.get("arguments") or part.get("args") or part.get("input") or {}
                if isinstance(args, str):
                    try:
                        args = json.loads(args)
                    except Exception:
                        args = {"raw": args}
                snippet = ""
                if isinstance(args, dict):
                    for k in ("path", "file_path", "filename", "command", "cmd", "query", "message", "prompt"):
                        v = args.get(k)
                        if v:
                            snippet = str(v).replace("\n", " ")[:70]
                            break
                labels = {
                    "exec": "执行命令", "read": "读取文件", "write": "写入文件",
                    "edit": "编辑文件", "apply_patch": "应用改动", "process": "查看进程",
                    "agents_list": "查看员工", "web_search": "检索资料", "browser": "浏览网页",
                }
                label = labels.get(name, f"调用工具 {name}")
                return f"正在{label}" + (f"：{snippet}" if snippet else "")
        return ""

    async def _watch_session(
        self,
        *,
        oc_id: str,
        agent_id: str,
        agent_name: str,
        channel_id: str,
        started: float,
        initial_sizes: dict[str, int],
    ) -> None:
        """读取 OpenClaw session jsonl 的新增记录，把真实工具步骤作为 progress 事件发到前端。"""
        sdir = self._sessions_dir(oc_id)
        positions = dict(initial_sizes)
        last_stage = ""
        try:
            while True:
                await asyncio.sleep(2.0)
                try:
                    files = [
                        f for f in os.listdir(sdir)
                        if f.endswith(".jsonl") and not f.endswith(".trajectory.jsonl")
                    ]
                except OSError:
                    continue
                if not files:
                    continue
                files.sort(key=lambda f: os.path.getmtime(os.path.join(sdir, f)), reverse=True)
                fname = files[0]
                path = os.path.join(sdir, fname)
                try:
                    size = os.path.getsize(path)
                except OSError:
                    continue
                pos = positions.get(fname, 0)
                if size <= pos:
                    continue
                try:
                    with open(path, "rb") as fh:
                        fh.seek(pos)
                        chunk = fh.read(size - pos)
                except OSError:
                    continue
                cut = chunk.rfind(b"\n")
                if cut < 0:
                    continue
                payload = chunk[: cut + 1]
                positions[fname] = pos + len(payload)
                for raw in payload.splitlines():
                    try:
                        obj = json.loads(raw.decode("utf-8", "replace"))
                        stage = self._stage_from_session_event(obj)
                    except Exception:
                        continue
                    if stage and stage != last_stage:
                        last_stage = stage
                        await self.ctx.event(
                            agent_id, agent_name, "progress",
                            {
                                "channel_id": channel_id,
                                "connector": "openclaw",
                                "stage": stage,
                                "elapsed_s": round(time.monotonic() - started, 1),
                            },
                        )
        except asyncio.CancelledError:
            return

    @staticmethod
    def _approval_required(cfg: dict[str, Any]) -> bool:
        raw = cfg.get("require_approval")
        if raw is None:
            env = (os.getenv("OPENCLAW_REQUIRE_APPROVAL") or "").strip().lower()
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
            raise AdapterError(f"openclaw CLI 超时（{self.timeout_s:.0f}s）")
        return (
            proc.returncode or 0,
            out.decode("utf-8", "replace"),
            err.decode("utf-8", "replace"),
        )
