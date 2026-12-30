"""Adapter Host 单元测试（P2）：协议 / 注册表 / local_dev / openclaw / claude_code 适配器 / Host。"""

import asyncio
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
    requester_report_hint,
)
from adapters.claude_code import ClaudeCodeAdapter, parse_claude_cli_output
from adapters.docs import build_soul_md, safe_doc_name, write_role_docs
from adapters.host import AdapterHost
from adapters.local_dev import LocalDevAdapter
from adapters.openclaw import OpenClawAdapter, parse_openclaw_agent_output
from adapters.hermes import HermesAdapter, parse_hermes_cli_output
from adapters.codex import CodexAdapter, parse_codex_exec_output
from adapters.deepseek_harness import (
    DEFAULT_DSH_BIN,
    DEFAULT_PERMISSION_MODE,
    DEFAULT_PROFILE,
    DEFAULT_TIMEOUT_S,
    UNAVAILABLE_MSG,
    DeepSeekHarnessAdapter,
    load_session_state,
    parse_dsh_headless_output,
    save_session_state,
)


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


# ── OpenClawAdapter（v3.1 联调）：本机 openclaw CLI 真实员工（一员工一隔离 agent）──

def _oc_json(text="收到", session="oc-session-1", duration_ms=1234):
    return json.dumps({
        "payloads": [{"text": text, "mediaUrl": None}],
        "meta": {
            "durationMs": duration_ms,
            "agentMeta": {
                "sessionId": session,
                "provider": "deepseek",
                "model": "deepseek-v4-flash",
            },
        },
    })


def _fake_oc_runner(output=None, calls=None, stderr="", rc=0):
    async def run(args, stdin_text, cwd):
        if calls is not None:
            calls.append({"args": list(args), "stdin": stdin_text, "cwd": cwd})
        return rc, output if output is not None else _oc_json(), stderr
    return run


def test_parse_openclaw_agent_output():
    out = parse_openclaw_agent_output(_oc_json("收到", "sess-9", 2222))
    assert out["text"] == "收到"
    assert out["session_id"] == "sess-9"
    assert out["provider"] == "deepseek"
    assert out["duration_ms"] == 2222
    # 带 ANSI / 噪音前缀仍能解析
    noisy = "\x1b[32m[info]\x1b[0m starting\n" + _oc_json("完成")
    assert parse_openclaw_agent_output(noisy)["text"] == "完成"
    assert parse_openclaw_agent_output("not json")["text"] == ""


async def test_openclaw_unavailable(tmp_path, monkeypatch):
    monkeypatch.delenv("OPENCLAW_BASE_URL", raising=False)
    ctx, _, _ = make_ctx(tmp_path)
    adapter = OpenClawAdapter(ctx, which=lambda _name: None, state_dir=str(tmp_path / "oc"))
    assert await adapter.health_check() is False

    with pytest.raises(AdapterUnavailableError):
        await adapter.provision({"agent_id": "emp_x", "name": "X"})

    with pytest.raises(AdapterUnavailableError):
        await adapter.send({"agent_id": "emp_x"}, make_envelope("hi", emp_id="emp_x"))


async def test_openclaw_provision_creates_isolated_agent(tmp_path, monkeypatch):
    monkeypatch.delenv("OPENCLAW_BASE_URL", raising=False)
    calls = []
    ctx, _, _ = make_ctx(tmp_path)
    oc_state = str(tmp_path / "openclaw_state")
    adapter = OpenClawAdapter(
        ctx, which=lambda _n: None, runner=_fake_oc_runner(calls=calls),
        state_dir=oc_state, api_key="sk-test",
    )
    assert await adapter.health_check() is True
    ws = str(tmp_path / "ws_oc")
    placement = await adapter.provision({
        "agent_id": "emp_oc_1234", "name": "盖茨", "role": "技术负责人",
        "soul": "技术洁癖：先给方案再给风险", "workspace": ws,
    })
    oc_id = placement["config"]["openclaw_agent_id"]
    assert placement["platform"] == "openclaw"
    assert oc_id == "v3empoc1234"
    assert placement["endpoint"] == f"openclaw://local/agent-{oc_id}"
    assert placement["config"]["require_approval"] is True
    # 1) agents add
    add_call = calls[0]
    assert add_call["args"][:3] == ["openclaw", "agents", "add"]
    assert add_call["args"][3] == oc_id
    assert "--non-interactive" in add_call["args"]
    assert add_call["args"][add_call["args"].index("--workspace") + 1] == ws
    # 2) 为该 agent 写 auth profile（key 走 stdin，不出现在 argv）
    auth_call = calls[1]
    assert auth_call["args"][:3] == ["openclaw", "models", "--agent"]
    assert auth_call["args"][3] == oc_id
    assert auth_call["args"][4:6] == ["auth", "paste-api-key"]
    assert auth_call["args"][auth_call["args"].index("--provider") + 1] == "deepseek"
    assert auth_call["stdin"] == "sk-test"
    assert "sk-test" not in " ".join(auth_call["args"])
    # 隔离目录 + SOUL.md
    assert os.path.isdir(os.path.join(oc_state, "agents", oc_id))
    assert os.path.isdir(os.path.join(oc_state, "agents", oc_id, "agent"))
    soul_text = open(os.path.join(ws, "SOUL.md"), encoding="utf-8").read()
    assert "技术洁癖" in soul_text


async def test_openclaw_two_agents_isolated_and_send(tmp_path, monkeypatch):
    monkeypatch.delenv("OPENCLAW_BASE_URL", raising=False)
    calls = []
    ctx, events, replies = make_ctx(tmp_path)
    oc_state = str(tmp_path / "oc_state")

    async def runner(args, stdin_text, cwd):
        calls.append({"args": list(args), "stdin": stdin_text, "cwd": cwd})
        if args[:2] == ["openclaw", "agent"]:
            agent_id = args[args.index("--agent") + 1]
            return 0, _oc_json(f"回复-{agent_id}", f"sess-{agent_id}"), ""
        return 0, "{}", ""

    adapter = OpenClawAdapter(ctx, which=lambda _n: None, runner=runner, state_dir=oc_state, api_key="sk-test")
    p1 = await adapter.provision({"agent_id": "10000000-0000-4000-8000-000000000001", "name": "甲", "soul": "擅长甲"})
    p2 = await adapter.provision({"agent_id": "10000000-0000-4000-8000-000000000002", "name": "乙", "soul": "擅长乙"})
    id1, id2 = p1["config"]["openclaw_agent_id"], p2["config"]["openclaw_agent_id"]
    assert id1 != id2
    assert os.path.isdir(os.path.join(oc_state, "agents", id1))
    assert os.path.isdir(os.path.join(oc_state, "agents", id2))

    for pl, name in ((p1, "甲"), (p2, "乙")):
        pl["config"]["require_approval"] = False
        res = await adapter.send(pl, make_envelope("只回复两个字：收到", emp_id=pl["agent_id"], emp_name=name))
        assert res["dispatched"] is True
    assert replies[0]["content"] == f"回复-{id1}"
    assert replies[1]["content"] == f"回复-{id2}"
    assert replies[0]["meta"]["real"] is True
    block = replies[0]["meta"]["tool_blocks"][0]
    assert block["name"] == "openclaw agent"
    assert f"sess-{id1}" in block["target"]
    assert [e["event"] for e in events].count("thinking") == 2


async def test_openclaw_send_success_args_and_prompt(tmp_path, monkeypatch):
    monkeypatch.delenv("OPENCLAW_BASE_URL", raising=False)
    calls = []
    ctx, events, replies = make_ctx(tmp_path)
    adapter = OpenClawAdapter(
        ctx, which=lambda _n: None, runner=_fake_oc_runner(calls=calls),
        state_dir=str(tmp_path / "oc"), api_key="sk-test",
    )
    ws = str(tmp_path / "ws_oc")
    placement = await adapter.provision({"agent_id": "emp_oc", "name": "盖茨", "workspace": ws})
    placement["config"]["require_approval"] = False
    calls.clear()

    env = make_envelope("看一下技术方案", emp_id="emp_oc", emp_name="盖茨")
    env["to_employee"]["soul"] = "技术洁癖"
    result = await adapter.send(placement, env)

    assert result["dispatched"] is True
    assert result["reply_text"] == "收到"
    assert result["session_id"] == "oc-session-1"
    call = calls[0]
    args = call["args"]
    assert args[:4] == ["openclaw", "agent", "--local", "--agent"]
    assert args[4] == placement["config"]["openclaw_agent_id"]
    assert args[args.index("--message") + 1] == result["prompt"] if "prompt" in result else True
    prompt = args[args.index("--message") + 1]
    assert "看一下技术方案" in prompt and "技术洁癖" in prompt and "来自 你" in prompt
    assert "--json" in args
    assert call["cwd"] == ws
    reply = replies[0]
    assert reply["content"] == "收到"
    assert reply["sender_id"] == "emp_oc"
    assert reply["meta"]["real"] is True
    assert reply["meta"]["tool_blocks"][0]["name"] == "openclaw agent"
    assert "oc-session-1" in reply["meta"]["tool_blocks"][0]["target"]
    assert [e["event"] for e in events] == ["thinking", "agent_done"]


