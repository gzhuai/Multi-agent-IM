# DeepSeek Harness (DSH) 员工适配器 Implementation Plan（P1）

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在 Deep Thinker 平台新增 `deepseek_harness` 平台与适配器，员工能通过本机 `dsh --profile headless` 接活、执行并回传结果，供 COO 索菲娅在频道里 @ 分配。

**Architecture:** 复用 Adapter Host 协议与 Codex 适配器模式：Python 适配器 `DeepSeekHarnessAdapter` 调 `dsh --profile headless --json` 跑无界面任务，解析 NDJSON 拿最终文本/session id，按「员工 × 频道」保存 session id 续聊；im-core 只需把 `deepseek_harness` 加进合法平台白名单与前端平台清单。

**Tech Stack:** Python 3.12（agent-runtime 适配器 + pytest）、Go 1.22（im-core domain/service）、React+TS（前端平台清单/新建向导）。

**Spec:** `docs/superpowers/specs/2026-12-28-workbuddy-dsh-employees-design.md`

## Global Constraints

- 适配器不能记录/打印任何 key、token；错误信息里只放可读文本。
- 审批：默认需人类审批（`require_approval` 默认 true；`context.approval.mode=off` 或 `review.auto_approve` 跳过）；DSH 用 `--permission-mode workspace-write --approval-policy never`（平台批准一次 = 授权本次运行）。
- 回传必须 `real=True`，`tool_blocks` 写 `name: "dsh headless"`，`target` 写 `session <id>`（无则 profile 名），`status` 写 `"{dur:.1f}s"`。
- 会话连续性：每个「员工 × 频道」一个 session id，存 `data_dir/deepseek_harness/<agent_id>/sessions.json`；续会话失败时**只重试一次**（去掉 `--session-id` 重新起会话并覆盖）。
- 测试命令：
  - Python：`cd server/agent-runtime && PYTHONPATH=src .venv/bin/python -m pytest tests/ -x -q --timeout=30`
  - Go：`cd server/im-core && go test ./internal/service/ -short -count=1`
  - Web：`cd client/web && npm test && npm run build`
- 不自动 git commit（除非用户明确要求）。

## Review Focus

1. WorkBuddy/DSH 的 `dsh` 不存在或不可执行 → 必须 `AdapterUnavailableError`（Host 返回 503），而不是 FileNotFoundError 崩溃。
2. 刷新/重启后旧 `session_id` 已失效（dsh 报 unknown session）→ 自动降级为无 session 的一次重试并把新 id 落盘，不把错误当最终回复。
3. DSH 输出夹杂非 JSON 行 / ANSI / 只有 `text` 事件没有 `final` → 解析容错，仍能拿到文本。
4. 审批被拒/超时 → 不执行 CLI，回传「❌ 操作未获人类批准…」并带 `agent_done`。
5. 同一员工不同频道并发（dispatcher 已串行）或旧 session 状态文件损坏 → 状态文件读写容错（损坏按空处理，写入用原子替换）。

---

### Task 1: 平台注册 `deepseek_harness`（Go + 前端平台清单）

**Files:**
- Modify: `server/im-core/internal/domain/v3.go`（Platform 常量区）
- Modify: `server/im-core/internal/service/v3_employee.go:107-131`（validPlatform / defaultAvatarEmoji）、`:188`（IsRealWorker）
- Modify: `client/web/src/v3/types.ts:301-307`（PLATFORMS）
- Modify: `client/web/src/v3/modals.tsx:224-230`（PLATFORM_CARDS）、`:291`、`:481-486`（workspace 字段/提示）
- Test: `server/im-core/internal/service/v3_service_test.go`

**Interfaces:**
- Produces: `domain.PlatformDeepSeekHarness = "deepseek_harness"`；`validPlatform("deepseek_harness") == true`；前端 `platformInfo("deepseek_harness")` 返回 `{name: "DeepSeek Harness", emoji: "🛰️", color: "#4D6BFE"}`。

- [ ] **Step 1: 写失败测试**（Go）
  - 在 `v3_service_test.go` 新增 `TestEmployeeService_Create_DeepSeekHarnessPlatform`：用现有 fake store 调 `Create` 创建 `platform: "deepseek_harness"` 员工，断言无 error、`emp.Platform == "deepseek_harness"`、`emp.AvatarEmoji != ""`、`emp.IsRealWorker == true`；再创建 `platform: "unknown_x"` 断言 `errors.Is(err, ErrInvalidArgument)`。
