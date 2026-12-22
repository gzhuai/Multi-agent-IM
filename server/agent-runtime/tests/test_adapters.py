"""Adapter Host 单元测试（P2）：协议 / 注册表 / local_dev / openclaw / claude_code 适配器 / Host。"""

import json
import os

import pytest

from adapters import (
    ADAPTER_REGISTRY,
    AdapterContext,
    AdapterError,
    AdapterUnavailableError,
    AgentPlatformAdapter,
    get_adapter_class,
    list_registered_adapters,
)
from adapters.base import (
    build_reply,
    envelope_history,
    envelope_target,
    envelope_text,
    make_event,
)
from adapters.claude_code import ClaudeCodeAdapter, parse_claude_cli_output
from adapters.docs import build_soul_md, safe_doc_name, write_role_docs
from adapters.host import AdapterHost
from adapters.local_dev import LocalDevAdapter
from adapters.openclaw import OpenClawAdapter


# ── 测试工具 ──────────────────────────────────────────────────────────────────

def make_ctx(tmp_path):
    events, replies = [], []

    async def emit(ev):
        events.append(ev)

    async def reply(r):
        replies.append(r)

    ctx = AdapterContext(
        data_dir=str(tmp_path / "data"), emit_event=emit, send_reply=reply
    )
    return ctx, events, replies


def make_envelope(text="整理一下当前进度", channel_id="g_album", emp_id="emp_1", emp_name="辛西亚", chain=None):
    env = {
        "id": "msg_1",
        "channel_id": channel_id,
        "to_employee": {"id": emp_id, "name": emp_name, "role": "项目经理"},
        "from": {"type": "human", "id": "u1", "name": "你"},
        "mentions": [emp_id],
        "content": {"type": "text", "text": text},
        "routing": {"reason": "mention"},
        "context": {
            "recent_messages": [
                {"from": "你", "text": "早上好"},
                {"from": "辛西亚", "text": "收到"},
            ]
        },
        "created_at": "2026-12-22T10:00:00Z",
    }
    if chain:
        env["chain"] = chain
    return env


# ── 注册表 / 基类工具 ────────────────────────────────────────────────────────

def test_registry_contains_builtin_adapters():
    assert {"local_dev", "openclaw", "claude_code"} <= set(ADAPTER_REGISTRY)
    assert list_registered_adapters() == sorted(ADAPTER_REGISTRY)
    assert get_adapter_class("local_dev") is LocalDevAdapter
    with pytest.raises(KeyError):
        get_adapter_class("nope-not-registered")


def test_make_event_structure():
    ev = make_event("emp_1", "辛西亚", "thinking", {"channel_id": "c1"})
    assert ev["type"] == "agent_event"
    assert ev["agent_id"] == "emp_1"
    assert ev["agent_name"] == "辛西亚"
    assert ev["event"] == "thinking"
    assert ev["payload"] == {"channel_id": "c1"}
    assert isinstance(ev["ts"], int) and ev["ts"] > 0
    assert ev["task_id"] == ""


def test_envelope_helpers():
    env = make_envelope("你好 @盖茨")
    assert envelope_target(env) == ("emp_1", "辛西亚")
    assert envelope_text(env) == "你好 @盖茨"
    assert envelope_text({**env, "content": "纯字符串"}) == "纯字符串"
    hist = envelope_history(env)
    assert hist == [
        {"role": "user", "content": "[你] 早上好"},
        {"role": "user", "content": "[辛西亚] 收到"},
    ]
    assert envelope_target({}) == ("", "")
    assert envelope_history({}) == []


def test_build_reply_merges_chain_meta():
    env = make_envelope("hi")
    env["chain"] = {"id": "chain-abc", "depth": 2, "from_employee_id": "emp_cynthia"}
    reply = build_reply(env, "emp_gates", "盖茨", "技术方案如下", tool_blocks=[{"type": "tool"}], real=True)
    assert reply["channel_id"] == "g_album"
    assert reply["sender_id"] == "emp_gates"
    assert reply["sender_type"] == "agent"
    assert reply["sender_name"] == "盖茨"
    assert reply["content"] == "技术方案如下"
    meta = reply["meta"]
    assert meta["chain_id"] == "chain-abc"
    assert meta["depth"] == 2
    assert meta["from_employee_id"] == "emp_cynthia"
    assert meta["real"] is True
    assert meta["tool_blocks"] == [{"type": "tool"}]

    plain = build_reply(make_envelope("x"), "e", "n", "t")
    assert plain["meta"] is None


