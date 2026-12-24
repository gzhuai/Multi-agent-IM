"""AdapterHost — 适配器宿主（P2-1）。

负责：
  - 按注册表实例化适配器（共享 AdapterContext）
  - HTTP 处理入口：GET /adapters、POST /adapters/{name}/{action}
  - from_env(): 注入 Redis 事件发布（agent:{id}:events / channel:{id}:events）
    与 im-core 回复回传（POST {IM_CORE_URL}/api/messages/ingest）
"""

from __future__ import annotations

import json
import logging
import os
from typing import Any

from adapters import ADAPTER_REGISTRY
from adapters.base import (
    AdapterContext,
    AdapterError,
    AdapterUnavailableError,
    AgentPlatformAdapter,
)

logger = logging.getLogger(__name__)

DEFAULT_IM_CORE_URL = "http://localhost:8080"
DEFAULT_REDIS_URL = "redis://localhost:6379/0"


def _redis_url_from_env() -> str:
    host = os.getenv("REDIS_HOST") or "localhost"
    port = os.getenv("REDIS_PORT") or "6379"
    password = os.getenv("REDIS_PASSWORD") or ""
    db = os.getenv("REDIS_DB") or "0"
    auth = f":{password}@" if password else ""
    return f"redis://{auth}{host}:{port}/{db}"