- [ ] **Step 2: 跑测试确认失败**：`go test ./internal/service/ -run TestEmployeeService_Create_DeepSeekHarnessPlatform -count=1` → 期望 FAIL（unknown platform）。
- [ ] **Step 3: 实现**
  - `domain/v3.go` 加常量 `PlatformDeepSeekHarness = "deepseek_harness"`。
  - `validPlatform` 加该分支；`defaultAvatarEmoji` 返回 `"🛰️"`；`IsRealWorker: ... || platform == domain.PlatformDeepSeekHarness`。
  - 前端 `PLATFORMS` 加条目；`PLATFORM_CARDS` 加 `{ key: "deepseek_harness", color: "#4D6BFE", grad: "linear-gradient(135deg,#4D6BFE,#0EA5E9)", desc: "调研/分析工人 · 本机 DeepSeek Harness CLI（headless，需审批）" }`；workspace 字段的数组与提示里加入 `deepseek_harness`（提示名 "DeepSeek Harness"），让新建向导可填 `工作目录`。
- [ ] **Step 4: 验证**：上面的 Go 命令 PASS；`cd client/web && npm test && npm run build` PASS。

---

### Task 2: DSH 输出解析器 `parse_dsh_headless_output`

**Files:**
- Create: `server/agent-runtime/src/adapters/deepseek_harness.py`
- Test: `server/agent-runtime/tests/test_adapters.py`

**Interfaces:**
- Produces: `parse_dsh_headless_output(stdout: str) -> dict[str, Any]`，返回 `{"text": str, "session_id": str, "usage": dict, "reason": str}`。
- 常量：`DEFAULT_DSH_BIN = "/Applications/DeepSeek Harness.app/Contents/Resources/runtime/cli/bin/dsh"`、`DEFAULT_PROFILE = "headless"`、`DEFAULT_PERMISSION_MODE = "workspace-write"`、`DEFAULT_TIMEOUT_S = 1800.0`、`UNAVAILABLE_MSG = "本机未找到 DeepSeek Harness CLI（dsh 不可用）"`。

**解析规则**（按真实输出，一行一个 JSON）：
- `{"type":"session","sessionId":...}` → 记录 session_id；
- `{"type":"text","text":...}` → 收集文本片段；
- `{"type":"status","phase":"step_end",...,"usage":{...}}` → 记录最近一次 usage；
- `{"type":"final","sessionId":...,"reason":{"kind":"completed"},"text":"收到"}` → 最终 text / session_id / reason（`final.text` 非空优先，否则用收集的 `text` 拼接）。
- 非 JSON 行、ANSI 控制符忽略；无任何有效事件 → 返回空串字段。

- [ ] **Step 1: 写失败测试**
  - `test_parse_dsh_headless_output`：喂真实样例（8 行，含 session/status/thinking/text/step_end usage/final），断言 `text=="收到"`、`session_id=="session-dd5f9086-588d-45f5-bfd2-ed2c55612bef"`、`usage["totalTokens"]==6112`、`reason=="completed"`。
  - 无 final 的样例（只有 session + 两条 text）→ `text` 为两段拼接、session_id 来自 session 行。
  - `"not json\n"` → 全空默认值。
- [ ] **Step 2: 跑测试确认失败**：`pytest tests/test_adapters.py -q -k parse_dsh` → FAIL（ImportError）。
- [ ] **Step 3: 实现** `parse_dsh_headless_output`（只做解析，不建类）。
- [ ] **Step 4: 验证**：`pytest tests/test_adapters.py -q -k parse_dsh` PASS。

---

### Task 3: `DeepSeekHarnessAdapter`（provision / send / 审批 / 不可用 / 注册）

**Files:**
- Modify: `server/agent-runtime/src/adapters/deepseek_harness.py`（新增类）
- Modify: `server/agent-runtime/src/adapters/__init__.py`（`import adapters.deepseek_harness  # noqa: F401,E402`）
- Test: `server/agent-runtime/tests/test_adapters.py`

