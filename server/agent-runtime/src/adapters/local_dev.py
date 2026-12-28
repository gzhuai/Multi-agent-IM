"""LocalDevAdapter — 本地调试适配器（P2-2）。

OpenClaw 未安装时用它在本地跑通整条链路：
  - provision: 在 <data_dir>/employees/<agent_id>/ 写入 SOUL.md 与角色文档
  - send: 生成回复（注入 llm_fn；否则调 DeepSeek Chat API；都不可用则用确定性兜底回复）
  - 通过 AdapterContext 发 thinking / agent_done 事件并回传回复
"""

from __future__ import annotations

import logging
import os
from typing import Any, Awaitable, Callable

import httpx

from adapters.base import (
    CAP_CHAT,
    CAP_EVENTS,
    CAP_PROVISION,
    AdapterContext,
    AdapterError,
    AgentPlatformAdapter,
    build_reply,
    envelope_channel,
    envelope_history,
    envelope_target,
    envelope_text,
    format_documents_for_prompt,
    format_review_for_prompt,
    register_adapter,
    collab_channel_hint,
    requester_report_hint,
    stage_report_hint,
    wrapup_report_hint,
)
from adapters.docs import write_role_docs

logger = logging.getLogger(__name__)

DEFAULT_MODEL = "deepseek-chat"
DEFAULT_BASE_URL = "https://api.deepseek.com"
MAX_SYSTEM_PROMPT_CHARS = 4000

LLMFn = Callable[[str, list[dict[str, str]]], Awaitable[str]]


