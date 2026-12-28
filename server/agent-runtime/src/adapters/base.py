"""
Adapter protocol — v3 Adapter Host (P2-1)

把外部 Agent 平台（OpenClaw / Hermes / local_dev / claude_code ...）包成统一协议：

    provision(spec)            → placement        安置：在外部平台创建/配置员工
    deprovision(placement)     → dict             下线
    send(placement, envelope)  → dict             把消息信封送进外部员工；回复与状态事件经 AdapterContext 回传
    context_op(placement, op)  → dict             上下文操作（compress / archive / reset）
    ops(placement, op)         → dict             运维操作（restart / ...）

事件（→ Redis → im-core → WebSocket）与回复（→ im-core /api/messages/ingest）
都通过 AdapterContext 注入的回调发出，便于单测替换。
"""

from __future__ import annotations

import asyncio
import logging
import time
from dataclasses import dataclass
from typing import Any, Awaitable, Callable

logger = logging.getLogger(__name__)

# ── 能力声明 ────────────────────────────────────────────────────────────────
CAP_CHAT = "chat"
CAP_PROVISION = "provision"
CAP_EVENTS = "events"
CAP_SESSIONS = "sessions"
CAP_OPS = "ops"


# ── 错误 ────────────────────────────────────────────────────────────────────

class AdapterError(Exception):
    """通用适配器错误（→ HTTP 400）。"""


class AdapterUnavailableError(AdapterError):
    """外部平台不可用：未安装 / 未配置 / 无法连接（→ HTTP 503，上层可提示回退 local_dev）。"""


# ── 注册表 ──────────────────────────────────────────────────────────────────

ADAPTER_REGISTRY: dict[str, type["AgentPlatformAdapter"]] = {}


def register_adapter(name: str):
    """装饰器：把一个适配器类注册到 ADAPTER_REGISTRY。"""

    def wrapper(cls: type["AgentPlatformAdapter"]):
        cls.name = name
        ADAPTER_REGISTRY[name] = cls
        return cls

    return wrapper


def get_adapter_class(name: str) -> type["AgentPlatformAdapter"]:
    if name not in ADAPTER_REGISTRY:
        raise KeyError(f"unknown adapter: {name!r}. Available: {sorted(ADAPTER_REGISTRY)}")
    return ADAPTER_REGISTRY[name]


def list_registered_adapters() -> list[str]:
    return sorted(ADAPTER_REGISTRY)


# ── 运行时上下文 ─────────────────────────────────────────────────────────────

EventCallback = Callable[[dict[str, Any]], Awaitable[None]]
ReplyCallback = Callable[[dict[str, Any]], Awaitable[None]]


@dataclass
class AdapterContext:
    """适配器运行时上下文：数据目录 + 事件发布回调 + 回复回传回调。

    由 AdapterHost 注入（Redis / im-core）；测试可直接构造 fake 回调。
    """

    data_dir: str = "data/adapters"
    emit_event: EventCallback | None = None
    send_reply: ReplyCallback | None = None
    approval_timeout_s: float = 300.0
    approvals: Any = None

    def __post_init__(self) -> None:
        if self.approvals is None:
            # 延迟导入避免 approval.py ↔ base.py 循环依赖
            from adapters.approval import ApprovalBroker

            self.approvals = ApprovalBroker(self)

    async def event(
        self,
        agent_id: str,
        agent_name: str,
        event: str,
        payload: dict[str, Any] | None = None,
        task_id: str = "",
    ) -> None:
        """发布一条 agent_event（失败不影响主流程）。"""
        if self.emit_event is None:
            return
        ev = make_event(agent_id, agent_name, event, payload=payload, task_id=task_id)
        try:
            await self.emit_event(ev)
        except Exception as exc:  # pragma: no cover - defensive
            logger.warning("emit_event failed: %s", exc)

    async def reply(self, reply: dict[str, Any]) -> None:
        """把员工回复回传给 im-core（失败向上抛出，由适配器决定如何处理）。"""
        if self.send_reply is None:
            return
        await self.send_reply(reply)