**Interfaces:**
- `@register_adapter("deepseek_harness") class DeepSeekHarnessAdapter(AgentPlatformAdapter)`
- `__init__(self, context=None, *, which=shutil.which, runner: RunnerFn | None = None, dsh_bin: str | None = None, timeout_s: float = DEFAULT_TIMEOUT_S)`
  - `RunnerFn = Callable[[list[str], str, str], Awaitable[tuple[int, str, str]]]`（同 codex）
  - `resolve_dsh_bin() -> str`：`env DSH_BIN` → `self._dsh_bin` → `which("dsh")` → `DEFAULT_DSH_BIN`（存在才返回），否则 `""`
  - `is_available() -> bool`：`runner is not None or bool(resolve_dsh_bin())`
- `provision(spec) -> dict`：`agent_id` 必填（否则 `AdapterError`）；不可用 → `AdapterUnavailableError(UNAVAILABLE_MSG)`；`workspace = spec.get("workspace") or <data_dir>/deepseek_harness/<agent_id>/workspace`；`write_role_docs(workspace, spec)`；返回 `{agent_id, platform: "deepseek_harness", endpoint: "cli://local/deepseek-harness", workspace, channels: spec.get("channels") or ["内部 IM"], status: "active", config: {"dsh_profile": spec.get("dsh_profile") or "headless", "permission_mode": spec.get("permission_mode") or "workspace-write", "require_approval": spec.get("require_approval", True), "docs": written}}`。
- `send(placement, envelope) -> dict`：
  1. 不可用 → `AdapterUnavailableError`；
  2. 取 `emp_id/emp_name/channel_id/workspace/cfg`（`dsh_profile` 默认 headless，`permission_mode` 默认 workspace-write，timeout 可取 `cfg.get("timeout_s") or self.timeout_s`）；
  3. `prompt = self._build_prompt(envelope, workspace)`（照抄 Codex `_build_prompt`：SOUL/文档/review/最近 4 条/来自/requester/collab/wrapup/stage hints）；
  4. 审批：`_approval_required(cfg)`（env `DSH_REQUIRE_APPROVAL` 兜底）且非 `review_auto_approve` / `approval_mode_off` → `ctx.approvals.request(agent_id, agent_name, channel_id, tool_name="dsh headless", action_description=f"执行 DeepSeek Harness 任务：{(envelope_text(envelope) or '').strip()[:120]}", risk_level="high", tool_params={"prompt": prompt[:300], "workspace": workspace, "profile": profile}, timeout_s=cfg.get("approval_timeout_s"))`；拒绝 → `agent_done` + 回传 `"❌ 操作未获人类批准（已拒绝或超时），本次任务已取消。"` 并返回 `{"dispatched": False, "approved": False, "reply_text": ...}`；
  5. args = `[dsh, "--profile", profile, "--json", "--permission-mode", permission_mode, "--approval-policy", "never", ("--session-id", sid 若有), prompt]`；`thinking` 事件（payload `{"channel_id", "connector": "deepseek_harness", "profile": profile}`）+ `progress_heartbeat`；
  6. `rc, stdout, stderr = await runner(args, "", workspace)`；解析 `parsed = parse_dsh_headless_output(stdout)`；`text = parsed["text"]`；`rc != 0 and not text` → `AdapterError(f"dsh CLI 退出码 {rc}: {detail}")`（detail 取去 ANSI 的 stderr/stdout 前 500 字）；空文本 → `"（空输出）"`；
  7. 结果：`tool_blocks=[{"type":"tool","name":"dsh headless","target": f"session {sid}" if sid else f"profile {profile}","status": f"{dur_s:.1f}s"}]`；`agent_done`；`ctx.reply(build_reply(envelope, agent_id, agent_name, text, tool_blocks=tool_blocks, real=True))`；返回 `{"dispatched": True, "reply_text": text, "session_id": sid, "duration_s": round(dur_s, 3)}`。
- 测试（`tests/test_adapters.py`，用 `make_ctx(tmp_path)` + `make_envelope` + 伪造 runner）：
  - `test_deepseek_harness_registered`：`"deepseek_harness" in ADAPTER_REGISTRY`。
  - `test_dsh_provision_writes_docs_and_config`：返回 placement 字段与 config 默认值；`SOUL.md` 存在。
  - `test_dsh_send_success_args_and_prompt`：断言 args 顺序（`dsh --profile headless --json --permission-mode workspace-write --approval-policy never <prompt>`）、cwd=workspace、prompt 含任务文本与身份、reply 内容/`meta.real is True`/tool_blocks[0].name=="dsh headless"、events 为 `["thinking","agent_done"]`。
  - `test_dsh_requires_approval_and_denied_skips_cli`：审批拒绝时 runner 未被调用、reply 为取消文案。
  - `test_dsh_unavailable_raises_503`：`which=lambda _: None` 且 `dsh_bin="/nonexistent"` → send/provision 抛 `AdapterUnavailableError`。
  - `test_dsh_nonzero_exit_without_text_raises`：runner 返回 `(1, "", "boom")` → `AdapterError`。