def test_docs_helpers(tmp_path):
    assert safe_doc_name("../../evil.md") == "evil.md"
    assert safe_doc_name("a/b:c") == "b_c.md"
    assert safe_doc_name("") == "role-doc.md"
    assert safe_doc_name("SOP") == "SOP.md"

    soul = build_soul_md({"name": "莉莉", "role": "视觉设计师", "team": "设计团队", "soul": "细节控"})
    assert "# 莉莉" in soul
    assert "岗位：视觉设计师" in soul
    assert "团队：设计团队" in soul
    assert "细节控" in soul

    ws = os.path.join(tmp_path, "ws")
    written = write_role_docs(
        ws,
        {
            "name": "莉莉",
            "role": "设计师",
            "role_docs": ["角色设定.md", {"name": "SOP.md", "content": "# SOP 内容"}],
        },
    )
    assert "SOUL.md" in written
    assert "角色设定.md" in written
    assert "SOP.md" in written
    assert os.path.isfile(os.path.join(ws, "SOUL.md"))
    with open(os.path.join(ws, "角色设定.md"), encoding="utf-8") as f:
        assert "姓名：莉莉" in f.read()
    with open(os.path.join(ws, "SOP.md"), encoding="utf-8") as f:
        assert f.read() == "# SOP 内容"


# ── LocalDevAdapter ──────────────────────────────────────────────────────────

async def test_local_dev_provision(tmp_path):
    ctx, events, replies = make_ctx(tmp_path)
    adapter = LocalDevAdapter(ctx)
    assert await adapter.health_check() is True
    assert {"chat", "provision", "events"} <= adapter.capabilities

    placement = await adapter.provision({
        "agent_id": "emp_lily",
        "name": "莉莉",
        "role": "视觉设计师",
        "team": "设计团队",
        "soul": "细节控，先看参考再动手",
        "role_docs": ["角色设定.md"],
    })
    assert placement["agent_id"] == "emp_lily"
    assert placement["platform"] == "local_dev"
    assert placement["endpoint"] == "localdev://employees/emp_lily"
    assert placement["status"] == "active"
    assert placement["channels"] == ["内部 IM"]
    ws = placement["workspace"]
    assert ws.endswith(os.path.join("employees", "emp_lily"))
    assert os.path.isfile(os.path.join(ws, "SOUL.md"))
    assert os.path.isfile(os.path.join(ws, "角色设定.md"))
    with open(os.path.join(ws, "SOUL.md"), encoding="utf-8") as f:
        content = f.read()
    assert "莉莉" in content and "细节控" in content


async def test_local_dev_provision_requires_agent_id(tmp_path):
    ctx, _, _ = make_ctx(tmp_path)
    adapter = LocalDevAdapter(ctx)
    with pytest.raises(AdapterError):
        await adapter.provision({"name": "无 id"})


async def test_local_dev_send_with_injected_llm(tmp_path):
    ctx, events, replies = make_ctx(tmp_path)
    captured = {}

    async def fake_llm(system_prompt, messages):
        captured["system"] = system_prompt
        captured["messages"] = messages
        return "  好的，我来牵头。  "

    adapter = LocalDevAdapter(ctx, llm_fn=fake_llm)
    placement = await adapter.provision({"agent_id": "emp_1", "name": "辛西亚", "role": "项目经理", "soul": "铁腕但温柔"})
    env = make_envelope("整理一下当前进度", chain={"id": "chain-x", "depth": 1, "from_employee_id": "emp_0"})

    result = await adapter.send(placement, env)

    assert result["dispatched"] is True
    assert result["reply_text"] == "好的，我来牵头。"
    # 事件
    assert [e["event"] for e in events] == ["thinking", "agent_done"]
    assert events[0]["agent_id"] == "emp_1"
    assert events[0]["agent_name"] == "辛西亚"
    assert events[0]["payload"]["channel_id"] == "g_album"
    # 回复
    assert len(replies) == 1
    reply = replies[0]
    assert reply["sender_id"] == "emp_1"
    assert reply["sender_name"] == "辛西亚"
    assert reply["channel_id"] == "g_album"
    assert reply["content"] == "好的，我来牵头。"
    assert reply["meta"]["chain_id"] == "chain-x"
    assert reply["meta"]["depth"] == 1
    # LLM 输入
    assert "铁腕但温柔" in captured["system"]
    assert captured["messages"][-1]["content"] == "整理一下当前进度"
    assert len(captured["messages"]) >= 2  # 历史 + 当前