class AdapterHost:
    """适配器宿主：管理适配器实例并把动作路由到对应适配器。"""

    def __init__(
        self,
        context: AdapterContext | None = None,
        adapters: dict[str, AgentPlatformAdapter] | None = None,
    ):
        self.ctx = context or AdapterContext()
        self._redis: Any | None = None
        self._im_core_url: str = DEFAULT_IM_CORE_URL
        self._adapters: dict[str, AgentPlatformAdapter] = {}
        if adapters is not None:
            self._adapters.update(adapters)
        else:
            for name, cls in ADAPTER_REGISTRY.items():
                try:
                    self._adapters[name] = cls(self.ctx)
                except Exception as exc:  # pragma: no cover - defensive
                    logger.warning("failed to initialize adapter %s: %s", name, exc)

    # ── 环境装配 ────────────────────────────────────────────────

    @classmethod
    def from_env(cls, db: Any | None = None) -> "AdapterHost":
        data_dir = os.getenv("ADAPTER_DATA_DIR") or os.path.join(os.getcwd(), "data", "adapters")
        ctx = AdapterContext(data_dir=data_dir)
        if db is not None:
            try:
                from adapters.approval_store import ApprovalStore

                ctx.approval_store = ApprovalStore(db)
            except Exception as exc:  # pragma: no cover - defensive
                logger.warning("ApprovalStore init failed (approval history disabled): %s", exc)
        host = cls(ctx)
        host._im_core_url = (os.getenv("IM_CORE_URL") or DEFAULT_IM_CORE_URL).rstrip("/")
        ctx.send_reply = host._post_reply
        try:
            import redis.asyncio as aioredis

            redis_url = os.getenv("REDIS_URL") or _redis_url_from_env()
            host._redis = aioredis.from_url(redis_url, decode_responses=True)
            ctx.emit_event = host._publish_event
            logger.info("AdapterHost: redis events enabled (%s)", redis_url)
        except Exception as exc:  # pragma: no cover - redis optional
            logger.info("AdapterHost: redis event publishing disabled (%s)", exc)
        return host

    # ── 默认回调（Redis 事件 / im-core 回复回传） ─────────────────

    async def _publish_event(self, event: dict[str, Any]) -> None:
        if not self._redis:
            return
        payload = json.dumps(event, ensure_ascii=False)
        channels = [f"agent:{event.get('agent_id', '')}:events"]
        channel_id = (event.get("payload") or {}).get("channel_id")
        if channel_id:
            channels.append(f"channel:{channel_id}:events")
        for ch in channels:
            await self._redis.publish(ch, payload)

    async def _post_reply(self, reply: dict[str, Any]) -> None:  # pragma: no cover - 网络调用
        import httpx

        url = f"{self._im_core_url}/api/messages/ingest"
        try:
            async with httpx.AsyncClient(timeout=10.0) as client:
                resp = await client.post(url, json=reply)
                if resp.status_code >= 400:
                    logger.warning("ingest failed (%s): %s", resp.status_code, resp.text[:200])
        except Exception as exc:
            logger.warning("post reply to im-core failed: %s", exc)

    # ── 查询 ────────────────────────────────────────────────────

    async def list_adapters(self) -> list[dict[str, Any]]:
        out: list[dict[str, Any]] = []
        for name, adapter in self._adapters.items():
            try:
                available = bool(await adapter.health_check())
            except Exception:
                available = False
            out.append({
                "name": name,
                "capabilities": sorted(adapter.capabilities),
                "available": available,
            })
        return out

    async def expire_stale_approvals(self) -> int:
        """启动时把 DB 里遗留的 pending 审批标记为 timeout（对应协程已随进程退出）。"""
        store = getattr(self.ctx, "approval_store", None)
        if store is None:
            return 0
        try:
            n = await store.expire_pending("Adapter Host 重启，未决审批自动失效")
            if n:
                logger.info("expired %d stale pending approvals on startup", n)
            return int(n or 0)
        except Exception as exc:  # pragma: no cover - defensive
            logger.warning("expire stale approvals failed: %s", exc)
            return 0

    async def reload_adapters(self) -> list[dict[str, Any]]:
        """重载适配器：按注册表重新实例化（同一 AdapterContext / 审批代理保持）。"""
        fresh: dict[str, AgentPlatformAdapter] = {}
        for name, cls in ADAPTER_REGISTRY.items():
            try:
                fresh[name] = cls(self.ctx)
            except Exception as exc:  # pragma: no cover - defensive
                logger.warning("failed to reload adapter %s: %s", name, exc)
        self._adapters = fresh
        return await self.list_adapters()

    async def list_approvals(self) -> list[dict[str, Any]]:
        """当前挂起的审批请求（Adapter Host 内存态；重启后未决审批失效）。"""
        try:
            return list(self.ctx.approvals.list_pending())
        except Exception as exc:  # pragma: no cover - defensive
            logger.warning("list approvals failed: %s", exc)
            return []

    def get_adapter(self, name: str) -> AgentPlatformAdapter | None:
        return self._adapters.get(name)

    def register(self, adapter: AgentPlatformAdapter) -> None:
        self._adapters[adapter.name] = adapter

    # ── 动作入口 ────────────────────────────────────────────────

    async def handle_post(self, path: str, body: dict[str, Any]) -> tuple[int, dict[str, Any]]:
        """处理 POST /adapters/{name}/{action} 与 POST /approvals/{id}，返回 (status_code, payload)。"""
        parts = [p for p in (path or "").split("/") if p]
        body = body if isinstance(body, dict) else {}

        # 运维：POST /ops/restart → 重载适配器
        if len(parts) >= 2 and parts[0] == "ops" and parts[1] == "restart":
            adapters = await self.reload_adapters()
            return 200, {"ok": True, "op": "restart", "adapters": adapters}

        # 审批回传：POST /approvals/{approval_id} {approved, comment?, actor?}
        if len(parts) == 2 and parts[0] == "approvals":
            approval_id = parts[1]
            approved = body.get("approved")
            if not isinstance(approved, bool):
                return 400, {"error": "approved (boolean) is required"}
            resolved = await self.ctx.approvals.resolve(
                approval_id,
                approved,
                comment=str(body.get("comment") or ""),
                actor=str(body.get("actor") or ""),
            )
            if not resolved:
                return 404, {"error": f"approval not found or already resolved: {approval_id}"}
            return 200, {
                "ok": True,
                "resolved": True,
                "approval_id": approval_id,
                "approved": approved,
            }

        if len(parts) < 3 or parts[0] != "adapters":
            return 404, {"error": "not found"}
        name, action = parts[1], parts[2]
        adapter = self._adapters.get(name)
        if adapter is None:
            return 404, {"error": f"unknown adapter: {name}"}

        try:
            if action == "provision":
                spec = body.get("spec") if isinstance(body.get("spec"), dict) else body
                return 200, await adapter.provision(spec or {})

            placement = body.get("placement") if isinstance(body.get("placement"), dict) else {}
            if action == "deprovision":
                return 200, await adapter.deprovision(placement or body)

            if action == "send":
                envelope = body.get("envelope")
                if not isinstance(placement, dict) or not placement or not isinstance(envelope, dict) or not envelope:
                    return 400, {"error": "placement and envelope are required"}
                result = await adapter.send(placement, envelope)
                return 200, result or {"ok": True}

            if action == "context":
                op = parts[3] if len(parts) > 3 else str(body.get("op") or "")
                if not op:
                    return 400, {"error": "context op is required"}
                return 200, await adapter.context_op(placement or body, op)

            if action == "ops":
                op = str(body.get("op") or (parts[3] if len(parts) > 3 else ""))
                if not op:
                    return 400, {"error": "ops op is required"}
                return 200, await adapter.ops(placement or body, op)

        except AdapterUnavailableError as exc:
            return 503, {"error": str(exc), "unavailable": True}
        except AdapterError as exc:
            return 400, {"error": str(exc)}
        except NotImplementedError:
            return 501, {"error": f"action not implemented: {action}"}
        except Exception as exc:  # pragma: no cover - defensive
            logger.error("adapter %s action %s failed: %s", name, action, exc, exc_info=True)
            return 500, {"error": str(exc)}

        return 404, {"error": f"unknown action: {action}"}