async def test_openclaw_empty_payloads_skips_reply(tmp_path, monkeypatch):
    """OpenClaw 返回空 payloads（如 agent 选择 NO_REPLY / 只做工具调用）时不要回传原始 JSON。"""
    monkeypatch.delenv("OPENCLAW_BASE_URL", raising=False)
    empty = json.dumps({
        "payloads": [],
        "meta": {
            "durationMs": 100,
            "agentMeta": {"sessionId": "oc-session-empty", "provider": "deepseek", "model": "deepseek-v4-flash"},
        },
    })
    ctx, events, replies = make_ctx(tmp_path)
    adapter = OpenClawAdapter(
        ctx, which=lambda _n: None, runner=_fake_oc_runner(output=empty),
        state_dir=str(tmp_path / "oc"), api_key="sk-test",
    )
    placement = await adapter.provision({"agent_id": "emp_oc", "name": "索菲娅", "workspace": str(tmp_path / "ws_oc")})
    placement["config"]["require_approval"] = False

    result = await adapter.send(placement, make_envelope("系统提示", emp_id="emp_oc", emp_name="索菲娅"))
    assert result["dispatched"] is True
    assert result["reply_text"] == ""
    assert result.get("empty_reply") is True
    assert replies == [], "空 payloads 不应把原始 CLI JSON 当成员工消息发到频道"
    assert [e["event"] for e in events] == ["thinking", "agent_done"]


async def test_openclaw_requires_approval_and_denied_skips_cli(tmp_path, monkeypatch):
    monkeypatch.delenv("OPENCLAW_BASE_URL", raising=False)
    calls = []
    ctx, events, replies = make_ctx(tmp_path)
    host = AdapterHost(ctx, adapters={
        "openclaw": OpenClawAdapter(
            ctx, which=lambda _n: None, runner=_fake_oc_runner(calls=calls),
            state_dir=str(tmp_path / "oc"), api_key="sk-test",
        ),
    })
    status, placement = await host.handle_post("/adapters/openclaw/provision", {
        "agent_id": "emp_oc", "name": "盖茨", "workspace": str(tmp_path / "ws_oc"),
    })
    assert status == 200
    calls.clear()

    send_task = asyncio.create_task(host.handle_post("/adapters/openclaw/send", {
        "placement": placement,
        "envelope": make_envelope("跑一下构建", emp_id="emp_oc", emp_name="盖茨"),
    }))
    assert await _wait_for(lambda: any(e["event"] == "approval_needed" for e in events))
    assert calls == []
    approval_id = next(e for e in events if e["event"] == "approval_needed")["payload"]["approval_id"]
    assert await ctx.approvals.resolve(approval_id, False, comment="先别跑") is True
    status, result = await asyncio.wait_for(send_task, 2)
    assert status == 200
    assert result["dispatched"] is False
    assert calls == []
    assert "拒绝" in replies[0]["content"]


async def test_openclaw_runner_error(tmp_path, monkeypatch):
    monkeypatch.delenv("OPENCLAW_BASE_URL", raising=False)

    async def bad_runner(args, stdin_text, cwd):
        if args[:2] == ["openclaw", "agent"]:
            raise OSError("openclaw not found")
        return 0, "{}", ""

    ctx, _, _ = make_ctx(tmp_path)
    adapter = OpenClawAdapter(ctx, runner=bad_runner, state_dir=str(tmp_path / "oc"), api_key="sk-test")
    placement = await adapter.provision({"agent_id": "emp_oc", "workspace": str(tmp_path / "ws")})
    placement["config"]["require_approval"] = False
    with pytest.raises(AdapterError):
        await adapter.send(placement, make_envelope("hi", emp_id="emp_oc"))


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
    placement["config"]["require_approval"] = False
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
    placement["config"]["require_approval"] = False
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
    placement["config"]["require_approval"] = False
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
    placement["config"]["require_approval"] = False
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


# ── 审批往返（v3.1）：审批代理 / Claude Code 需人类批准 ─────────────────────────

async def _wait_for(predicate, timeout=2.0):
    deadline = asyncio.get_running_loop().time() + timeout
    while asyncio.get_running_loop().time() < deadline:
        if predicate():
            return True
        await asyncio.sleep(0.01)
    return False


async def test_approval_broker_grant_emits_events(tmp_path):
    ctx, events, _ = make_ctx(tmp_path)

    task = asyncio.create_task(
        ctx.approvals.request(
            agent_id="emp_cc", agent_name="Claude Code", channel_id="ch1",
            tool_name="claude -p", action_description="改文件", risk_level="high",
            tool_params={"prompt": "hi"}, timeout_s=5,
        )
    )
    assert await _wait_for(lambda: any(e["event"] == "approval_needed" for e in events))
    needed = next(e for e in events if e["event"] == "approval_needed")
    approval_id = needed["payload"]["approval_id"]
    assert needed["payload"]["channel_id"] == "ch1"
    assert needed["payload"]["tool_name"] == "claude -p"
    assert needed["payload"]["risk_level"] == "high"
    assert needed["payload"]["tool_params"] == {"prompt": "hi"}

    assert await ctx.approvals.resolve(approval_id, True, comment="批准", actor="u1") is True
    assert await asyncio.wait_for(task, 1) is True
    granted = [e for e in events if e["event"] == "approval_granted"]
    assert len(granted) == 1
    assert granted[0]["payload"]["approval_id"] == approval_id
    assert granted[0]["payload"]["comment"] == "批准"
    # 幂等：再次处理同一 id 返回 False
    assert await ctx.approvals.resolve(approval_id, False) is False


async def test_approval_broker_deny_and_timeout(tmp_path):
    ctx, events, _ = make_ctx(tmp_path)

    task = asyncio.create_task(
        ctx.approvals.request(
            agent_id="emp_cc", agent_name="Claude Code", channel_id="ch1",
            tool_name="claude -p", action_description="改文件", timeout_s=5,
        )
    )
    assert await _wait_for(lambda: any(e["event"] == "approval_needed" for e in events))
    approval_id = next(e for e in events if e["event"] == "approval_needed")["payload"]["approval_id"]
    assert await ctx.approvals.resolve(approval_id, False, comment="不行") is True
    assert await asyncio.wait_for(task, 1) is False
    denied = [e for e in events if e["event"] == "approval_denied"]
    assert len(denied) == 1 and denied[0]["payload"]["approval_id"] == approval_id

    # 超时自动拒绝
    result = await ctx.approvals.request(
        agent_id="emp_cc", agent_name="Claude Code", channel_id="ch1",
        tool_name="claude -p", action_description="改文件", timeout_s=0.02,
    )
    assert result is False
    assert any(e["event"] == "approval_timeout" for e in events)


async def test_claude_code_requires_approval_by_default(tmp_path):
    calls = []

    async def fake_runner(args, prompt, cwd):
        calls.append(prompt)
        return 0, json.dumps({"result": "完成", "num_turns": 1, "is_error": False}), ""

    ctx, events, replies = make_ctx(tmp_path)
    host = AdapterHost(ctx, adapters={
        "claude_code": ClaudeCodeAdapter(ctx, runner=fake_runner, which=lambda _n: None),
    })
    status, placement = await host.handle_post("/adapters/claude_code/provision", {
        "agent_id": "emp_cc", "name": "Claude Code", "workspace": str(tmp_path / "ws"),
    })
    assert status == 200
    assert placement["config"]["require_approval"] is True

    env = make_envelope("改一下 README", emp_id="emp_cc", emp_name="Claude Code")
    send_task = asyncio.create_task(host.handle_post("/adapters/claude_code/send", {
        "placement": placement, "envelope": env,
    }))

    assert await _wait_for(lambda: any(e["event"] == "approval_needed" for e in events))
    assert calls == []  # 未批准前不执行 CLI
    approval_id = next(e for e in events if e["event"] == "approval_needed")["payload"]["approval_id"]

    status, data = await host.handle_post(f"/approvals/{approval_id}", {"approved": True, "comment": "可以"})
    assert status == 200 and data.get("resolved") is True

    status, result = await asyncio.wait_for(send_task, 2)
    assert status == 200 and result["dispatched"] is True
    assert len(calls) == 1
    assert replies[0]["content"] == "完成"
    assert any(e["event"] == "approval_granted" for e in events)


async def test_claude_code_approval_denied_skips_execution(tmp_path):
    calls = []

    async def fake_runner(args, prompt, cwd):
        calls.append(prompt)
        return 0, json.dumps({"result": "不应执行"}), ""

    ctx, events, replies = make_ctx(tmp_path)
    adapter = ClaudeCodeAdapter(ctx, runner=fake_runner, which=lambda _n: None)
    placement = await adapter.provision({"agent_id": "emp_cc", "workspace": str(tmp_path / "ws")})
    env = make_envelope("删除整个目录", emp_id="emp_cc", emp_name="Claude Code")

    send_task = asyncio.create_task(adapter.send(placement, env))
    assert await _wait_for(lambda: any(e["event"] == "approval_needed" for e in events))
    approval_id = next(e for e in events if e["event"] == "approval_needed")["payload"]["approval_id"]

    assert await ctx.approvals.resolve(approval_id, False, comment="太危险") is True
    result = await asyncio.wait_for(send_task, 2)
    assert result["dispatched"] is False
    assert result["approved"] is False
    assert calls == []
    assert len(replies) == 1
    assert "拒绝" in replies[0]["content"]
    assert any(e["event"] == "approval_denied" for e in events)


async def test_claude_code_can_disable_approval(tmp_path):
    async def fake_runner(args, prompt, cwd):
        return 0, json.dumps({"result": "直接完成", "num_turns": 1, "is_error": False}), ""

    ctx, events, _ = make_ctx(tmp_path)
    adapter = ClaudeCodeAdapter(ctx, runner=fake_runner, which=lambda _n: None)
    placement = await adapter.provision({"agent_id": "emp_cc", "workspace": str(tmp_path / "ws")})
    placement["config"]["require_approval"] = False

    result = await adapter.send(placement, make_envelope("hi", emp_id="emp_cc"))
    assert result["dispatched"] is True
    assert not any(e["event"].startswith("approval_") for e in events)