async def test_local_dev_send_fallback_without_api_key(tmp_path, monkeypatch):
    monkeypatch.delenv("DEEPSEEK_API_KEY", raising=False)
    ctx, events, replies = make_ctx(tmp_path)
    adapter = LocalDevAdapter(ctx, api_key="")
    placement = await adapter.provision({"agent_id": "emp_2", "name": "盖茨", "role": "技术负责人"})
    env = make_envelope("同步技术方案", emp_id="emp_2", emp_name="盖茨")

    result = await adapter.send(placement, env)
    assert result["dispatched"] is True
    assert "盖茨" in result["reply_text"]
    assert "同步技术方案" in result["reply_text"]
    assert len(replies) == 1
    assert replies[0]["content"] == result["reply_text"]
    assert [e["event"] for e in events] == ["thinking", "agent_done"]


async def test_local_dev_send_llm_error_falls_back(tmp_path):
    ctx, _, replies = make_ctx(tmp_path)

    async def broken_llm(system_prompt, messages):
        raise RuntimeError("llm down")

    adapter = LocalDevAdapter(ctx, llm_fn=broken_llm)
    placement = await adapter.provision({"agent_id": "emp_3", "name": "萨默"})
    result = await adapter.send(placement, make_envelope("看下视觉", emp_id="emp_3", emp_name="萨默"))
    assert result["dispatched"] is True
    assert "萨默" in result["reply_text"], "LLM 失败应使用兜底回复"
    assert len(replies) == 1


async def test_local_dev_uses_deepseek_http(tmp_path):
    calls = []

    class FakeResp:
        def raise_for_status(self):
            return None

        def json(self):
            return {"choices": [{"message": {"content": " DeepSeek 的回复 "}}]}

    class FakeClient:
        async def post(self, url, json=None, headers=None):
            calls.append({"url": url, "json": json, "headers": headers})
            return FakeResp()

    ctx, _, replies = make_ctx(tmp_path)
    adapter = LocalDevAdapter(ctx, http_client=FakeClient(), api_key="sk-test", model="deepseek-chat",
                              base_url="https://api.deepseek.com")
    placement = await adapter.provision({"agent_id": "emp_4", "name": "奥利维亚"})
    result = await adapter.send(placement, make_envelope("来几条标题", emp_id="emp_4", emp_name="奥利维亚"))

    assert result["reply_text"] == "DeepSeek 的回复"
    assert replies[0]["content"] == "DeepSeek 的回复"
    assert len(calls) == 1
    assert calls[0]["url"] == "https://api.deepseek.com/chat/completions"
    assert calls[0]["headers"]["Authorization"] == "Bearer sk-test"
    body = calls[0]["json"]
    assert body["model"] == "deepseek-chat"
    assert body["messages"][0]["role"] == "system"
    assert body["messages"][-1]["content"] == "来几条标题"


# ── OpenClawAdapter ──────────────────────────────────────────────────────────

async def test_openclaw_unavailable(tmp_path, monkeypatch):
    monkeypatch.delenv("OPENCLAW_BASE_URL", raising=False)
    ctx, _, _ = make_ctx(tmp_path)
    adapter = OpenClawAdapter(ctx, which=lambda _name: None)
    assert await adapter.health_check() is False

    with pytest.raises(AdapterUnavailableError):
        await adapter.provision({"agent_id": "emp_x", "name": "X"})

    with pytest.raises(AdapterUnavailableError):
        await adapter.send({"agent_id": "emp_x"}, make_envelope("hi", emp_id="emp_x"))


async def test_openclaw_provision_cli_available(tmp_path, monkeypatch):
    monkeypatch.delenv("OPENCLAW_BASE_URL", raising=False)
    ctx, _, _ = make_ctx(tmp_path)
    adapter = OpenClawAdapter(ctx, which=lambda name: "/usr/bin/openclaw" if name == "openclaw" else None)
    assert await adapter.health_check() is True

    placement = await adapter.provision({"agent_id": "emp_abc12345", "name": "辛西亚", "role": "项目经理"})
    assert placement["platform"] == "openclaw"
    assert placement["endpoint"] == "openclaw://local/agent-emp_abc1"
    assert placement["config"]["mode"] == "cli-local"
    assert os.path.isfile(os.path.join(placement["workspace"], "SOUL.md"))

    # CLI 已安装但无网关地址：send 报 unavailable（提示配置或回退 local_dev）
    with pytest.raises(AdapterUnavailableError):
        await adapter.send(placement, make_envelope("hi"))