# ── 信封 / 事件 工具函数 ─────────────────────────────────────────────────────

def make_event(
    agent_id: str,
    agent_name: str,
    event: str,
    payload: dict[str, Any] | None = None,
    task_id: str = "",
) -> dict[str, Any]:
    """构造与 agent-runtime EventBus 一致的 agent_event 结构（Go 事件桥直接消费）。"""
    return {
        "type": "agent_event",
        "agent_id": agent_id,
        "agent_name": agent_name,
        "event": event,
        "task_id": task_id,
        "payload": payload or {},
        "ts": int(time.time() * 1000),
    }


def envelope_target(envelope: dict[str, Any]) -> tuple[str, str]:
    """返回信封的目标员工 (id, name)。"""
    to = envelope.get("to_employee") or {}
    emp_id = str(to.get("id") or envelope.get("to_employee_id") or "")
    emp_name = str(to.get("name") or envelope.get("to_employee_name") or emp_id)
    return emp_id, emp_name


def envelope_channel(envelope: dict[str, Any]) -> str:
    return str(envelope.get("channel_id") or "")


def envelope_text(envelope: dict[str, Any]) -> str:
    """取信封正文文本（content 可以是 {type,text} 或字符串）。"""
    content = envelope.get("content")
    if isinstance(content, dict):
        return str(content.get("text") or "")
    if isinstance(content, str):
        return content
    return str(envelope.get("text") or "")


def envelope_history(envelope: dict[str, Any]) -> list[dict[str, str]]:
    """把 envelope.context.recent_messages 规范化为 [{role, content}]。"""
    recent = (envelope.get("context") or {}).get("recent_messages") or []
    out: list[dict[str, str]] = []
    for m in recent:
        if not isinstance(m, dict):
            continue
        text = str(m.get("text") or m.get("content") or "").strip()
        if not text:
            continue
        sender = str(m.get("from") or m.get("sender_name") or m.get("sender") or "")
        role = "user"
        prefix = f"[{sender}] " if sender else ""
        out.append({"role": role, "content": f"{prefix}{text}"})
    return out


def envelope_documents(envelope: dict[str, Any]) -> list[dict[str, str]]:
    """取信封 context.documents（项目组文档库 / 共享工作区文档）。"""
    raw = (envelope.get("context") or {}).get("documents") or []
    out: list[dict[str, str]] = []
    for d in raw:
        if not isinstance(d, dict):
            continue
        name = str(d.get("name") or "").strip()
        content = str(d.get("content") or "").strip()
        if name:
            out.append({"name": name, "content": content})
    return out


def format_documents_for_prompt(envelope: dict[str, Any], max_chars: int = 4000) -> str:
    """把 envelope.context.documents 拼成提示词里的「项目文档」块（限制总长度）。"""
    docs = envelope_documents(envelope)
    if not docs:
        return ""
    parts: list[str] = ["（群公告 / 项目文档，供参考）"]
    total = 0
    for d in docs:
        block = f"### {d['name']}\n{d['content']}"
        if total + len(block) > max_chars:
            remain = max_chars - total
            if remain > 60:
                parts.append(block[:remain] + "…")
            break
        parts.append(block)
        total += len(block)
    return "\n".join(parts)


def approval_mode_off(envelope: dict[str, Any]) -> bool:
    """频道级审批模式为 off（对话模式）：免适配器级审批。"""
    approval = (envelope.get("context") or {}).get("approval")
    return bool(isinstance(approval, dict) and approval.get("mode") == "off")


def review_auto_approve(envelope: dict[str, Any]) -> bool:
    """工作流自动任务（context.review.auto_approve=true）由平台发起，跳过适配器级人工审批。"""
    review = (envelope.get("context") or {}).get("review")
    return bool(isinstance(review, dict) and review.get("auto_approve"))


