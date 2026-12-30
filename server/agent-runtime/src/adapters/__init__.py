"""
adapters — v3 AI 版飞书 Adapter Host (P2)

一个适配器对应一个外部 Agent 平台（OpenClaw / Hermes / local_dev / claude_code ...）。
适配器协议定义在 adapters/base.py，注册表在 ADAPTER_REGISTRY。
"""

from adapters.base import (
    ADAPTER_REGISTRY,
    AdapterContext,
    AdapterError,
    AdapterUnavailableError,
    AgentPlatformAdapter,
    CAP_CHAT,
    CAP_EVENTS,
    CAP_OPS,
    CAP_PROVISION,
    CAP_SESSIONS,
    get_adapter_class,
    list_registered_adapters,
    register_adapter,
)

# 触发内置适配器注册（导入即注册）
import adapters.local_dev  # noqa: F401,E402
import adapters.openclaw  # noqa: F401,E402
import adapters.claude_code  # noqa: F401,E402
import adapters.hermes  # noqa: F401,E402
import adapters.codex  # noqa: F401,E402
import adapters.deepseek_harness  # noqa: F401,E402

__all__ = [
    "ADAPTER_REGISTRY",
    "AdapterContext",
    "AdapterError",
    "AdapterUnavailableError",
    "AgentPlatformAdapter",
    "CAP_CHAT",
    "CAP_EVENTS",
    "CAP_OPS",
    "CAP_PROVISION",
    "CAP_SESSIONS",
    "get_adapter_class",
    "list_registered_adapters",
    "register_adapter",
]