async def test_host_resolve_unknown_approval_returns_404(tmp_path):
    ctx, _, _ = make_ctx(tmp_path)
    host = AdapterHost(ctx, adapters={})
    status, data = await host.handle_post("/approvals/nope-123", {"approved": True})
    assert status == 404
    assert "approval" in data["error"]


async def test_local_dev_uses_soul_from_envelope_when_file_missing(tmp_path):
    seen = {}

    async def fake_llm(system_prompt, messages):
        seen["sys"] = system_prompt
        return "收到"

    ctx, _, _ = make_ctx(tmp_path)
    adapter = LocalDevAdapter(ctx, llm_fn=fake_llm)
    env = make_envelope("hi", emp_id="emp_x", emp_name="辛西亚")
    env["to_employee"]["soul"] = "铁腕但温柔的项目经理：先给结论"
    await adapter.send({"agent_id": "emp_x"}, env)
    assert "铁腕但温柔的项目经理" in seen["sys"]


# ── 员工间接力：完成回报派活人（@ 派活人）────────────────────────────────────

def test_requester_report_hint_only_for_agent_sender():
    human_env = make_envelope("hi")
    assert requester_report_hint(human_env) == ""
    assert requester_report_hint({**human_env, "from": {"type": "human", "id": "u1", "name": "郜老师"}}) == ""
    agent_env = {**human_env, "from": {"type": "agent", "id": "emp_sofia", "name": "索菲娅"}}
    hint = requester_report_hint(agent_env)
    assert "@索菲娅" in hint and "汇报" in hint


def test_adapters_prompt_includes_requester_hint(tmp_path):
    env = make_envelope("核对一下合计", emp_id="emp_data", emp_name="雅典娜")
    env["from"] = {"type": "agent", "id": "emp_sofia", "name": "索菲娅"}
    ws = str(tmp_path)
    for prompt in (
        OpenClawAdapter._build_prompt(env, ws),
        HermesAdapter._build_prompt(env, ws),
        ClaudeCodeAdapter._build_prompt(env),
        CodexAdapter._build_prompt(env, ws),
        DeepSeekHarnessAdapter._build_prompt(env, ws),
    ):
        assert "@索菲娅" in prompt
        assert "汇报" in prompt
        # 平台约定：结项时输出固定格式的【结项汇报】卡片
        assert "【结项汇报】" in prompt
        assert "产出位置" in prompt
        assert "待排版内容" in prompt
        # 协作约定：不要用脚本直连 ingest 重复派活
        assert "不要用脚本" in prompt


async def test_local_dev_prompt_includes_requester_hint(tmp_path):
    seen = {}

    async def fake_llm(system_prompt, messages):
        seen["sys"] = system_prompt
        return "收到"

    ctx, _, _ = make_ctx(tmp_path)
    adapter = LocalDevAdapter(ctx, llm_fn=fake_llm)
    env = make_envelope("交给你", emp_id="emp_x", emp_name="盖茨")
    env["from"] = {"type": "agent", "id": "emp_sofia", "name": "索菲娅"}
    await adapter.send({"agent_id": "emp_x"}, env)
    assert "@索菲娅" in seen["sys"]


# ── HermesAdapter（v3.1 联调）：本机 hermes CLI 真实员工（一员工一 profile）─────

def test_parse_hermes_cli_output():
    raw = "  ⚠ tirith security scanner enabled but not available — command scanning will use pattern matching only\r\n收到\n"
    out = parse_hermes_cli_output(raw, "\nsession_id: 20261224_164542_e122da\n")
    assert out["text"] == "收到"
    assert out["session_id"] == "20261224_164542_e122da"
    assert parse_hermes_cli_output("\x1b[32m完成\x1b[0m")["text"] == "完成"
    assert parse_hermes_cli_output("") == {"text": "", "session_id": ""}
    # Hermes CLI 的本地 diff 预览 / 工具进度行不应混进最终回复
    noisy = (
        "  ┊ review diff\n"
        "a//Users/x/SKILL.md → b//Users/x/SKILL.md\n"
        "@@ -1,2 +1,2 @@\n"
        "-旧内容\n"
        "+新内容\n"
        " 上下文行\n"
        "实际回复第一行\n"
        "  ┊ 💻 $ ls\n"
        "实际回复第二行\n"
    )
    assert parse_hermes_cli_output(noisy)["text"] == "实际回复第一行\n实际回复第二行"


def test_hermes_registered():
    assert "hermes" in ADAPTER_REGISTRY
    assert get_adapter_class("hermes") is HermesAdapter


def _fake_profile_runner(calls: list | None = None):
    async def run(args, prompt, cwd):
        if calls is not None:
            calls.append(args)
        return 0, "profile created", ""
    return run


async def test_hermes_unavailable(tmp_path):
    ctx, _, _ = make_ctx(tmp_path)
    adapter = HermesAdapter(ctx, which=lambda _n: None, hermes_home=str(tmp_path / "hh"))
    assert await adapter.health_check() is False
    with pytest.raises(AdapterUnavailableError):
        await adapter.provision({"agent_id": "emp_h", "name": "赫尔墨斯", "workspace": str(tmp_path / "ws_h")})


async def test_hermes_provision_creates_isolated_profile(tmp_path):
    profile_calls = []
    hh = str(tmp_path / "hermes_home")
    ctx, _, _ = make_ctx(tmp_path)
    adapter = HermesAdapter(
        ctx, which=lambda _n: None, hermes_home=hh,
        runner=_fake_profile_runner(), profile_runner=_fake_profile_runner(profile_calls),
    )
    ws = str(tmp_path / "ws_hermes")
    placement = await adapter.provision({
        "agent_id": "emp-h-001", "name": "赫尔墨斯", "workspace": ws,
        "soul": "专家型设计师：先给结论再给理由",
    })
    assert placement["endpoint"] == "cli://local/hermes"
    assert placement["platform"] == "hermes"
    profile = placement["config"]["profile"]
    assert profile == "emp0001"[:0] + "v3" + "emph001"
    assert placement["config"]["require_approval"] is True
    assert len(profile_calls) == 1
    assert profile_calls[0][:3] == ["hermes", "profile", "create"]
    assert profile in profile_calls[0]
    assert "--clone" in profile_calls[0]
    # profile 目录与 SOUL.md 写入真实 profile 目录
    profile_dir = os.path.join(hh, "profiles", profile)
    assert os.path.isdir(profile_dir)
    soul_text = open(os.path.join(profile_dir, "SOUL.md"), encoding="utf-8").read()
    assert "专家型设计师" in soul_text
    # workspace 角色文档仍写出
    assert os.path.isfile(os.path.join(ws, "SOUL.md"))


async def test_hermes_two_employees_have_isolated_profiles(tmp_path):
    profile_calls = []
    hh = str(tmp_path / "hermes_home")
    ctx, events, replies = make_ctx(tmp_path)
    send_args = []

    async def fake_runner(args, prompt, cwd):
        send_args.append(args)
        return 0, f"回复-{args[args.index('--profile') + 1]}", "\nsession_id: s-1\n"

    adapter = HermesAdapter(
        ctx, which=lambda _n: None, hermes_home=hh, runner=fake_runner,
        profile_runner=_fake_profile_runner(profile_calls),
    )
    p1 = await adapter.provision({"agent_id": "10000000-0000-4000-8000-000000000001", "name": "甲", "soul": "擅长甲的领域"})
    p2 = await adapter.provision({"agent_id": "10000000-0000-4000-8000-000000000002", "name": "乙", "soul": "擅长乙的领域"})
    assert p1["config"]["profile"] != p2["config"]["profile"]
    assert len(profile_calls) == 2
    d1 = os.path.join(hh, "profiles", p1["config"]["profile"])
    d2 = os.path.join(hh, "profiles", p2["config"]["profile"])
    assert os.path.isdir(d1) and os.path.isdir(d2) and d1 != d2
    assert "擅长甲的领域" in open(os.path.join(d1, "SOUL.md"), encoding="utf-8").read()
    assert "擅长乙的领域" in open(os.path.join(d2, "SOUL.md"), encoding="utf-8").read()
    assert "擅长甲的领域" not in open(os.path.join(d2, "SOUL.md"), encoding="utf-8").read()

    for pl, name in ((p1, "甲"), (p2, "乙")):
        pl["config"]["require_approval"] = False
        await adapter.send(pl, make_envelope("hi", emp_id=pl["agent_id"], emp_name=name))
    assert send_args[0][send_args[0].index("--profile") + 1] == p1["config"]["profile"]
    assert send_args[1][send_args[1].index("--profile") + 1] == p2["config"]["profile"]
    assert replies[0]["content"] == f"回复-{p1['config']['profile']}"
    assert replies[1]["content"] == f"回复-{p2['config']['profile']}"


async def test_hermes_provision_idempotent_when_profile_exists(tmp_path):
    profile_calls = []
    hh = str(tmp_path / "hermes_home")
    ctx, _, _ = make_ctx(tmp_path)
    adapter = HermesAdapter(
        ctx, which=lambda _n: None, hermes_home=hh,
        runner=_fake_profile_runner(), profile_runner=_fake_profile_runner(profile_calls),
    )
    spec = {"agent_id": "emp_h", "name": "赫尔墨斯", "soul": "设定一"}
    p1 = await adapter.provision(spec)
    p2 = await adapter.provision(dict(spec, soul="设定二"))
    assert len(profile_calls) == 1, "profile 已存在时不重复创建"
    assert p1["config"]["profile"] == p2["config"]["profile"]
    soul_text = open(os.path.join(hh, "profiles", p1["config"]["profile"], "SOUL.md"), encoding="utf-8").read()
    assert "设定二" in soul_text