- [ ] Step 1 写测试 → Step 2 跑失败 → Step 3 实现（含注册 import）→ Step 4 跑 `pytest tests/test_adapters.py -q` 全绿。

---

### Task 4: DSH 会话连续性（员工 × 频道）

**Files:**
- Modify: `server/agent-runtime/src/adapters/deepseek_harness.py`
- Test: `server/agent-runtime/tests/test_adapters.py`

**Interfaces:**
- `load_session_state(data_dir: str, agent_id: str) -> dict[str, str]` 读 `<data_dir>/deepseek_harness/<agent_id>/sessions.json`（不存在/损坏 → `{}`）。
- `save_session_state(data_dir: str, agent_id: str, state: dict[str, str]) -> None`：建目录、写临时文件后 `os.replace` 原子替换；失败只记日志不抛。
- `parse_model_override` 不在此任务。
- `send` 修改：`sid = state.get(channel_id, "")`；若有则加 `--session-id sid`；成功后 `new_sid = parsed["session_id"]`，非空且与旧值不同 → 更新并保存。
- **失效降级**：若传了 `--session-id` 且 `rc != 0` 且 `text == ""` → 立刻去掉 `--session-id` 重跑一次（同样 timeout/heartbeat）；用第二次结果继续（若第二次仍失败走原错误路径）；成功后用新 session_id 覆盖状态。

- [ ] Step 1 写失败测试：
  - `test_dsh_session_reused_per_channel`：同一 agent 连续两次 send（同一 channel）→ 第二次 args 含 `--session-id s1`；换另一个 channel 的 envelope → 不含 `--session-id`。
  - `test_dsh_stale_session_retries_without_session_id`：第一次带旧 `--session-id` 返回 `(1, "", "unknown session")`，第二次无 session 返回成功 → 只调用 runner 两次、最终回传成功、状态文件更新为新 session id。
  - `test_dsh_session_state_survives_corrupt_file`：sessions.json 写 `not-json` → send 正常工作（按空状态处理）。
- [ ] Step 2 跑失败 → Step 3 实现 → Step 4 `pytest tests/ -q` 全绿（含既有 221 条不回归）。

---

### Task 5: 真机验证 + 建一个 DSH 员工 + 文档

**Files:**
- Modify: `docs/V3-WORK-ORDER.md`（进度记录追加一行）
- Modify: `docs/HANDOVER.md` / `CLAUDE.md`（平台清单加 `deepseek_harness`）
- （运行时数据，不入库）`data/adapters/deepseek_harness/<agent_id>/`、平台 DB 员工记录

- [ ] **Step 1: 真机 smoke**：在平台（`http://localhost:8080`，或用脚本调 Adapter Host `/adapters/deepseek_harness/send`）用临时 employee 发一条极小任务「只回复两个字：收到」；确认：返回 `收到`、tool_blocks 记录 `dsh headless · session …`、事件流有 thinking/agent_done、未触发审批时生效/触发时代理审批通过。
- [ ] **Step 2: 建正式员工**：通过 `POST /api/employees` 创建（`name: "DSH 分析员"`，`platform: "deepseek_harness"`，`placement.workspace` 指向一个独立目录或 `/Users/gzhuai/Documents/deepseek-harness/default-workspace`——实现时和郜老师确认默认工作区），并拉进一个测试频道；在频道里 `@DSH 分析员 只回复：收到` 验证消息落库。
- [ ] **Step 3: 文档**：在 `V3-WORK-ORDER.md` 进度记录补一行（DSH 适配器 + 真机结果 + 测试数字）；`CLAUDE.md`/`HANDOVER.md` 现状段加 `deepseek_harness`。
- [ ] **Step 4: 全量验证**：`pytest tests/ -q`、`go test ./... -short`、`npm run build` 全绿，重启平台 4 服务健康。