@register_adapter("local_dev")
class LocalDevAdapter(AgentPlatformAdapter):
    name = "local_dev"
    capabilities = {CAP_CHAT, CAP_PROVISION, CAP_EVENTS}

    def __init__(
        self,
        context: AdapterContext | None = None,
        *,
        llm_fn: LLMFn | None = None,
        http_client: Any | None = None,
        api_key: str | None = None,
        base_url: str | None = None,
        model: str | None = None,
    ):
        super().__init__(context)
        self.llm_fn = llm_fn
        self.http_client = http_client
        self._api_key = api_key
        self._base_url = (base_url or os.getenv("DEEPSEEK_BASE_URL") or DEFAULT_BASE_URL).rstrip("/")
        self._model = model or os.getenv("ADAPTER_LOCAL_MODEL") or DEFAULT_MODEL

    async def health_check(self) -> bool:
        # 兜底回复永远可用
        return True

    # ── 安置 ────────────────────────────────────────────────────

    def _agent_dir(self, agent_id: str) -> str:
        return os.path.join(self.ctx.data_dir, "employees", agent_id)

    async def provision(self, spec: dict[str, Any]) -> dict[str, Any]:
        agent_id = str(spec.get("agent_id") or "").strip()
        if not agent_id:
            raise AdapterError("agent_id is required for local_dev provision")
        workspace = self._agent_dir(agent_id)
        try:
            written = write_role_docs(workspace, spec)
        except OSError as exc:
            raise AdapterError(f"cannot write workspace: {exc}") from exc
        return {
            "agent_id": agent_id,
            "platform": "local_dev",
            "endpoint": f"localdev://employees/{agent_id}",
            "workspace": workspace,
            "channels": spec.get("channels") or ["内部 IM"],
            "status": "active",
            "config": {"model": spec.get("model") or self._model, "docs": written},
        }

    async def context_op(self, placement: dict[str, Any], op: str) -> dict[str, Any]:
        return {"ok": True, "op": op, "note": "local_dev 的上下文由 im-core 管理"}

    # ── 消息 ────────────────────────────────────────────────────

    async def send(self, placement: dict[str, Any], envelope: dict[str, Any]) -> dict[str, Any]:
        emp_id, emp_name = envelope_target(envelope)
        agent_id = str(placement.get("agent_id") or emp_id or "")
        agent_name = emp_name or str(placement.get("agent_name") or agent_id)
        channel_id = envelope_channel(envelope)
        text = envelope_text(envelope)
        workspace = str(placement.get("workspace") or self._agent_dir(agent_id))

        await self.ctx.event(
            agent_id, agent_name, "thinking",
            {"channel_id": channel_id, "connector": "local_dev", "model": self._model},
        )
        try:
            reply_text = await self._generate(workspace, agent_name, envelope, text)
        except Exception as exc:  # 生成失败也要给用户一个确定性回复
            logger.warning("local_dev generate failed, using fallback reply: %s", exc)
            reply_text = self._fallback_reply(agent_name, text)

        await self.ctx.event(agent_id, agent_name, "agent_done", {"channel_id": channel_id})
        await self.ctx.reply(build_reply(envelope, agent_id, agent_name, reply_text))
        return {"dispatched": True, "reply_text": reply_text}

    # ── 回复生成 ────────────────────────────────────────────────

    async def _generate(
        self,
        workspace: str,
        agent_name: str,
        envelope: dict[str, Any],
        text: str,
    ) -> str:
        system_prompt = self._load_system_prompt(
            workspace, agent_name, str((envelope.get("to_employee") or {}).get("soul") or ""),
        )
        docs_block = format_documents_for_prompt(envelope)
        if docs_block:
            system_prompt = system_prompt + "\n\n" + docs_block
        review_block = format_review_for_prompt(envelope)
        if review_block:
            system_prompt = system_prompt + "\n\n" + review_block
        report_hint = requester_report_hint(envelope)
        if report_hint:
            system_prompt = system_prompt + "\n\n" + report_hint
        system_prompt = system_prompt + "\n\n" + collab_channel_hint()
        system_prompt = system_prompt + "\n\n" + wrapup_report_hint()
        system_prompt = system_prompt + "\n\n" + stage_report_hint()
        messages = envelope_history(envelope)
        if text and (not messages or messages[-1]["content"].split("] ", 1)[-1] != text):
            messages.append({"role": "user", "content": text})
        if not messages:
            messages = [{"role": "user", "content": "（空消息）"}]

        if self.llm_fn is not None:
            return str(await self.llm_fn(system_prompt, messages)).strip()

        api_key = self._resolve_api_key()
        if api_key:
            return await self._call_deepseek(api_key, system_prompt, messages)

        return self._fallback_reply(agent_name, text)

    def _resolve_api_key(self) -> str:
        key = (self._api_key if self._api_key is not None else os.getenv("DEEPSEEK_API_KEY", "")).strip()
        if not key or key.lower().startswith("your-") or "placeholder" in key.lower():
            return ""
        return key

    async def _call_deepseek(
        self,
        api_key: str,
        system_prompt: str,
        messages: list[dict[str, str]],
    ) -> str:
        payload = {
            "model": self._model,
            "messages": [{"role": "system", "content": system_prompt}] + messages,
            "max_tokens": 400,
            "temperature": 0.7,
        }
        headers = {"Authorization": f"Bearer {api_key}", "Content-Type": "application/json"}
        owned = self.http_client is None
        client = self.http_client or httpx.AsyncClient(timeout=httpx.Timeout(60.0, connect=10.0))
        try:
            resp = await client.post(f"{self._base_url}/chat/completions", json=payload, headers=headers)
            resp.raise_for_status()
            data = resp.json()
        finally:
            if owned:
                await client.aclose()
        choices = data.get("choices") or []
        if not choices:
            raise AdapterError("DeepSeek returned no choices")
        message = choices[0].get("message") or {}
        return str(message.get("content") or "").strip()

    def _load_system_prompt(self, workspace: str, agent_name: str, soul: str = "") -> str:
        parts: list[str] = []
        soul_path = os.path.join(workspace, "SOUL.md")
        if os.path.isfile(soul_path):
            try:
                with open(soul_path, encoding="utf-8") as f:
                    parts.append(f.read())
            except OSError:
                pass
        if not parts and soul.strip():
            # 种子员工没有走 provision（无 SOUL.md）时，用信封携带的灵魂设定兜底
            parts.append(f"你是 {agent_name}。\n\n{soul.strip()}")
        if not parts:
            parts.append(f"你是 {agent_name}，一个在 Deep Thinker（AI 原生 IM）里工作的 AI 员工。")
        prompt = "\n\n".join(parts)[:MAX_SYSTEM_PROMPT_CHARS]
        prompt += "\n\n你是团队里的 AI 员工，正在 IM 频道里回复消息。用简洁中文直接给出结果，不超过 150 字。"
        return prompt

    @staticmethod
    def _fallback_reply(agent_name: str, text: str) -> str:
        snippet = (text or "").strip().replace("\n", " ")[:60]
        if snippet:
            return f"收到：「{snippet}」。我是 {agent_name}（本地演示员工），已经接下这件事，有进展马上汇报。"
        return f"我是 {agent_name}，随时可以接活。"