async def test_hermes_provision_profile_create_failure(tmp_path):
    async def bad_profile(args, prompt, cwd):
        return 1, "", "profile create failed"

    ctx, _, _ = make_ctx(tmp_path)
    adapter = HermesAdapter(
        ctx, which=lambda _n: None, hermes_home=str(tmp_path / "hh"),
        runner=_fake_profile_runner(), profile_runner=bad_profile,
    )
    with pytest.raises(AdapterError) as exc:
        await adapter.provision({"agent_id": "emp_h", "name": "X"})
    assert "profile" in str(exc.value).lower()


async def test_hermes_provision_and_send_success(tmp_path):
    captured = {}

    async def fake_runner(args, prompt, cwd):
        captured["args"] = args
        captured["prompt"] = prompt
        captured["cwd"] = cwd
        return 0, (
            "  ⚠ tirith security scanner enabled but not available — command scanning will use pattern matching only\r\n"
            "收到，视觉规范已完成。\n"
        ), "\nsession_id: 20261224_170000_abc123\n"

    ctx, events, replies = make_ctx(tmp_path)
    adapter = HermesAdapter(
        ctx, which=lambda _n: None, runner=fake_runner,
        profile_runner=_fake_profile_runner(), hermes_home=str(tmp_path / "hh"),
    )
    assert await adapter.health_check() is True  # 注入 runner 即视为可用
    ws = str(tmp_path / "ws_hermes")
    placement = await adapter.provision({"agent_id": "emp_h", "name": "赫尔墨斯", "workspace": ws})
    placement["config"]["require_approval"] = False
    profile = placement["config"]["profile"]

    env = make_envelope("写一版视觉规范", emp_id="emp_h", emp_name="赫尔墨斯")
    env["to_employee"]["soul"] = "专家型设计师：先给结论再给理由"
    result = await adapter.send(placement, env)

    assert result["dispatched"] is True
    assert result["session_id"] == "20261224_170000_abc123"
    args = captured["args"]
    assert args[:2] == ["hermes", "--profile"]
    assert args[2] == profile
    assert args[3:5] == ["chat", "-q"]
    assert args[args.index("-q") + 1] == captured["prompt"]
    assert "-Q" in args
    assert args[args.index("--max-turns") + 1] == "4"
    assert "专家型设计师" in captured["prompt"]
    assert "写一版视觉规范" in captured["prompt"]
    assert "来自 你" in captured["prompt"]
    assert captured["cwd"] == ws
    reply = replies[0]
    assert reply["content"] == "收到，视觉规范已完成。"
    assert reply["sender_id"] == "emp_h"
    assert reply["meta"]["real"] is True
    block = reply["meta"]["tool_blocks"][0]
    assert block["name"] == "hermes chat"
    assert "20261224_170000_abc123" in block["target"]
    assert [e["event"] for e in events] == ["thinking", "agent_done"]


async def test_hermes_requires_approval_and_denied_skips_cli(tmp_path):
    calls = []

    async def fake_runner(args, prompt, cwd):
        calls.append(args)
        return 0, "不应执行", ""

    ctx, events, replies = make_ctx(tmp_path)
    host = AdapterHost(ctx, adapters={
        "hermes": HermesAdapter(
            ctx, which=lambda _n: None, runner=fake_runner,
            profile_runner=_fake_profile_runner(), hermes_home=str(tmp_path / "hh"),
        ),
    })
    status, placement = await host.handle_post("/adapters/hermes/provision", {
        "agent_id": "emp_h", "name": "赫尔墨斯", "workspace": str(tmp_path / "ws_h"),
    })
    assert status == 200

    send_task = asyncio.create_task(host.handle_post("/adapters/hermes/send", {
        "placement": placement,
        "envelope": make_envelope("跑一下测试", emp_id="emp_h", emp_name="赫尔墨斯"),
    }))
    assert await _wait_for(lambda: any(e["event"] == "approval_needed" for e in events))
    assert calls == []
    approval_id = next(e for e in events if e["event"] == "approval_needed")["payload"]["approval_id"]
    assert await ctx.approvals.resolve(approval_id, False, comment="先别跑") is True

    status, result = await asyncio.wait_for(send_task, 2)
    assert status == 200
    assert result["dispatched"] is False
    assert calls == []
    assert "拒绝" in replies[0]["content"]


async def test_hermes_runner_error(tmp_path):
    async def bad_runner(args, prompt, cwd):
        raise OSError("hermes not found")

    ctx, _, _ = make_ctx(tmp_path)
    adapter = HermesAdapter(
        ctx, runner=bad_runner, profile_runner=_fake_profile_runner(),
        hermes_home=str(tmp_path / "hh"),
    )
    placement = await adapter.provision({"agent_id": "emp_h", "workspace": str(tmp_path / "ws")})
    placement["config"]["require_approval"] = False
    with pytest.raises(AdapterError):
        await adapter.send(placement, make_envelope("hi", emp_id="emp_h"))


async def test_host_list_approvals_reflects_pending(tmp_path):
    ctx, events, _ = make_ctx(tmp_path)
    host = AdapterHost(ctx, adapters={})
    assert await host.list_approvals() == []

    task = asyncio.create_task(ctx.approvals.request(
        agent_id="emp_cc", agent_name="Claude Code", channel_id="ch1",
        tool_name="claude -p", action_description="改 README",
        risk_level="high", tool_params={"prompt": "hi"}, timeout_s=5,
    ))
    assert await _wait_for(lambda: any(e["event"] == "approval_needed" for e in events))
    needed = next(e for e in events if e["event"] == "approval_needed")["payload"]
    assert needed.get("created_at", 0) > 0
    assert needed.get("expires_at", 0) > needed["created_at"]

    pending = await host.list_approvals()
    assert len(pending) == 1
    item = pending[0]
    assert item["approval_id"] == needed["approval_id"]
    assert item["channel_id"] == "ch1"
    assert item["agent_name"] == "Claude Code"
    assert item["tool_name"] == "claude -p"
    assert item["tool_params"] == {"prompt": "hi"}
    assert item["timeout_seconds"] == 5

    await ctx.approvals.resolve(item["approval_id"], True)
    await asyncio.wait_for(task, 1)
    assert await host.list_approvals() == []


async def test_host_ops_restart_reloads_adapters(tmp_path):
    ctx, _, _ = make_ctx(tmp_path)
    host = AdapterHost(ctx, adapters={})
    status, data = await host.handle_post("/ops/restart", {})
    assert status == 200
    assert data["ok"] is True
    names = {a["name"] for a in data["adapters"]}
    assert {"local_dev", "claude_code", "hermes"} <= names
    # 重载后仍可正常列出
    assert {a["name"] for a in await host.list_adapters()} == names


# ── CodexAdapter（v3.1）：本机 codex CLI 真实执行工人 ──────────────────────────

def test_parse_codex_exec_output():
    stdout = "\n".join([
        json.dumps({"type": "thread.started", "thread_id": "th-1"}),
        json.dumps({"type": "turn.started"}),
        json.dumps({"type": "item.completed", "item": {"id": "i1", "type": "reasoning", "text": "think"}}),
        json.dumps({"type": "item.completed", "item": {"id": "i2", "type": "agent_message", "text": "收到"}}),
        json.dumps({"type": "turn.completed", "usage": {"input_tokens": 10, "output_tokens": 2}}),
    ])
    out = parse_codex_exec_output(stdout)
    assert out["text"] == "收到"
    assert out["thread_id"] == "th-1"
    assert out["usage"]["output_tokens"] == 2
    # --output-last-message 文件内容优先
    out2 = parse_codex_exec_output(stdout, output_last_message="文件里的最终消息")
    assert out2["text"] == "文件里的最终消息"
    assert parse_codex_exec_output("") == {"text": "", "thread_id": "", "usage": {}}


def test_codex_registered():
    assert "codex" in ADAPTER_REGISTRY
    assert get_adapter_class("codex") is CodexAdapter


async def test_codex_unavailable(tmp_path):
    ctx, _, _ = make_ctx(tmp_path)
    adapter = CodexAdapter(ctx, which=lambda _n: None)
    assert await adapter.health_check() is False
    with pytest.raises(AdapterUnavailableError):
        await adapter.provision({"agent_id": "emp_c", "name": "代码工人"})


