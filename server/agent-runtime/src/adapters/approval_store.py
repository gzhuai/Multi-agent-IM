"""ApprovalStore — 审批记录 DB 持久化（v3.1）。

审批内存态（ApprovalBroker 的 pending futures）仍是实时决策来源；
本 Store 把每条审批（pending → approved/denied/timeout）写入 PostgreSQL
`approvals` 表：刷新/重启后仍可追溯历史；Adapter Host 重启时把遗留 pending
标记为 timeout（等待中的协程已不存在，无法恢复）。

使用 agent-runtime 既有的 SQLAlchemy Database（asyncpg）。
"""

from __future__ import annotations

import json
import logging
from typing import Any

from sqlalchemy import text

logger = logging.getLogger(__name__)


class ApprovalStore:
    def __init__(self, db: Any):
        self.db = db

    async def save_pending(self, record: dict[str, Any]) -> None:
        if self.db is None:
            return
        async with self.db.session() as sess:
            await sess.execute(text("""
                INSERT INTO approvals (
                    id, channel_id, agent_id, agent_name, tool_name, action_description,
                    risk_level, tool_params, timeout_seconds, status, created_at, expires_at
                ) VALUES (
                    :id, :channel_id, :agent_id, :agent_name, :tool_name, :action_description,
                    :risk_level, CAST(:tool_params AS jsonb), :timeout_seconds, 'pending',
                    to_timestamp(:created_at / 1000.0), to_timestamp(:expires_at / 1000.0)
                )
                ON CONFLICT (id) DO NOTHING
            """), {
                "id": record["id"],
                "channel_id": record.get("channel_id") or "",
                "agent_id": record.get("agent_id") or "",
                "agent_name": record.get("agent_name") or "",
                "tool_name": record.get("tool_name") or "",
                "action_description": record.get("action_description") or "",
                "risk_level": record.get("risk_level") or "high",
                "tool_params": json.dumps(record.get("tool_params") or {}, ensure_ascii=False),
                "timeout_seconds": int(record.get("timeout_seconds") or 300),
                "created_at": int(record.get("created_at") or 0),
                "expires_at": int(record.get("expires_at") or 0),
            })
            await sess.commit()

    async def resolve(self, approval_id: str, status: str, comment: str = "", actor: str = "") -> None:
        if self.db is None:
            return
        async with self.db.session() as sess:
            await sess.execute(text("""
                UPDATE approvals
                SET status = :status, comment = :comment, actor = :actor, resolved_at = NOW()
                WHERE id = :id AND status = 'pending'
            """), {"id": approval_id, "status": status, "comment": comment or "", "actor": actor or ""})
            await sess.commit()

    async def expire_pending(self, reason: str = "Adapter Host 重启，未决审批自动失效") -> int:
        if self.db is None:
            return 0
        async with self.db.session() as sess:
            result = await sess.execute(text("""
                UPDATE approvals
                SET status = 'timeout', comment = :reason, resolved_at = NOW()
                WHERE status = 'pending'
            """), {"reason": reason})
            await sess.commit()
            return int(result.rowcount or 0)

    async def list_recent(self, limit: int = 50) -> list[dict[str, Any]]:
        if self.db is None:
            return []
        async with self.db.session() as sess:
            result = await sess.execute(text("""
                SELECT id, channel_id, agent_id, agent_name, tool_name, action_description,
                       risk_level, tool_params, timeout_seconds, status, comment, actor,
                       created_at, resolved_at
                FROM approvals ORDER BY created_at DESC LIMIT :limit
            """), {"limit": int(limit)})
            rows = result.fetchall()
        out: list[dict[str, Any]] = []
        for r in rows:
            params = r[7]
            if isinstance(params, str):
                try:
                    params = json.loads(params)
                except Exception:
                    params = {}
            out.append({
                "approval_id": r[0],
                "channel_id": r[1],
                "agent_id": r[2],
                "agent_name": r[3],
                "tool_name": r[4],
                "action_description": r[5],
                "risk_level": r[6],
                "tool_params": params or {},
                "timeout_seconds": r[8],
                "status": r[9],
                "comment": r[10] or "",
                "actor": r[11] or "",
                "created_at": r[12].isoformat() if r[12] else "",
                "resolved_at": r[13].isoformat() if r[13] else "",
            })
        return out