async def test_openclaw_send_http_gateway(tmp_path):
    calls = []

    class FakeResp:
        def raise_for_status(self):
            return None

        def json(self):
            return {"text": "OpenClaw 网关回复"}

    class FakeClient:
        async def post(self, url, json=None, headers=None):
            calls.append({"url": url, "json": json, "headers": headers})
            return FakeResp()

    ctx, events, replies = make_ctx(tmp_path)
    adapter = OpenClawAdapter(ctx, http_client=FakeClient(), base_url="http://openclaw.local", api_key="oc-key")
    assert await adapter.health_check() is True

    placement = await adapter.provision({"agent_id": "emp_oc1", "name": "盖茨"})
    assert placement["endpoint"] == "http://openclaw.local/agents/emp_oc1"
    assert placement["config"]["mode"] == "http"

    result = await adapter.send(placement, make_envelope("看一下技术方案", emp_id="emp_oc1", emp_name="盖茨"))
    assert result["reply_text"] == "OpenClaw 网关回复"
    assert len(calls) == 1
    assert calls[0]["url"] == "http://openclaw.local/agent/think"
    assert calls[0]["headers"]["Authorization"] == "Bearer oc-key"
    assert calls[0]["json"]["text"] == "看一下技术方案"
    assert replies[0]["content"] == "OpenClaw 网关回复"
    assert replies[0]["sender_id"] == "emp_oc1"
    assert [e["event"] for e in events] == ["thinking", "agent_done"]


async def test_openclaw_gateway_error_maps_to_adapter_error(tmp_path):
    class FakeClient:
        async def post(self, url, json=None, headers=None):
            raise RuntimeError("connection refused")

    ctx, _, _ = make_ctx(tmp_path)
    adapter = OpenClawAdapter(ctx, http_client=FakeClient(), base_url="http://openclaw.local")
    placement = await adapter.provision({"agent_id": "emp_oc2", "name": "X"})
    with pytest.raises(AdapterError):
        await adapter.send(placement, make_envelope("hi", emp_id="emp_oc2"))


def test_openclaw_gateway_base_url_priority(tmp_path):
    ctx, _, _ = make_ctx(tmp_path)
    adapter = OpenClawAdapter(ctx, base_url="http://env-level", which=lambda _n: None)
    assert adapter.gateway_base_url({"config": {"base_url": "http://placement-level/"}}) == "http://placement-level"
    assert adapter.gateway_base_url({"config": {}}) == "http://env-level"
    assert adapter.is_available() is True


# ── ClaudeCodeAdapter ────────────────────────────────────────────────────────

def test_parse_claude_cli_output():
    assert parse_claude_cli_output('{"result":"ok","num_turns":1}') == {"result": "ok", "num_turns": 1}
    assert parse_claude_cli_output('﻿{"result":"bom"}') == {"result": "bom"}
    prefixed = '[claude-code:warning] something\n{"result":"after-warning","duration_ms":100}'
    assert parse_claude_cli_output(prefixed)["result"] == "after-warning"
    assert parse_claude_cli_output('log line\n{"result":"last-line"}') == {"result": "last-line"}
    assert parse_claude_cli_output("") == {}
    assert parse_claude_cli_output("not json at all") == {}
    assert parse_claude_cli_output("[1,2,3]") == {}
    assert parse_claude_cli_output("42") == {}


async def test_claude_code_unavailable(tmp_path):
    ctx, _, _ = make_ctx(tmp_path)
    adapter = ClaudeCodeAdapter(ctx, which=lambda _n: None)
    assert await adapter.health_check() is False

    # provision 不依赖 CLI 可用（写工作区即可）
    placement = await adapter.provision({"agent_id": "emp_cc", "name": "Claude Code", "workspace": str(tmp_path / "ws_cc")})
    assert placement["endpoint"] == "cli://local/claude-code"
    assert placement["config"]["max_turns"] == 4
    assert placement["config"]["permission_mode"] == "acceptEdits"

    with pytest.raises(AdapterUnavailableError):
        await adapter.send(placement, make_envelope("hi", emp_id="emp_cc", emp_name="Claude Code"))