async def test_codex_provision_and_send_success(tmp_path):
    captured = {}

    async def fake_runner(args, stdin_text, cwd):
        captured["args"] = list(args)
        captured["stdin"] = stdin_text
        captured["cwd"] = cwd
        # 模拟 --output-last-message 写文件
        path = args[args.index("--output-last-message") + 1]
        with open(path, "w", encoding="utf-8") as f:
            f.write("收到，修复完成。")
        return 0, json.dumps({"type": "thread.started", "thread_id": "th-abc"}) + "\n" + json.dumps({"type": "turn.completed"}), ""

    ctx, events, replies = make_ctx(tmp_path)
    adapter = CodexAdapter(ctx, which=lambda _n: None, runner=fake_runner)
    assert await adapter.health_check() is True
    ws = str(tmp_path / "ws_codex")
    placement = await adapter.provision({
        "agent_id": "emp_c", "name": "代码工人", "workspace": ws, "soul": "严谨的工程师",
    })
    assert placement["endpoint"] == "cli://local/codex"
    assert placement["config"]["require_approval"] is True
    assert placement["config"]["sandbox"] == "workspace-write"
    assert os.path.isfile(os.path.join(ws, "SOUL.md"))
    placement["config"]["require_approval"] = False

    env = make_envelope("修一下 README", emp_id="emp_c", emp_name="代码工人")
    env["to_employee"]["soul"] = "严谨的工程师"
    result = await adapter.send(placement, env)

    assert result["dispatched"] is True
    assert result["reply_text"] == "收到，修复完成。"
    assert result["thread_id"] == "th-abc"
    args = captured["args"]
    assert args[:3] == ["codex", "exec", "--json"]
    assert "--skip-git-repo-check" in args
    assert args[args.index("--sandbox") + 1] == "workspace-write"
    assert "--output-last-message" in args
    assert args[args.index("-C") + 1] == ws
    assert args[-1] == "-"
    assert "修一下 README" in captured["stdin"]
    assert "严谨的工程师" in captured["stdin"]
    assert "来自 你" in captured["stdin"]
    assert captured["cwd"] == ws
    reply = replies[0]
    assert reply["content"] == "收到，修复完成。"
    assert reply["meta"]["real"] is True
    assert reply["meta"]["tool_blocks"][0]["name"] == "codex exec"
    assert "th-abc" in reply["meta"]["tool_blocks"][0]["target"]
    assert [e["event"] for e in events] == ["thinking", "agent_done"]


async def test_codex_requires_approval_and_denied_skips_cli(tmp_path):
    calls = []

    async def fake_runner(args, stdin_text, cwd):
        calls.append(args)
        return 0, "", ""

    ctx, events, replies = make_ctx(tmp_path)
    host = AdapterHost(ctx, adapters={
        "codex": CodexAdapter(ctx, which=lambda _n: None, runner=fake_runner),
    })
    status, placement = await host.handle_post("/adapters/codex/provision", {
        "agent_id": "emp_c", "name": "代码工人", "workspace": str(tmp_path / "ws_c"),
    })
    assert status == 200
    send_task = asyncio.create_task(host.handle_post("/adapters/codex/send", {
        "placement": placement,
        "envelope": make_envelope("改文件", emp_id="emp_c", emp_name="代码工人"),
    }))
    assert await _wait_for(lambda: any(e["event"] == "approval_needed" for e in events))
    assert calls == []
    approval_id = next(e for e in events if e["event"] == "approval_needed")["payload"]["approval_id"]
    assert await ctx.approvals.resolve(approval_id, False, comment="不批") is True
    status, result = await asyncio.wait_for(send_task, 2)
    assert status == 200 and result["dispatched"] is False
    assert calls == []
    assert "拒绝" in replies[0]["content"]


async def test_codex_runner_error(tmp_path):
    async def bad_runner(args, stdin_text, cwd):
        raise OSError("codex not found")

    ctx, _, _ = make_ctx(tmp_path)
    adapter = CodexAdapter(ctx, runner=bad_runner)
    placement = await adapter.provision({"agent_id": "emp_c", "workspace": str(tmp_path / "ws")})
    placement["config"]["require_approval"] = False
    with pytest.raises(AdapterError):
        await adapter.send(placement, make_envelope("hi", emp_id="emp_c"))


class _FakeApprovalStore:
    def __init__(self):
        self.saved = []
        self.resolved = []
        self.expired = []

    async def save_pending(self, record):
        self.saved.append(record)

    async def resolve(self, approval_id, status, comment="", actor=""):
        self.resolved.append((approval_id, status, comment, actor))

    async def expire_pending(self, reason=""):
        self.expired.append(reason)
        return 0


async def test_approval_broker_persists_save_resolve_timeout(tmp_path):
    ctx, events, _ = make_ctx(tmp_path)
    store = _FakeApprovalStore()
    ctx.approval_store = store

    task = asyncio.create_task(ctx.approvals.request(
        agent_id="emp_cc", agent_name="Claude Code", channel_id="ch1",
        tool_name="claude -p", action_description="改 README",
        risk_level="high", tool_params={"prompt": "hi"}, timeout_s=5,
    ))
    assert await _wait_for(lambda: any(e["event"] == "approval_needed" for e in events))
    assert len(store.saved) == 1
    rec = store.saved[0]
    assert rec["id"] == next(e for e in events if e["event"] == "approval_needed")["payload"]["approval_id"]
    assert rec["channel_id"] == "ch1" and rec["tool_name"] == "claude -p"
    assert rec["tool_params"] == {"prompt": "hi"}

    await ctx.approvals.resolve(rec["id"], True, comment="可以", actor="u1")
    await asyncio.wait_for(task, 1)
    assert store.resolved[-1] == (rec["id"], "approved", "可以", "u1")

    # 超时也写回 DB
    res = await ctx.approvals.request(
        agent_id="emp_cc", agent_name="Claude Code", channel_id="ch1",
        tool_name="claude -p", action_description="x", timeout_s=0.02,
    )
    assert res is False
    assert store.resolved[-1][1] == "timeout"

    # host 启动时把遗留 pending 标记失效
    host = AdapterHost(ctx, adapters={})
    await host.expire_stale_approvals()
    assert len(store.expired) == 1


async def test_local_dev_uses_envelope_documents(tmp_path):
    seen = {}

    async def fake_llm(system_prompt, messages):
        seen["sys"] = system_prompt
        return "按 PRD 执行"

    ctx, _, _ = make_ctx(tmp_path)
    adapter = LocalDevAdapter(ctx, llm_fn=fake_llm)
    env = make_envelope("按文档做", emp_id="emp_x", emp_name="辛西亚")
    env["context"]["documents"] = [{"name": "PRD.md", "content": "核心需求是绘本相册"}]
    await adapter.send({"agent_id": "emp_x"}, env)
    assert "PRD.md" in seen["sys"]
    assert "核心需求是绘本相册" in seen["sys"]


def test_review_material_prompt_and_auto_approve():
    from adapters.base import format_review_for_prompt, review_auto_approve

    env = make_envelope("评审任务")
    env["context"]["review"] = {
        "kind": "review", "document_name": "方案.md", "version": 2,
        "round": 2, "max_rounds": 2, "document_content": "完整文档正文" * 10,
        "previous_review": "VERDICT: REVISE\n必改：加预算", "auto_approve": True,
    }
    block = format_review_for_prompt(env)
    assert "方案.md" in block and "v2" in block and "第 2/2 轮" in block
    assert "完整文档正文" in block
    assert "加预算" in block
    assert review_auto_approve(env) is True
    assert review_auto_approve(make_envelope("普通任务")) is False


async def test_local_dev_includes_review_material_in_system_prompt(tmp_path):
    seen = {}

    async def fake_llm(system_prompt, messages):
        seen["sys"] = system_prompt
        return "VERDICT: PASS\n## 一票结论\n通过\n## 必改项\n无"

    ctx, _, _ = make_ctx(tmp_path)
    adapter = LocalDevAdapter(ctx, llm_fn=fake_llm)
    env = make_envelope("评审任务", emp_id="emp_r", emp_name="评审官")
    env["context"]["review"] = {
        "kind": "review", "document_name": "方案.md", "version": 1,
        "round": 1, "max_rounds": 2, "document_content": "文档全文内容XYZ",
        "auto_approve": True,
    }
    await adapter.send({"agent_id": "emp_r"}, env)
    assert "评审工作流材料" in seen["sys"]
    assert "文档全文内容XYZ" in seen["sys"]


# ── DeepSeek Harness（DSH，v3.1）：`dsh --profile headless --json` 输出解析 ─────

def test_parse_dsh_headless_output():
    assert DEFAULT_DSH_BIN == "/Applications/DeepSeek Harness.app/Contents/Resources/runtime/cli/bin/dsh"
    assert DEFAULT_PROFILE == "headless"
    assert DEFAULT_PERMISSION_MODE == "workspace-write"
    assert DEFAULT_TIMEOUT_S == 1800.0
    assert "dsh" in UNAVAILABLE_MSG

    session_id = "session-dd5f9086-588d-45f5-bfd2-ed2c55612bef"
    stdout = "\n".join([
        json.dumps({"type": "session", "sessionId": session_id}),
        json.dumps({"type": "status", "phase": "run_start"}),
        json.dumps({"type": "status", "phase": "step_start", "step": 1}),
        json.dumps({"type": "thinking", "text": "用户要求只回复两个字：收到"}),
        json.dumps({"type": "text", "text": "收到"}),
        json.dumps({"type": "status", "phase": "step_end", "step": 1,
                    "usage": {"inputTokens": 6000, "outputTokens": 112, "totalTokens": 6112}}),
        json.dumps({"type": "status", "phase": "run_end"}),
        json.dumps({"type": "final", "sessionId": session_id,
                    "reason": {"kind": "completed"}, "text": "收到"}),
    ])
    out = parse_dsh_headless_output(stdout)
    assert out["text"] == "收到"
    assert out["session_id"] == session_id
    assert out["usage"]["totalTokens"] == 6112
    assert out["reason"] == "completed"

    # 无 final：拼接 text 片段，session 来自 session 行
    no_final = "\n".join([
        json.dumps({"type": "session", "sessionId": "session-abc"}),
        json.dumps({"type": "text", "text": "第一段"}),
        json.dumps({"type": "text", "text": "第二段"}),
    ])
    out2 = parse_dsh_headless_output(no_final)
    assert out2["text"] == "第一段\n第二段"
    assert out2["session_id"] == "session-abc"
    assert out2["reason"] == ""

    # final.text 为空时回退到收集的 text 片段
    empty_final = "\n".join([
        json.dumps({"type": "text", "text": "拼接内容"}),
        json.dumps({"type": "final", "sessionId": "session-x",
                    "reason": {"kind": "completed"}, "text": ""}),
    ])
    out3 = parse_dsh_headless_output(empty_final)
    assert out3["text"] == "拼接内容"
    assert out3["session_id"] == "session-x"

    # 非 JSON / ANSI 行忽略
    noisy = "\x1b[32m[info]\x1b[0m booting\n" + json.dumps({"type": "text", "text": "完成"})
    assert parse_dsh_headless_output(noisy)["text"] == "完成"
    ansi_json = "\x1b[32m" + json.dumps({"type": "text", "text": "彩色"}) + "\x1b[0m\n"
    assert parse_dsh_headless_output(ansi_json)["text"] == "彩色"

    assert parse_dsh_headless_output("not json\n") == {
        "text": "", "session_id": "", "usage": {}, "reason": "",
    }


