"""ApprovalBroker — 审批往返（v3.1）。

适配器在执行高风险操作前调用 ``ctx.approvals.request(...)``：
  1. 发布 ``approval_needed`` 事件（→ Redis → im-core → WebSocket → 前端 ApprovalCard）
  2. 挂起等待人类决定（默认 300s，超时自动拒绝）
  3. im-core 调用 Adapter Host ``POST /approvals/{id}`` → ``resolve()`` 唤醒
  4. 发布 ``approval_granted`` / ``approval_denied`` / ``approval_timeout`` 事件

事件里的 ``payload.channel_id`` 决定广播到哪个频道；``approval_id`` 是回传凭证。
"""

from __future__ import annotations

import asyncio
import logging
import time
import uuid
from typing import Any

logger = logging.getLogger(__name__)


class ApprovalBroker:
    """内存审批代理（单 Adapter Host 实例；重启后未决审批自动失效为拒绝）。"""

    def __init__(self, ctx: Any, timeout_s: float | None = None):
        self.ctx = ctx
        self.timeout_s = timeout_s
        self._pending: dict[str, asyncio.Future[bool]] = {}
        self._meta: dict[str, dict[str, Any]] = {}

    def pending_ids(self) -> list[str]:
        return list(self._pending)

    async def request(
        self,
        *,
        agent_id: str,
        agent_name: str,
        channel_id: str,
        tool_name: str,
        action_description: str,
        risk_level: str = "high",
        tool_params: dict[str, Any] | None = None,
        timeout_s: float | None = None,
        task_id: str = "",
    ) -> bool:
        """发起审批并等待结果。返回 True=批准 / False=拒绝或超时。"""
        approval_id = uuid.uuid4().hex
        loop = asyncio.get_running_loop()
        fut: asyncio.Future[bool] = loop.create_future()
        timeout = self._resolve_timeout(timeout_s)
        created_at = int(time.time() * 1000)
        expires_at = created_at + int(timeout * 1000)
        meta = {
            "agent_id": agent_id,
            "agent_name": agent_name,
            "channel_id": channel_id,
            "tool_name": tool_name,
            "action_description": action_description,
            "risk_level": risk_level,
            "tool_params": dict(tool_params or {}),
            "timeout_s": timeout,
            "timeout_seconds": int(timeout),
            "created_at": created_at,
            "expires_at": expires_at,
            "task_id": task_id,
        }
        self._pending[approval_id] = fut
        self._meta[approval_id] = meta
        await self._persist_save({
            "id": approval_id,
            "channel_id": channel_id,
            "agent_id": agent_id,
            "agent_name": agent_name,
            "tool_name": tool_name,
            "action_description": action_description,
            "risk_level": risk_level,
            "tool_params": meta["tool_params"],
            "timeout_seconds": int(timeout),
            "created_at": created_at,
            "expires_at": expires_at,
        })

        await self.ctx.event(
            agent_id,
            agent_name,
            "approval_needed",
            {
                "channel_id": channel_id,
                "approval_id": approval_id,
                "tool_name": tool_name,
                "action_description": action_description,
                "risk_level": risk_level,
                "tool_params": meta["tool_params"],
                "timeout_seconds": int(timeout),
                "created_at": created_at,
                "expires_at": expires_at,
            },
            task_id=task_id,
        )

        try:
            return bool(await asyncio.wait_for(asyncio.shield(fut), timeout=timeout))
        except asyncio.TimeoutError:
            if self._pending.pop(approval_id, None) is fut:
                self._meta.pop(approval_id, None)
                await self._persist_resolve(approval_id, "timeout", f"审批超时（{int(timeout)}s）自动拒绝", "")
                await self.ctx.event(
                    agent_id,
                    agent_name,
                    "approval_timeout",
                    {
                        "channel_id": channel_id,
                        "approval_id": approval_id,
                        "approved": False,
                        "comment": f"审批超时（{int(timeout)}s）自动拒绝",
                    },
                    task_id=task_id,
                )
                return False
            # 超时与 resolve 竞争：以已解析结果为准
            if fut.done() and not fut.cancelled():
                return bool(fut.result())
            return False
        finally:
            if self._pending.get(approval_id) is fut:
                self._pending.pop(approval_id, None)
                self._meta.pop(approval_id, None)

    async def resolve(
        self,
        approval_id: str,
        approved: bool,
        comment: str = "",
        actor: str = "",
    ) -> bool:
        """处理人类审批决定。id 不存在 / 已处理 → 返回 False（幂等）。"""
        fut = self._pending.pop(approval_id, None)
        meta = self._meta.pop(approval_id, None)
        if fut is None or meta is None or fut.done():
            return False
        fut.set_result(bool(approved))
        await self._persist_resolve(
            approval_id, "approved" if approved else "denied", comment, actor,
        )
        event_name = "approval_granted" if approved else "approval_denied"
        await self.ctx.event(
            meta["agent_id"],
            meta["agent_name"],
            event_name,
            {
                "channel_id": meta["channel_id"],
                "approval_id": approval_id,
                "approved": bool(approved),
                "comment": comment,
                "actor": actor,
                "tool_name": meta["tool_name"],
            },
            task_id=meta.get("task_id", ""),
        )
        return True

    def list_pending(self) -> list[dict[str, Any]]:
        """返回当前待审批列表（供前端刷新后恢复审批卡片）。"""
        now = int(time.time() * 1000)
        out: list[dict[str, Any]] = []
        for approval_id, meta in list(self._meta.items()):
            fut = self._pending.get(approval_id)
            if fut is None or fut.done():
                continue
            if meta.get("expires_at", 0) and meta["expires_at"] <= now:
                continue
            out.append({
                "approval_id": approval_id,
                "agent_id": meta["agent_id"],
                "agent_name": meta["agent_name"],
                "channel_id": meta["channel_id"],
                "tool_name": meta["tool_name"],
                "action_description": meta["action_description"],
                "risk_level": meta["risk_level"],
                "tool_params": meta.get("tool_params") or {},
                "timeout_seconds": meta.get("timeout_seconds", int(meta.get("timeout_s", 300))),
                "created_at": meta.get("created_at", 0),
                "expires_at": meta.get("expires_at", 0),
            })
        out.sort(key=lambda x: x.get("created_at", 0))
        return out

    def _store(self):
        return getattr(self.ctx, "approval_store", None)

    async def _persist_save(self, record: dict[str, Any]) -> None:
        store = self._store()
        if store is None:
            return
        try:
            await store.save_pending(record)
        except Exception as exc:  # pragma: no cover - DB 不可用不阻断审批
            logger.warning("persist approval pending failed: %s", exc)

    async def _persist_resolve(self, approval_id: str, status: str, comment: str, actor: str) -> None:
        store = self._store()
        if store is None:
            return
        try:
            await store.resolve(approval_id, status, comment, actor)
        except Exception as exc:  # pragma: no cover
            logger.warning("persist approval resolve failed: %s", exc)

    def _resolve_timeout(self, timeout_s: float | None) -> float:
        for val in (timeout_s, self.timeout_s, getattr(self.ctx, "approval_timeout_s", None)):
            if val is not None:
                try:
                    return max(0.001, float(val))
                except (TypeError, ValueError):
                    continue
        return 300.0