def requester_report_hint(envelope: dict[str, Any]) -> str:
    """员工→员工派活时，提示回复人完成后 @ 派活人汇报（平台会把回复转回 TA 继续推进）。

    只有 from.type == "agent"（同事派活 / 接力）才返回提示；人类或系统发来的消息返回空串。
    """
    src = envelope.get("from")
    if not isinstance(src, dict) or str(src.get("type") or "") != "agent":
        return ""
    name = str(src.get("name") or "").strip()
    if not name:
        return ""
    return (
        f"（{name} 是给你派活的同事：完成后请在回复开头 @{name} 汇报结果——"
        f"平台会把你的回复转回给 TA 继续推进；需要其他人配合也可以 @ 他们。）"
    )


def collab_channel_hint() -> str:
    """提示员工用「回复正文 @ 同事」协作，而不是用脚本/跨 agent 直发绕过平台。"""
    return (
        "（协作方式：直接在回复正文里 @同事姓名 即可派活/汇报——群/项目组内 @ 不在本群的同事也会由平台跨群路由；"
        "不要用脚本直接写数据库或调用 /api/messages/ingest，也不要用 OpenClaw 的跨 agent / sessions_send 直发，"
        "这些方式绕过平台，会被拦截或导致重复派活。）"
    )


def wrapup_report_hint() -> str:
    """平台约定：任务/项目全部交付结项时，输出固定格式的【结项汇报】，前端会渲染成汇报卡片。"""
    return (
        "（平台约定：当一项任务/项目全部交付、准备结项时，请单独用一条回复输出「结项汇报」，"
        "平台会把它渲染成汇报卡片；不要用代码块包围。固定格式：\n"
        "【结项汇报】\n"
        "完成：<一句话说明完成了什么>\n"
        "做了什么：\n- <关键步骤 / 分工 / 修订过程>\n"
        "产出位置：\n- <文件路径或链接>（对应哪份产出）\n"
        "待你确认的口径/事项：\n- <需要人类拍板的问题；没有写「无」>\n"
        "待排版内容：\n- <需要人类排版/上屏的内容；没有写「无」>\n"
        "）"
    )


def stage_report_hint() -> str:
    """平台约定：阶段汇报固定格式（前端渲染成阶段汇报卡片），避免长段散文/重复清单难读。"""
    return (
        "（平台约定：任务未完成、需要人类决策或本轮被打断时，请单独用一条回复输出「阶段汇报」；"
        "平台会把它渲染成阶段汇报卡片，不要用代码块包围。固定格式：\n"
        "【阶段汇报】\n"
        "状态：进行中 / 待你确认 / 卡住 / 已完成（选一个 + 一句话说明）\n"
        "本轮进展：<本轮实际做了什么、落盘/产出在哪，1–3 句>\n"
        "关键结论/证据：\n- <只写本轮新发现；引用路径即可，不要贴 diff 或大段原文>\n"
        "下一步：\n- <接下来准备做什么>\n"
        "需要你决定：\n- ① <问题 + 选项 + 你的建议；没有写「无」>\n"
        "要求：只写本轮新增/变化，不要重复上轮已说过的长清单；总共不超过 12 行；"
        "若本轮被工具轮次上限打断，只写「做到哪、还差什么」，不要贴完整待写入清单。）"
    )


def format_review_for_prompt(envelope: dict[str, Any], max_chars: int = 60000) -> str:
    """评审工作流材料：context.review（完整文档全文 / 上一轮评审 / 轮次）。"""
    review = (envelope.get("context") or {}).get("review")
    if not isinstance(review, dict):
        return ""
    parts: list[str] = ["（评审工作流材料）"]
    kind = str(review.get("kind") or "").strip()
    if kind:
        parts.append("任务类型：" + kind)
    name = str(review.get("document_name") or "").strip()
    version = review.get("version")
    round_no = review.get("round")
    max_rounds = review.get("max_rounds")
    if name:
        parts.append(f"文档：{name}（v{version}；第 {round_no}/{max_rounds} 轮）")
    prev = str(review.get("previous_review") or "").strip()
    if prev:
        parts.append("上一轮评审意见：\n" + prev[:12000])
    content = str(review.get("document_content") or "").strip()
    if content:
        parts.append("文档全文：\n" + content[:max_chars])
    return "\n".join(parts)