# ── DeepSeekHarnessAdapter（DSH）：本机 dsh CLI 真实执行工人 ────────────────────

def _dsh_ndjson(text="收到，任务完成。", session="session-dd5f9086"):
    return "\n".join([
        json.dumps({"type": "session", "sessionId": session}),
        json.dumps({"type": "thinking", "text": "思考中"}),
        json.dumps({"type": "text", "text": text}),
        json.dumps({"type": "final", "sessionId": session,
                    "reason": {"kind": "completed"}, "text": text}),
    ])


def _fake_dsh_runner(calls=None, *, output=None, rc=0, stderr="", exc=None):
    async def run(args, stdin_text, cwd):
        if calls is not None:
            calls.append({"args": list(args), "stdin": stdin_text, "cwd": cwd})
        if exc is not None:
            raise exc
        return rc, output if output is not None else _dsh_ndjson(), stderr
    return run


def test_deepseek_harness_registered():
    assert "deepseek_harness" in ADAPTER_REGISTRY
    assert get_adapter_class("deepseek_harness") is DeepSeekHarnessAdapter


def test_dsh_resolve_bin_precedence(tmp_path, monkeypatch):
    import adapters.deepseek_harness as dsh_mod

    monkeypatch.delenv("DSH_BIN", raising=False)
    ctx, _, _ = make_ctx(tmp_path)
    bin_env = tmp_path / "dsh-env"
    bin_cfg = tmp_path / "dsh-cfg"
    bin_which = tmp_path / "dsh-which"
    for p in (bin_env, bin_cfg, bin_which):
        p.write_text("#!/bin/sh\n", encoding="utf-8")
        p.chmod(0o755)

    # env DSH_BIN 优先于 dsh_bin 与 which
    monkeypatch.setenv("DSH_BIN", str(bin_env))
    adapter = DeepSeekHarnessAdapter(
        ctx, which=lambda _n: str(bin_which), dsh_bin=str(bin_cfg),
    )
    assert adapter.resolve_dsh_bin() == str(bin_env)
    assert adapter.is_available() is True

    # 其次显式 dsh_bin，优先于 which
    monkeypatch.delenv("DSH_BIN", raising=False)
    assert adapter.resolve_dsh_bin() == str(bin_cfg)

    # 显式 dsh_bin 不存在 → 不可用（不回退 which / 默认 app 路径）
    missing = DeepSeekHarnessAdapter(ctx, which=lambda _n: None, dsh_bin="/nonexistent")
    assert missing.resolve_dsh_bin() == ""
    assert missing.is_available() is False

    # 未显式指定 → which("dsh")
    monkeypatch.setattr(dsh_mod, "DEFAULT_DSH_BIN", "/nonexistent/default")
    via_which = DeepSeekHarnessAdapter(
        ctx, which=lambda name: str(bin_which) if name == "dsh" else None,
    )
    assert via_which.resolve_dsh_bin() == str(bin_which)

    # 最后回退默认 app 路径（存在才返回）
    monkeypatch.setattr(dsh_mod, "DEFAULT_DSH_BIN", str(bin_env))
    default_only = DeepSeekHarnessAdapter(ctx, which=lambda _n: None)
    assert default_only.resolve_dsh_bin() == str(bin_env)
    assert default_only.is_available() is True

    # 注入 runner 即视为可用
    injected = DeepSeekHarnessAdapter(
        ctx, which=lambda _n: None, dsh_bin="/nonexistent", runner=_fake_dsh_runner(),
    )
    assert injected.is_available() is True


async def test_dsh_non_executable_bin_unavailable(tmp_path, monkeypatch):
    import adapters.deepseek_harness as dsh_mod

    monkeypatch.delenv("DSH_BIN", raising=False)
    bad = tmp_path / "dsh-noexec"
    bad.write_text("#!/bin/sh\n", encoding="utf-8")
    bad.chmod(0o644)
    assert not os.access(str(bad), os.X_OK)

    ctx, events, _ = make_ctx(tmp_path)
    adapter = DeepSeekHarnessAdapter(ctx, which=lambda _n: None, dsh_bin=str(bad))
    assert adapter.resolve_dsh_bin() == ""
    assert adapter.is_available() is False
    with pytest.raises(AdapterUnavailableError):
        await adapter.provision({"agent_id": "emp_dsh", "name": "深觅"})
    with pytest.raises(AdapterUnavailableError):
        await adapter.send({"agent_id": "emp_dsh"}, make_envelope("hi", emp_id="emp_dsh"))
    assert events == []

    # 默认 app 路径存在但不可执行 → 同样不可用
    monkeypatch.setattr(dsh_mod, "DEFAULT_DSH_BIN", str(bad))
    default_only = DeepSeekHarnessAdapter(ctx, which=lambda _n: None)
    assert default_only.resolve_dsh_bin() == ""
    assert default_only.is_available() is False

    # 即使绕过预检，_default_run 的 PermissionError 也映射为 AdapterUnavailableError
    with pytest.raises(AdapterUnavailableError):
        await adapter._default_run([str(bad)], "", str(tmp_path))


async def test_dsh_provision_reads_nested_placement_config(tmp_path):
    ctx, _, _ = make_ctx(tmp_path)
    adapter = DeepSeekHarnessAdapter(ctx, which=lambda _n: None, runner=_fake_dsh_runner())

    placement = await adapter.provision({
        "agent_id": "emp_dsh",
        "name": "深觅",
        "config": {
            "require_approval": False,
            "permission_mode": "read-only",
            "dsh_profile": "custom",
            "timeout_s": 120,
        },
    })
    cfg = placement["config"]
    assert cfg["dsh_profile"] == "custom"
    assert cfg["permission_mode"] == "read-only"
    assert cfg["require_approval"] is False
    assert cfg["timeout_s"] == 120

    # 顶层 spec 优先于嵌套 placement.config
    placement2 = await adapter.provision({
        "agent_id": "emp_dsh2",
        "name": "深觅二号",
        "dsh_profile": "top",
        "permission_mode": "workspace-write",
        "require_approval": True,
        "config": {
            "dsh_profile": "nested",
            "permission_mode": "read-only",
            "require_approval": False,
            "timeout_s": 60,
        },
    })
    cfg2 = placement2["config"]
    assert cfg2["dsh_profile"] == "top"
    assert cfg2["permission_mode"] == "workspace-write"
    assert cfg2["require_approval"] is True
    assert cfg2["timeout_s"] == 60


async def test_dsh_provision_writes_docs_and_config(tmp_path):
    ctx, _, _ = make_ctx(tmp_path)
    adapter = DeepSeekHarnessAdapter(ctx, which=lambda _n: None, runner=_fake_dsh_runner())

    placement = await adapter.provision({
        "agent_id": "emp_dsh",
        "name": "深觅",
        "role": "研究助理",
        "soul": "先给证据再给结论",
        "role_docs": ["角色设定.md"],
    })
    assert placement["agent_id"] == "emp_dsh"
    assert placement["platform"] == "deepseek_harness"
    assert placement["endpoint"] == "cli://local/deepseek-harness"
    assert placement["channels"] == ["内部 IM"]
    assert placement["status"] == "active"
    ws = placement["workspace"]
    assert ws == os.path.join(ctx.data_dir, "deepseek_harness", "emp_dsh", "workspace")
    cfg = placement["config"]
    assert cfg["dsh_profile"] == "headless"
    assert cfg["permission_mode"] == "workspace-write"
    assert cfg["require_approval"] is True
    assert cfg["docs"] == ["SOUL.md", "角色设定.md"]
    assert os.path.isfile(os.path.join(ws, "SOUL.md"))
    with open(os.path.join(ws, "SOUL.md"), encoding="utf-8") as f:
        soul_md = f.read()
    assert "深觅" in soul_md and "先给证据再给结论" in soul_md
    assert os.path.isfile(os.path.join(ws, "角色设定.md"))

    # 显式配置覆盖默认值
    ws2 = str(tmp_path / "ws_dsh2")
    placement2 = await adapter.provision({
        "agent_id": "emp_dsh2", "name": "深觅二号", "workspace": ws2,
        "dsh_profile": "research", "permission_mode": "read-only",
        "require_approval": False,
    })
    assert placement2["workspace"] == ws2
    assert placement2["config"]["dsh_profile"] == "research"
    assert placement2["config"]["permission_mode"] == "read-only"
    assert placement2["config"]["require_approval"] is False

    with pytest.raises(AdapterError):
        await adapter.provision({"name": "无 id"})