async def test_claude_code_send_success(tmp_path):
    captured = {}

    async def fake_runner(args, prompt, cwd):
        captured["args"] = args
        captured["prompt"] = prompt
        captured["cwd"] = cwd
        return 0, json.dumps({
            "result": "我已经读完 README.md 和 notes.md。",
            "duration_ms": 1100,
            "total_cost_usd": 0.0928,
            "num_turns": 3,
            "is_error": False,
        }), ""

    ctx, events, replies = make_ctx(tmp_path)
    adapter = ClaudeCodeAdapter(ctx, which=lambda _n: None, runner=fake_runner)
    assert await adapter.health_check() is True  # 注入 runner 即视为可用

    ws = str(tmp_path / "ws_cc")
    placement = await adapter.provision({"agent_id": "emp_cc", "name": "Claude Code", "workspace": ws})
    env = make_envelope("用一句话证明你是真实运行的 Claude Code", emp_id="emp_cc", emp_name="Claude Code",
                        chain={"id": "chain-cc", "depth": 0})

    result = await adapter.send(placement, env)

    assert result["dispatched"] is True
    assert result["turns"] == 3
    assert result["cost_usd"] == pytest.approx(0.0928)
    # 命令形态
    args = captured["args"]
    assert args[:3] == ["claude", "-p", "-"]
    assert "--output-format" in args and args[args.index("--output-format") + 1] == "json"
    assert args[args.index("--max-turns") + 1] == "4"
    assert args[args.index("--permission-mode") + 1] == "acceptEdits"
    assert captured["prompt"].endswith("用一句话证明你是真实运行的 Claude Code")
    assert "来自 你" in captured["prompt"]
    assert captured["cwd"] == ws
    # 回复与 meta
    reply = replies[0]
    assert reply["content"] == "我已经读完 README.md 和 notes.md。"
    assert reply["sender_id"] == "emp_cc"
    assert reply["meta"]["real"] is True
    assert reply["meta"]["chain_id"] == "chain-cc"
    block = reply["meta"]["tool_blocks"][0]
    assert block["name"] == "claude -p"
    assert "3 turns" in block["target"] and "$0.0928" in block["target"]
    assert block["status"] == "1.1s"
    # 事件
    assert [e["event"] for e in events] == ["thinking", "agent_done"]
    assert events[1]["payload"]["turns"] == 3


async def test_claude_code_send_error_result(tmp_path):
    async def fake_runner(args, prompt, cwd):
        return 0, json.dumps({"is_error": True, "result": "rate limited"}), ""

    ctx, _, replies = make_ctx(tmp_path)
    adapter = ClaudeCodeAdapter(ctx, runner=fake_runner)
    placement = await adapter.provision({"agent_id": "emp_cc", "workspace": str(tmp_path / "ws")})
    with pytest.raises(AdapterError) as exc:
        await adapter.send(placement, make_envelope("hi", emp_id="emp_cc"))
    assert "rate limited" in str(exc.value)
    assert replies == []


async def test_claude_code_send_non_json_falls_back(tmp_path):
    async def fake_runner(args, prompt, cwd):
        return 0, "plain text output from claude", ""

    ctx, _, replies = make_ctx(tmp_path)
    adapter = ClaudeCodeAdapter(ctx, runner=fake_runner)
    placement = await adapter.provision({"agent_id": "emp_cc", "workspace": str(tmp_path / "ws")})
    result = await adapter.send(placement, make_envelope("hi", emp_id="emp_cc"))
    assert result["parsed"] is False
    assert replies[0]["content"] == "plain text output from claude"
    assert "tool_blocks" not in (replies[0]["meta"] or {}) or not replies[0]["meta"].get("real")


async def test_claude_code_runner_exception(tmp_path):
    async def bad_runner(args, prompt, cwd):
        raise OSError("claude not found")

    ctx, _, _ = make_ctx(tmp_path)
    adapter = ClaudeCodeAdapter(ctx, runner=bad_runner)
    placement = await adapter.provision({"agent_id": "emp_cc", "workspace": str(tmp_path / "ws")})
    with pytest.raises(AdapterError):
        await adapter.send(placement, make_envelope("hi", emp_id="emp_cc"))


# ── AdapterHost ──────────────────────────────────────────────────────────────

async def test_host_list_adapters(tmp_path, monkeypatch):
    monkeypatch.delenv("OPENCLAW_BASE_URL", raising=False)
    ctx, _, _ = make_ctx(tmp_path)
    host = AdapterHost(ctx, adapters={
        "local_dev": LocalDevAdapter(ctx),
        "openclaw": OpenClawAdapter(ctx, which=lambda _n: None),
        "claude_code": ClaudeCodeAdapter(ctx, which=lambda _n: None),
    })
    adapters = await host.list_adapters()
    by_name = {a["name"]: a for a in adapters}
    assert set(by_name) == {"local_dev", "openclaw", "claude_code"}
    assert by_name["local_dev"]["available"] is True
    assert by_name["openclaw"]["available"] is False
    assert by_name["claude_code"]["available"] is False
    assert "provision" in by_name["local_dev"]["capabilities"]
    assert "chat" in by_name["local_dev"]["capabilities"]