def envelope_chain_meta(envelope: dict[str, Any]) -> dict[str, Any]:
    """取出信封上的接力链信息，写入回复 meta 供 im-core 继续接力/防环。"""
    chain = envelope.get("chain") or {}
    meta: dict[str, Any] = {}
    if chain.get("id"):
        meta["chain_id"] = str(chain["id"])
        meta["depth"] = int(chain.get("depth") or 0)
        if chain.get("from_employee_id"):
            meta["from_employee_id"] = str(chain["from_employee_id"])
    return meta


def build_reply(
    envelope: dict[str, Any],
    sender_id: str,
    sender_name: str,
    text: str,
    *,
    meta: dict[str, Any] | None = None,
    tool_blocks: list[dict[str, Any]] | None = None,
    real: bool = False,
) -> dict[str, Any]:
    """构造 POST {im-core}/api/messages/ingest 的回复载荷。"""
    merged_meta: dict[str, Any] = dict(envelope_chain_meta(envelope))
    if meta:
        merged_meta.update(meta)
    if tool_blocks:
        merged_meta["tool_blocks"] = tool_blocks
    if real:
        merged_meta["real"] = True
    return {
        "channel_id": envelope_channel(envelope),
        "sender_id": sender_id,
        "sender_type": "agent",
        "sender_name": sender_name,
        "content": text,
        "meta": merged_meta or None,
    }


# ── 适配器基类 ───────────────────────────────────────────────────────────────

class AgentPlatformAdapter:
    """外部 Agent 平台适配器基类。子类实现需要的动作即可。"""

    name: str = ""
    capabilities: set[str] = set()

    def __init__(self, context: AdapterContext | None = None):
        self.ctx = context or AdapterContext()

    # ── 生命周期 ────────────────────────────────────────────────
    async def health_check(self) -> bool:
        """适配器/平台当前是否可用。"""
        return True

    # ── 安置 ────────────────────────────────────────────────────
    async def provision(self, spec: dict[str, Any]) -> dict[str, Any]:
        """创建一个员工安置，返回 placement：
        {agent_id, platform, endpoint, workspace, channels, status, config}
        """
        raise NotImplementedError

    async def deprovision(self, placement: dict[str, Any]) -> dict[str, Any]:
        """下线一个安置（默认幂等成功；外部数据不删除）。"""
        return {"ok": True}

    # ── 消息 ────────────────────────────────────────────────────
    async def send(self, placement: dict[str, Any], envelope: dict[str, Any]) -> dict[str, Any]:
        """把一条消息信封送进外部员工；回复与状态事件经 self.ctx 回传。

        返回简要结果（如 {"dispatched": True}），不代表回复已经生成。
        """
        raise NotImplementedError

    # ── 上下文 / 运维 ────────────────────────────────────────────
    async def context_op(self, placement: dict[str, Any], op: str) -> dict[str, Any]:
        """上下文操作：compress / archive / reset（外部平台不持有上下文时默认 no-op）。"""
        return {"ok": True, "op": op}

    async def ops(self, placement: dict[str, Any], op: str) -> dict[str, Any]:
        """运维操作：restart / ...（默认 no-op）。"""
        return {"ok": True, "op": op}


async def progress_heartbeat(
    ctx: "AdapterContext",
    *,
    agent_id: str,
    agent_name: str,
    channel_id: str,
    connector: str,
    task_id: str = "",
    interval_s: float = 4.0,
) -> None:
    """长任务期间定期发 working 事件，让前端知道仍在执行 + 已等待时长。"""
    started = time.monotonic()
    try:
        while True:
            await asyncio.sleep(interval_s)
            await ctx.event(
                agent_id,
                agent_name,
                "working",
                {
                    "channel_id": channel_id,
                    "connector": connector,
                    "stage": "执行中",
                    "elapsed_s": round(time.monotonic() - started, 1),
                },
                task_id=task_id,
            )
    except asyncio.CancelledError:
        return