async def test_dsh_send_success_args_and_prompt(tmp_path):
    calls = []
    ctx, events, replies = make_ctx(tmp_path)
    adapter = DeepSeekHarnessAdapter(
        ctx, which=lambda _n: None, runner=_fake_dsh_runner(calls=calls), dsh_bin="dsh",
    )
    ws = str(tmp_path / "ws_dsh")
    placement = await adapter.provision({
        "agent_id": "emp_dsh", "name": "深觅", "workspace": ws,
        "soul": "严谨的研究助理",
    })
    placement["config"]["require_approval"] = False
    calls.clear()

    env = make_envelope("整理一下本周进展", emp_id="emp_dsh", emp_name="深觅")
    env["to_employee"]["soul"] = "严谨的研究助理"
    result = await adapter.send(placement, env)

    assert result["dispatched"] is True
    assert result["reply_text"] == "收到，任务完成。"
    assert result["session_id"] == "session-dd5f9086"
    assert result["duration_s"] >= 0
    assert len(calls) == 1
    call = calls[0]
    args = call["args"]
    prompt = args[-1]
    assert args == [
        "dsh", "--profile", "headless", "--json",
        "--permission-mode", "workspace-write",
        "--approval-policy", "never",
        prompt,
    ]
    assert call["stdin"] == ""
    assert call["cwd"] == ws
    assert "整理一下本周进展" in prompt
    assert "严谨的研究助理" in prompt
    assert "来自 你" in prompt
    assert "[你] 早上好" in prompt  # 最近对话
    reply = replies[0]
    assert reply["content"] == "收到，任务完成。"
    assert reply["sender_id"] == "emp_dsh"
    assert reply["sender_name"] == "深觅"
    assert reply["channel_id"] == "g_album"
    assert reply["meta"]["real"] is True
    block = reply["meta"]["tool_blocks"][0]
    assert block["type"] == "tool"
    assert block["name"] == "dsh headless"
    assert block["target"] == "session session-dd5f9086"
    assert block["status"].endswith("s")
    assert [e["event"] for e in events] == ["thinking", "agent_done"]
    assert events[0]["agent_id"] == "emp_dsh"
    assert events[0]["payload"] == {
        "channel_id": "g_album", "connector": "deepseek_harness", "profile": "headless",
    }


async def test_dsh_send_custom_profile_and_empty_session(tmp_path):
    calls = []
    ctx, _, replies = make_ctx(tmp_path)
    ws = str(tmp_path / "ws_dsh")

    async def no_session_runner(args, stdin_text, cwd):
        calls.append(list(args))
        return 0, "\n".join([
            json.dumps({"type": "text", "text": "第一段"}),
            json.dumps({"type": "text", "text": "第二段"}),
        ]), ""

    adapter = DeepSeekHarnessAdapter(
        ctx, which=lambda _n: None, runner=no_session_runner, dsh_bin="dsh",
    )
    placement = await adapter.provision({
        "agent_id": "emp_dsh", "name": "深觅", "workspace": ws,
        "dsh_profile": "research", "permission_mode": "read-only",
    })
    placement["config"]["require_approval"] = False
    result = await adapter.send(placement, make_envelope("查资料", emp_id="emp_dsh", emp_name="深觅"))

    assert result["dispatched"] is True
    assert result["reply_text"] == "第一段\n第二段"
    assert result["session_id"] == ""
    args = calls[0]
    assert args[:4] == ["dsh", "--profile", "research", "--json"]
    assert args[args.index("--permission-mode") + 1] == "read-only"
    assert args[args.index("--approval-policy") + 1] == "never"
    block = replies[0]["meta"]["tool_blocks"][0]
    assert block["target"] == "profile research"


async def test_dsh_malformed_timeout_s_falls_back(tmp_path):
    ctx, _, replies = make_ctx(tmp_path)
    adapter = DeepSeekHarnessAdapter(
        ctx, which=lambda _n: None, runner=_fake_dsh_runner(), dsh_bin="dsh",
    )
    placement = await adapter.provision({"agent_id": "emp_dsh", "workspace": str(tmp_path / "ws")})
    placement["config"]["require_approval"] = False
    placement["config"]["timeout_s"] = "not-a-number"

    result = await adapter.send(placement, make_envelope("hi", emp_id="emp_dsh"))
    assert result["dispatched"] is True
    assert replies[0]["content"] == "收到，任务完成。"


async def test_dsh_empty_text_sends_placeholder(tmp_path):
    ctx, _, replies = make_ctx(tmp_path)
    adapter = DeepSeekHarnessAdapter(
        ctx, which=lambda _n: None, runner=_fake_dsh_runner(output="", rc=0), dsh_bin="dsh",
    )
    placement = await adapter.provision({"agent_id": "emp_dsh", "workspace": str(tmp_path / "ws")})
    placement["config"]["require_approval"] = False

    result = await adapter.send(placement, make_envelope("hi", emp_id="emp_dsh"))
    assert result["dispatched"] is True
    assert result["reply_text"] == "（空输出）"
    assert replies[0]["content"] == "（空输出）"


async def test_dsh_requires_approval_and_denied_skips_cli(tmp_path, monkeypatch):
    monkeypatch.delenv("DSH_REQUIRE_APPROVAL", raising=False)
    calls = []
    ctx, events, replies = make_ctx(tmp_path)
    host = AdapterHost(ctx, adapters={
        "deepseek_harness": DeepSeekHarnessAdapter(
            ctx, which=lambda _n: None, runner=_fake_dsh_runner(calls=calls), dsh_bin="dsh",
        ),
    })
    status, placement = await host.handle_post("/adapters/deepseek_harness/provision", {
        "agent_id": "emp_dsh", "name": "深觅", "workspace": str(tmp_path / "ws_dsh"),
    })
    assert status == 200
    send_task = asyncio.create_task(host.handle_post("/adapters/deepseek_harness/send", {
        "placement": placement,
        "envelope": make_envelope("跑一下测试", emp_id="emp_dsh", emp_name="深觅"),
    }))
    assert await _wait_for(lambda: any(e["event"] == "approval_needed" for e in events))
    assert calls == []
    needed = next(e for e in events if e["event"] == "approval_needed")["payload"]
    assert needed["tool_name"] == "dsh headless"
    assert needed["risk_level"] == "high"
    assert "跑一下测试" in needed["action_description"]
    assert needed["tool_params"]["profile"] == "headless"
    assert needed["tool_params"]["workspace"] == placement["workspace"]
    assert "深觅" in needed["tool_params"]["prompt"]
    assert await ctx.approvals.resolve(needed["approval_id"], False, comment="先别跑") is True

    status, result = await asyncio.wait_for(send_task, 2)
    assert status == 200
    assert result["dispatched"] is False
    assert result["approved"] is False
    assert calls == []
    assert replies[0]["content"] == "❌ 操作未获人类批准（已拒绝或超时），本次任务已取消。"
    assert [e["event"] for e in events] == ["approval_needed", "approval_denied", "agent_done"]


async def test_dsh_approval_granted_runs_cli(tmp_path, monkeypatch):
    monkeypatch.delenv("DSH_REQUIRE_APPROVAL", raising=False)
    calls = []
    ctx, events, replies = make_ctx(tmp_path)
    adapter = DeepSeekHarnessAdapter(
        ctx, which=lambda _n: None, runner=_fake_dsh_runner(calls=calls), dsh_bin="dsh",
    )
    placement = await adapter.provision({
        "agent_id": "emp_dsh", "name": "深觅", "workspace": str(tmp_path / "ws_dsh"),
    })
    send_task = asyncio.create_task(adapter.send(
        placement, make_envelope("改一下文档", emp_id="emp_dsh", emp_name="深觅"),
    ))
    assert await _wait_for(lambda: any(e["event"] == "approval_needed" for e in events))
    assert calls == []
    approval_id = next(e for e in events if e["event"] == "approval_needed")["payload"]["approval_id"]
    assert await ctx.approvals.resolve(approval_id, True, comment="可以", actor="u1") is True

    result = await asyncio.wait_for(send_task, 2)
    assert result["dispatched"] is True
    assert len(calls) == 1
    assert replies[0]["content"] == "收到，任务完成。"
    assert [e["event"] for e in events] == [
        "approval_needed", "approval_granted", "thinking", "agent_done",
    ]


async def test_dsh_unavailable_raises_503(tmp_path, monkeypatch):
    monkeypatch.delenv("DSH_BIN", raising=False)
    ctx, _, _ = make_ctx(tmp_path)
    adapter = DeepSeekHarnessAdapter(ctx, which=lambda _n: None, dsh_bin="/nonexistent")
    assert await adapter.health_check() is False

    with pytest.raises(AdapterUnavailableError):
        await adapter.provision({"agent_id": "emp_dsh", "name": "深觅"})
    with pytest.raises(AdapterUnavailableError):
        await adapter.send(
            {"agent_id": "emp_dsh"}, make_envelope("hi", emp_id="emp_dsh"),
        )

    # HTTP 层映射为 503 + unavailable 标记
    host = AdapterHost(ctx, adapters={"deepseek_harness": adapter})
    status, data = await host.handle_post(
        "/adapters/deepseek_harness/provision", {"agent_id": "emp_dsh", "name": "深觅"},
    )
    assert status == 503 and data.get("unavailable") is True


