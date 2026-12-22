"""OpenClawAdapter — OpenClaw 平台适配器（P2-3）。

OpenClaw 是员工实际居住的外部平台。支持两种接入方式：

  1) HTTP 网关模式：placement.config.base_url（或环境变量 OPENCLAW_BASE_URL）指向 OpenClaw 网关；
     send 时 POST {base_url}/agent/think（Bearer OPENCLAW_API_KEY），
     响应里的 text / reply / result 作为回复回传。
  2) 本机 CLI 模式：检测到 `openclaw` 可执行文件时，provision 在本地工作区写入 SOUL.md 与角色文档；
     send 需要配置网关地址（否则抛 AdapterUnavailableError，由上层提示回退 local_dev）。

本机未安装 OpenClaw 且未配置 OPENCLAW_BASE_URL 时：health_check()=False，
provision / send 抛 AdapterUnavailableError（Host 映射为 HTTP 503）。
"""

from __future__ import annotations

import logging
import os
import shutil
from typing import Any

import httpx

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
    register_adapter,
)
from adapters.docs import write_role_docs

logger = logging.getLogger(__name__)

UNAVAILABLE_MSG = "OpenClaw 未安装：未找到 openclaw CLI，也未配置 OPENCLAW_BASE_URL"


@register_adapter("openclaw")
class OpenClawAdapter(AgentPlatformAdapter):
    name = "openclaw"
    capabilities = {CAP_CHAT, CAP_PROVISION, CAP_EVENTS}

    def __init__(
        self,
        context: AdapterContext | None = None,
        *,
        http_client: Any | None = None,
        which=shutil.which,
        base_url: str | None = None,
        api_key: str | None = None,
    ):
        super().__init__(context)
        self.http_client = http_client
        self._which = which
        self._base_url = base_url
        self._api_key = api_key

    # ── 可用性 ──────────────────────────────────────────────────

    def cli_available(self) -> bool:
        try:
            return self._which("openclaw") is not None
        except Exception:  # pragma: no cover - defensive
            return False

    def gateway_base_url(self, placement: dict[str, Any] | None = None) -> str:
        if isinstance(placement, dict):
            cfg = placement.get("config") or {}
            if isinstance(cfg, dict) and cfg.get("base_url"):
                return str(cfg["base_url"]).rstrip("/")
        base = self._base_url if self._base_url is not None else os.getenv("OPENCLAW_BASE_URL", "")
        return (base or "").rstrip("/")

    def is_available(self, placement: dict[str, Any] | None = None) -> bool:
        return bool(self.gateway_base_url(placement)) or self.cli_available()

    async def health_check(self) -> bool:
        return self.is_available()

    # ── 安置 ────────────────────────────────────────────────────

    async def provision(self, spec: dict[str, Any]) -> dict[str, Any]:
        agent_id = str(spec.get("agent_id") or "").strip()
        if not agent_id:
            raise AdapterError("agent_id is required for openclaw provision")
        base = self.gateway_base_url()
        if not base and not self.cli_available():
            raise AdapterUnavailableError(UNAVAILABLE_MSG)
        workspace = spec.get("workspace") or os.path.join(self.ctx.data_dir, "openclaw", agent_id)
        try:
            written = write_role_docs(workspace, spec)
        except OSError as exc:
            raise AdapterError(f"cannot write workspace: {exc}") from exc
        endpoint = f"openclaw://local/agent-{agent_id[:8]}" if not base else f"{base}/agents/{agent_id}"
        return {
            "agent_id": agent_id,
            "platform": "openclaw",
            "endpoint": endpoint,
            "workspace": workspace,
            "channels": spec.get("channels") or ["内部 IM"],
            "status": "active",
            "config": {
                "base_url": base,
                "mode": "http" if base else "cli-local",
                "docs": written,
            },
        }

    # ── 消息 ────────────────────────────────────────────────────

    async def send(self, placement: dict[str, Any], envelope: dict[str, Any]) -> dict[str, Any]:
        emp_id, emp_name = envelope_target(envelope)
        agent_id = str(placement.get("agent_id") or emp_id or "")
        agent_name = emp_name or str(placement.get("agent_name") or agent_id)
        channel_id = envelope_channel(envelope)

        base = self.gateway_base_url(placement)
        if not base:
            if self.cli_available():
                raise AdapterUnavailableError(
                    "OpenClaw 已安装但未配置网关地址（OPENCLAW_BASE_URL / placement.config.base_url）"
                )
            raise AdapterUnavailableError(UNAVAILABLE_MSG)

        await self.ctx.event(
            agent_id, agent_name, "thinking",
            {"channel_id": channel_id, "connector": "openclaw"},
        )
        payload = {
            "agent_id": agent_id,
            "channel_id": channel_id,
            "text": envelope_text(envelope),
            "messages": envelope_history(envelope),
            "from": envelope.get("from") or {},
            "mentions": envelope.get("mentions") or [],
        }
        headers = {"Content-Type": "application/json"}
        key = (self._api_key if self._api_key is not None else os.getenv("OPENCLAW_API_KEY", "")).strip()
        if key:
            headers["Authorization"] = f"Bearer {key}"

        owned = self.http_client is None
        client = self.http_client or httpx.AsyncClient(timeout=httpx.Timeout(120.0, connect=10.0))
        try:
            resp = await client.post(f"{base}/agent/think", json=payload, headers=headers)
            resp.raise_for_status()
            data = resp.json()
        except Exception as exc:
            raise AdapterError(f"OpenClaw 网关调用失败: {exc}") from exc
        finally:
            if owned:
                await client.aclose()

        if not isinstance(data, dict):
            data = {}
        text = str(data.get("text") or data.get("reply") or data.get("result") or "")
        await self.ctx.event(agent_id, agent_name, "agent_done", {"channel_id": channel_id})
        await self.ctx.reply(build_reply(envelope, agent_id, agent_name, text))
        return {"dispatched": True, "reply_text": text}