async def test_host_provision_and_send_flow(tmp_path):
    ctx, events, replies = make_ctx(tmp_path)

    async def fake_llm(system_prompt, messages):
        return "莉莉收到，我来处理。"

    host = AdapterHost(ctx, adapters={"local_dev": LocalDevAdapter(ctx, llm_fn=fake_llm)})

    status, placement = await host.handle_post("/adapters/local_dev/provision", {
        "agent_id": "emp_lily", "name": "莉莉", "role": "视觉设计师",
    })
    assert status == 200
    assert placement["endpoint"] == "localdev://employees/emp_lily"
    assert placement["platform"] == "local_dev"
    assert os.path.isfile(os.path.join(placement["workspace"], "SOUL.md"))

    status, result = await host.handle_post("/adapters/local_dev/send", {
        "placement": placement,
        "envelope": make_envelope("做一版视觉规范", emp_id="emp_lily", emp_name="莉莉"),
    })
    assert status == 200
    assert result["dispatched"] is True
    assert len(replies) == 1
    assert replies[0]["content"] == "莉莉收到，我来处理。"
    assert replies[0]["sender_id"] == "emp_lily"
    assert [e["event"] for e in events] == ["thinking", "agent_done"]

    # provision 也接受 {"spec": {...}} 包装
    status, placement2 = await host.handle_post("/adapters/local_dev/provision", {
        "spec": {"agent_id": "emp_lily2", "name": "莉莉2"},
    })
    assert status == 200
    assert placement2["agent_id"] == "emp_lily2"


async def test_host_handle_post_errors(tmp_path, monkeypatch):
    monkeypatch.delenv("OPENCLAW_BASE_URL", raising=False)
    ctx, _, _ = make_ctx(tmp_path)
    host = AdapterHost(ctx, adapters={
        "local_dev": LocalDevAdapter(ctx),
        "openclaw": OpenClawAdapter(ctx, which=lambda _n: None),
    })

    status, data = await host.handle_post("/adapters/nope/provision", {})
    assert status == 404 and "unknown adapter" in data["error"]

    status, data = await host.handle_post("/adapters/local_dev/whatever", {})
    assert status == 404 and "unknown action" in data["error"]

    status, _ = await host.handle_post("/api/other", {})
    assert status == 404

    # send 缺 placement / envelope
    status, data = await host.handle_post("/adapters/local_dev/send", {"placement": {"agent_id": "e"}})
    assert status == 400
    status, data = await host.handle_post("/adapters/local_dev/send", {"envelope": make_envelope()})
    assert status == 400

    # 适配器错误 → 400
    status, data = await host.handle_post("/adapters/local_dev/provision", {"name": "无 id"})
    assert status == 400 and "agent_id" in data["error"]

    # 不可用 → 503 + unavailable 标记（上层可据此提示回退 local_dev）
    status, data = await host.handle_post("/adapters/openclaw/provision", {"agent_id": "emp_x", "name": "X"})
    assert status == 503
    assert data.get("unavailable") is True

    # context / ops
    status, data = await host.handle_post("/adapters/local_dev/context", {"placement": {"agent_id": "e"}})
    assert status == 400
    status, data = await host.handle_post("/adapters/local_dev/context/compress", {"placement": {"agent_id": "e"}})
    assert status == 200 and data["ok"] is True and data["op"] == "compress"
    status, data = await host.handle_post("/adapters/local_dev/ops", {"placement": {"agent_id": "e"}, "op": "restart"})
    assert status == 200 and data["ok"] is True and data["op"] == "restart"
    status, _ = await host.handle_post("/adapters/local_dev/ops", {"placement": {"agent_id": "e"}})
    assert status == 400


async def test_host_not_implemented_action_returns_501(tmp_path):
    class Stub(AgentPlatformAdapter):
        name = "stub"
        capabilities = {"chat"}

        async def health_check(self):
            return True

    ctx, _, _ = make_ctx(tmp_path)
    host = AdapterHost(ctx, adapters={"stub": Stub(ctx)})
    status, data = await host.handle_post("/adapters/stub/provision", {"agent_id": "x"})
    assert status == 501
    assert "not implemented" in data["error"]