async def test_dsh_nonzero_exit_without_text_raises(tmp_path):
    ctx, _, replies = make_ctx(tmp_path)
    adapter = DeepSeekHarnessAdapter(
        ctx, which=lambda _n: None,
        runner=_fake_dsh_runner(output="", rc=1, stderr="\x1b[31mboom\x1b[0m"),
        dsh_bin="dsh",
    )
    placement = await adapter.provision({"agent_id": "emp_dsh", "workspace": str(tmp_path / "ws")})
    placement["config"]["require_approval"] = False

    with pytest.raises(AdapterError) as exc:
        await adapter.send(placement, make_envelope("hi", emp_id="emp_dsh"))
    message = str(exc.value)
    assert "dsh CLI 退出码 1" in message
    assert "boom" in message
    assert "\x1b" not in message
    assert replies == []


async def test_dsh_failure_emits_agent_error(tmp_path):
    ctx, events, replies = make_ctx(tmp_path)
    adapter = DeepSeekHarnessAdapter(
        ctx, which=lambda _n: None,
        runner=_fake_dsh_runner(output="", rc=1, stderr="boom"),
        dsh_bin="dsh",
    )
    placement = await adapter.provision({"agent_id": "emp_dsh", "workspace": str(tmp_path / "ws")})
    placement["config"]["require_approval"] = False

    with pytest.raises(AdapterError):
        await adapter.send(placement, make_envelope("hi", emp_id="emp_dsh"))
    assert [e["event"] for e in events] == ["thinking", "agent_error"]
    assert events[0]["agent_id"] == "emp_dsh"
    payload = events[-1]["payload"]
    assert payload["channel_id"] == "g_album"
    assert "boom" in payload["error"]
    assert "退出码 1" in payload["error"]
    assert replies == []


async def test_dsh_runner_exception_emits_agent_error(tmp_path):
    ctx, events, replies = make_ctx(tmp_path)
    adapter = DeepSeekHarnessAdapter(
        ctx, which=lambda _n: None,
        runner=_fake_dsh_runner(exc=AdapterError("dsh CLI 超时（1s）")),
        dsh_bin="dsh",
    )
    placement = await adapter.provision({"agent_id": "emp_dsh", "workspace": str(tmp_path / "ws")})
    placement["config"]["require_approval"] = False

    with pytest.raises(AdapterError) as exc:
        await adapter.send(placement, make_envelope("hi", emp_id="emp_dsh"))
    assert "超时" in str(exc.value)
    assert [e["event"] for e in events] == ["thinking", "agent_error"]
    payload = events[-1]["payload"]
    assert payload["channel_id"] == "g_album"
    assert "超时" in payload["error"]
    assert replies == []


async def test_dsh_runner_error(tmp_path):
    ctx, events, _ = make_ctx(tmp_path)
    adapter = DeepSeekHarnessAdapter(
        ctx, which=lambda _n: None,
        runner=_fake_dsh_runner(exc=OSError("dsh not found")), dsh_bin="dsh",
    )
    placement = await adapter.provision({"agent_id": "emp_dsh", "workspace": str(tmp_path / "ws")})
    placement["config"]["require_approval"] = False
    with pytest.raises(AdapterError):
        await adapter.send(placement, make_envelope("hi", emp_id="emp_dsh"))
    assert [e["event"] for e in events] == ["thinking", "agent_error"]
    assert "dsh not found" in events[-1]["payload"]["error"]


# ── DeepSeekHarnessAdapter（DSH）会话连续性：员工 × 频道 ────────────────────────

async def test_dsh_session_reused_per_channel(tmp_path):
    calls = []
    session_ids = ["s1", "s1", "s3"]

    async def session_runner(args, stdin_text, cwd):
        calls.append(list(args))
        return 0, _dsh_ndjson(session=session_ids[len(calls) - 1]), ""

    ctx, _, _ = make_ctx(tmp_path)
    adapter = DeepSeekHarnessAdapter(
        ctx, which=lambda _n: None, runner=session_runner, dsh_bin="dsh",
    )
    placement = await adapter.provision({
        "agent_id": "emp_dsh", "name": "深觅", "workspace": str(tmp_path / "ws"),
    })
    placement["config"]["require_approval"] = False

    r1 = await adapter.send(
        placement, make_envelope("第一句", channel_id="g_album", emp_id="emp_dsh", emp_name="深觅"),
    )
    assert r1["dispatched"] is True
    assert r1["session_id"] == "s1"
    assert "--session-id" not in calls[0]

    r2 = await adapter.send(
        placement, make_envelope("第二句", channel_id="g_album", emp_id="emp_dsh", emp_name="深觅"),
    )
    assert r2["session_id"] == "s1"
    idx = calls[1].index("--session-id")
    assert calls[1][idx + 1] == "s1"
    assert calls[1][-1] != "s1"  # prompt 仍在参数末尾

    # 换到另一个频道：不复用 g_album 的 session
    r3 = await adapter.send(
        placement, make_envelope("别的频道", channel_id="g_other", emp_id="emp_dsh", emp_name="深觅"),
    )
    assert r3["session_id"] == "s3"
    assert "--session-id" not in calls[2]

    state_path = os.path.join(ctx.data_dir, "deepseek_harness", "emp_dsh", "sessions.json")
    with open(state_path, encoding="utf-8") as f:
        assert json.load(f) == {"g_album": "s1", "g_other": "s3"}
    assert load_session_state(ctx.data_dir, "emp_dsh") == {"g_album": "s1", "g_other": "s3"}


async def test_dsh_stale_session_retries_without_session_id(tmp_path):
    calls = []
    ctx, events, replies = make_ctx(tmp_path)
    save_session_state(ctx.data_dir, "emp_dsh", {"g_album": "s_old"})

    async def stale_then_ok(args, stdin_text, cwd):
        calls.append(list(args))
        if "--session-id" in args:
            assert args[args.index("--session-id") + 1] == "s_old"
            return 1, "", (
                'dsh: session "s_old" does not exist; '
                "omit --session-id to start a new Session"
            )
        return 0, _dsh_ndjson(text="重新开始", session="s_new"), ""

    adapter = DeepSeekHarnessAdapter(
        ctx, which=lambda _n: None, runner=stale_then_ok, dsh_bin="dsh",
    )
    placement = await adapter.provision({
        "agent_id": "emp_dsh", "name": "深觅", "workspace": str(tmp_path / "ws"),
    })
    placement["config"]["require_approval"] = False

    result = await adapter.send(
        placement, make_envelope("继续", channel_id="g_album", emp_id="emp_dsh", emp_name="深觅"),
    )
    assert result["dispatched"] is True
    assert result["reply_text"] == "重新开始"
    assert result["session_id"] == "s_new"
    assert len(calls) == 2
    assert "--session-id" in calls[0]
    assert "--session-id" not in calls[1]
    assert [e["event"] for e in events] == ["thinking", "agent_done"]
    assert replies[0]["content"] == "重新开始"

    state_path = os.path.join(ctx.data_dir, "deepseek_harness", "emp_dsh", "sessions.json")
    with open(state_path, encoding="utf-8") as f:
        assert json.load(f) == {"g_album": "s_new"}
    assert load_session_state(ctx.data_dir, "emp_dsh") == {"g_album": "s_new"}


async def test_dsh_generic_failure_with_session_does_not_retry(tmp_path):
    calls = []
    ctx, events, replies = make_ctx(tmp_path)
    save_session_state(ctx.data_dir, "emp_dsh", {"g_album": "s_old"})

    adapter = DeepSeekHarnessAdapter(
        ctx, which=lambda _n: None,
        runner=_fake_dsh_runner(calls=calls, output="", rc=1, stderr="HTTP 401 unauthorized"),
        dsh_bin="dsh",
    )
    placement = await adapter.provision({
        "agent_id": "emp_dsh", "name": "深觅", "workspace": str(tmp_path / "ws"),
    })
    placement["config"]["require_approval"] = False

    with pytest.raises(AdapterError):
        await adapter.send(
            placement,
            make_envelope("继续", channel_id="g_album", emp_id="emp_dsh", emp_name="深觅"),
        )
    assert len(calls) == 1
    args = calls[0]["args"]
    assert args[args.index("--session-id") + 1] == "s_old"
    assert load_session_state(ctx.data_dir, "emp_dsh") == {"g_album": "s_old"}
    assert [e["event"] for e in events] == ["thinking", "agent_error"]
    assert "HTTP 401" in events[-1]["payload"]["error"]
    assert replies == []


async def test_dsh_session_state_survives_corrupt_file(tmp_path):
    calls = []
    ctx, _, replies = make_ctx(tmp_path)
    state_dir = os.path.join(ctx.data_dir, "deepseek_harness", "emp_dsh")
    os.makedirs(state_dir, exist_ok=True)
    with open(os.path.join(state_dir, "sessions.json"), "w", encoding="utf-8") as f:
        f.write("not-json")

    adapter = DeepSeekHarnessAdapter(
        ctx, which=lambda _n: None, runner=_fake_dsh_runner(calls=calls), dsh_bin="dsh",
    )
    placement = await adapter.provision({
        "agent_id": "emp_dsh", "name": "深觅", "workspace": str(tmp_path / "ws"),
    })
    placement["config"]["require_approval"] = False

    result = await adapter.send(
        placement, make_envelope("hi", channel_id="g_album", emp_id="emp_dsh", emp_name="深觅"),
    )
    assert result["dispatched"] is True
    assert result["reply_text"] == "收到，任务完成。"
    assert len(calls) == 1
    assert "--session-id" not in calls[0]
    assert replies[0]["content"] == "收到，任务完成。"
    assert load_session_state(ctx.data_dir, "emp_dsh") == {"g_album": "session-dd5f9086"}
