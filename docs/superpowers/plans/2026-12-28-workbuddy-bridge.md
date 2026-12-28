# WorkBuddy 客户端桥接员工 Implementation Plan（P2–P4）

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在 Deep Thinker 平台新增 `workbuddy` 平台与适配器：员工经本机 WorkBuddy 客户端的本地桥接，在指定 space（如「学科」）用指定模型（默认 `hy4.1-flash`，可 `模型=<id>` 临时覆盖）新建任务并回传结果。

**Architecture:** Python 适配器 `WorkBuddyAdapter` 不直接碰 WorkBuddy 协议——它调用一个 Node 桥接 helper（`workbuddy_bridge/bridge.mjs`），helper 经 `~/.workbuddy/wbipc/endpoint.json` 的 unix socket + ticket 调 WorkBuddy 客户端的本地 RPC（协议由 Task 1 spike 确认）。员工 `placement.workspace` 指向绑定的 WorkBuddy space 目录（工作区面板直接看产出），角色文档放平台侧目录。

**Tech Stack:** Node.js（WorkBuddy 自带 node，`bridge.mjs`）、Python 3.12 适配器 + pytest、React+TS 平台清单与新建向导。

**Spec:** `docs/superpowers/specs/2026-12-28-workbuddy-dsh-employees-design.md`

## Global Constraints

- **必须经 WorkBuddy 客户端**（不直接改 `~/.workbuddy/workbuddy.db`、不读加密凭证文件、不写 WorkBuddy space 目录里的角色文档）。
- 不打印、不落盘、不写日志：`endpoint.json` 的 `ticket`、任何 token/key。
- 默认模型 `hy4.1-flash`；临时覆盖用确定写法 `模型=<id>`（`=`/`:`/`：` 分隔均可，正则 `(?:^|\s)模型\s*[=:：]\s*([A-Za-z0-9._-]+)`），解析后从 prompt 剥离；按 WorkBuddy 产品模型列表校验，不合法则拒绝并回传可读说明，不调用 WorkBuddy。
- 审批：默认 `require_approval=true`（平台批准一次 = 授权本次运行，WorkBuddy 侧非交互权限模式；`context.approval.mode=off` / `review.auto_approve` 跳过）。
- 客户端未开：先尝试 `open -a WorkBuddy`（仅 darwin）并等 `~/.workbuddy/wbipc/endpoint.json` 出现/可连（上限 25s）；仍不行 → `AdapterUnavailableError`（503 + 可读提示「WorkBuddy 客户端未运行或未登录」）。
- 回传：`real=True`，`tool_blocks[0] = {"type":"tool","name":"workbuddy","target": f"空间 {space_name} · {model_id} · 会话 {conversation_id}", "status": f"{dur_s:.1f}s"}`；`meta` 含 `workbuddy_conversation_id`。
- 测试命令同 DSH 计划（Python/Go/Web）；不自动 git commit。

## Review Focus

1. WorkBuddy 客户端关闭 / 重启中 / ticket 轮换 → 返回可读错误或自动拉起重试一次，不挂死、不伪造成功。
2. `模型=不存在的id` 或 space 名不存在 → 确定性拒绝并回传可读说明（列出可用项），绝不“退回默认模型蒙混”。
3. 同一任务超时 / 长任务>3600s / 同员工并发任务 → 平台串行锁保证不重复提交；超时走 `agent_error`，不重复投递。
4. 任务运行中 WorkBuddy 需要用户确认/权限弹窗 → 不能让任务静默挂死：spike 要确认非交互权限模式；仍会弹窗时 bridge 报 `needs_user_action` 错误并回传播主说明。
5. 上下文过大（长频道）→ 送进 WorkBuddy 的 prompt 复用现有截断规则（文档≤4000 字、最近 4 条≤200 字/条），避免把整段群聊塞爆。

---

### Task 1: Spike —— 摸清 WorkBuddy 客户端本地 RPC（Go/No-Go 检查点）

**Files:**
- Create: `docs/superpowers/spikes/2026-12-28-workbuddy-bridge-spike.md`（仅结论笔记；临时脚本放 `/tmp/wb-spike/`，不进仓库）

**已知线索：**
- 客户端运行时 `~/.workbuddy/wbipc/endpoint.json` = `{"endpoint": "/var/folders/.../wbipc/b-<hex>.sock", "ticket": "..."}`；daemon 由 `WorkBuddy.app/Contents/Resources/app.asar/main/daemon-app-server-entry.js` 启动。
- `~/.workbuddy/logs/daemon.log` 可见 `daemon-server:WBBridge [MethodCh] begin #.. wb:conversations:listScope`、`wb:notifications:summary`、`[DaemonRPC]`。
- app.asar 里有 `node_modules/@genie/agent-harness`、`main/im-window-host.js`、`main/stdio-connection.js` 等（可能含 wbipc 客户端/方法表）；`~/.workbuddy/workbuddy.db` 的 `spaces` 表有「学科」= id `a7961be7-c127-4107-af6c-78c80fcccf33`，path `/Users/gzhuai/WorkBuddy/spaces/2026_11_24_15-37-22`。
- 模型列表在 `~/.workbuddy/storage/user-*/scoped/*/wb-product-config.json`（`hy4.1-flash` credits x0.00）。

- [ ] **Step 1: 确认客户端运行态**：`open -a WorkBuddy`；等 `endpoint.json` 出现；记录启动到就绪耗时；`lsof` 看 socket 属主。
- [ ] **Step 2: 找协议**：在 app.asar / `@genie` 包 / 日志里定位 wbipc 的帧格式、ticket 握手、MethodCh 调用名（列 space、创建/复用会话、设 model、发消息、订阅/取事件或最终文本）。把关键片段（方法名、帧样例）记进 spike 文档。
- [ ] **Step 3: 只读探测**：写 `/tmp/wb-spike/probe.mjs`（用 WorkBuddy 自带 node：`~/.workbuddy/binaries/node/platforms/darwin-arm64/versions/22.23.4-6/bin/node`），连 socket 调「列 space」，拿到「学科」的 id/path 即成功。
- [ ] **Step 4: 真实跑一条最小任务**：在「学科」space 新建会话、模型 `hy4.1-flash`、prompt `只回复两个字：收到`，拿到 conversation id 与最终文本 `收到`；记录请求/响应样例、耗时、是否需要任何权限弹窗。
- [ ] **Step 5: 失败路径**：退出 WorkBuddy 客户端后再调 → 记录错误形态；确认能否自动 `open -a WorkBuddy` 恢复。
- [ ] **Step 6: 写 spike 文档并回报郜老师 Go / No-Go**。No-Go（协议无法驱动/必须 GUI 点击）→ 停在这里，回到郜老师商量备选（独立 CLI 登录一次）。

**Interfaces（Task 2 依赖的最终契约，spike 只影响 helper 内部实现）：**
- `bridge.mjs spaces --json` → stdout JSON `{"spaces":[{"id","name","path"}]}`
- `bridge.mjs models --json` → stdout JSON `{"models":[{"id","name","credits"}]}`
- `bridge.mjs run --space <id> --model <id> --prompt-file <path> --json` → stdout NDJSON：`{"type":"started","conversation_id":"..."}` →（可选多条 `{"type":"progress","stage":"..."}`）→ `{"type":"final","conversation_id":"...","text":"..."}`；失败时 stderr 一行 `{"error":{"code":"client_unavailable|model_unknown|space_unknown|needs_user_action|internal","message":"..."}}` 且 exit 1。

---

### Task 2: Node 桥接 helper `workbuddy_bridge/bridge.mjs`

**Files:**
- Create: `server/agent-runtime/src/adapters/workbuddy_bridge/bridge.mjs`
- Create: `server/agent-runtime/src/adapters/workbuddy_bridge/README.md`（协议摘要 + 用法，来自 spike 笔记）

- [ ] **Step 1: 实现三个子命令**（按 Task 1 契约；内部 RPC 调用按 spike 结论；`endpoint.json` 缺失/连接失败映射 `client_unavailable`；模型/空间不存在映射 `model_unknown`/`space_unknown`；ticket 不打印）。
- [ ] **Step 2: 手工验收**：`spaces --json` 含 `name:"学科"`；`models --json` 含 `id:"hy4.1-flash", credits:"x0.00"`；`run --space a7961be7-… --model hy4.1-flash --prompt-file <(echo 只回复两个字：收到) --json` 输出 `final.text=="收到"`；退出客户端后返回 `client_unavailable`。
- [ ] **Step 3: 记录**：把命令输出样例（脱敏 ticket）写进 README。

---

### Task 3: Python 适配器 `workbuddy.py`（provision / 模型解析 / send / 审批 / 错误）

**Files:**
- Create: `server/agent-runtime/src/adapters/workbuddy.py`
- Modify: `server/agent-runtime/src/adapters/__init__.py`（import 注册）
- Test: `server/agent-runtime/tests/test_adapters.py`

**Interfaces:**
- `DEFAULT_MODEL = "hy4.1-flash"`、`DEFAULT_SPACE_NAME = "学科"`、`DEFAULT_TIMEOUT_S = 3600.0`、`UNAVAILABLE_MSG = "WorkBuddy 客户端未运行或未登录"`。
- `parse_model_override(text: str) -> tuple[str, str]`：返回 `(model_id_or_empty, cleaned_text)`；匹配全局约束里的正则（取第一个），并移除该匹配片段与多余空白。
- `@register_adapter("workbuddy") class WorkBuddyAdapter(AgentPlatformAdapter)`
  - `__init__(context=None, *, runner: RunnerFn | None = None, which=shutil.which, node_bin: str | None = None, bridge_path: str | None = None, timeout_s: float = DEFAULT_TIMEOUT_S)`；`RunnerFn` 同 codex（`(args, stdin, cwd) -> (rc, stdout, stderr)`）；默认 `node_bin` 依次 `env WORKBUDDY_NODE` → `~/.workbuddy/binaries/node/platforms/darwin-arm64/versions/*/bin/node`（取最新）→ `which("node")`；默认 `bridge_path` 为同目录 `workbuddy_bridge/bridge.mjs`。
  - `_call_bridge(subcmd_args) -> tuple[int,str,str]`。
  - `ensure_client() -> None`：调 `spaces --json` 失败且错误为 `client_unavailable` 时（darwin）`subprocess.run(["open","-a","WorkBuddy"])`，轮询 `~/.workbuddy/wbipc/endpoint.json` + 重试 `spaces`，总上限 25s；仍失败 → `AdapterUnavailableError(UNAVAILABLE_MSG)`。
  - `provision(spec)`：`agent_id` 必填；`ensure_client()`；`spaces = bridge spaces`；按 `spec.get("space_id")` 或 `spec.get("space_name") or "学科"` 找 space（找不到 → `AdapterError("WorkBuddy 空间不存在: …")`）；`workspace = space.path`（当作安置工作区）；角色文档写到平台侧 `<data_dir>/workbuddy/<agent_id>/roles`（`write_role_docs`，不进 WorkBuddy 目录）；返回 `{agent_id, platform: "workbuddy", endpoint: f"workbuddy://space/{space.id}", workspace, channels: ..., status: "active", config: {"space_id": space.id, "space_name": space.name, "model_id": spec.get("model_id") or DEFAULT_MODEL, "require_approval": spec.get("require_approval", True), "role_docs_dir": role_dir, "docs": written}}`。
  - `send(placement, envelope)`：
    1. `cfg` 取 space_id/space_name/model_id/require_approval/timeout；`model_override, clean_text = parse_model_override(envelope_text(envelope))`；`model_id = model_override or cfg["model_id"]`；若有 override → 调 `models` 列表校验（不合法 → 不跑任务，`agent_done` + 回传 `❌ 未知模型 <id>；可用：…` 并返回 `dispatched: False`）；
    2. 审批：同其他适配器（`tool_name="workbuddy 任务"`，`action_description=f"在 WorkBuddy 空间「{space_name}」用 {model_id} 执行任务：{clean_text[:100]}"`，`tool_params={"space": space_name, "model": model_id, "prompt": clean_text[:200]}`）；拒绝 → 同现有取消文案；
    3. `thinking` 事件（connector `"workbuddy"`, payload 带 space/model）+ `progress_heartbeat`；把 prompt（`_build_prompt(envelope, role_docs_dir, clean_text)`：角色设定 + 文档/review/最近 4 条 + hints + clean_text）写临时文件；
    4. `runner([node, bridge, "run", "--space", space_id, "--model", model_id, "--prompt-file", tmp, "--json"], "", role_docs_dir)`；解析 NDJSON（`parse_bridge_events(stdout) -> {"conversation_id","text","stages"}`，取 `final`，无 final 用最后 progress/空串）；`rc != 0` 且无 text → 按 stderr JSON 的 `error.code` 映射：`client_unavailable`→`AdapterUnavailableError(UNAVAILABLE_MSG)`，`needs_user_action`→`AdapterError("WorkBuddy 需要人工确认（请到客户端处理后重试）: …")`，其它→`AdapterError`；
    5. 回传 `build_reply(..., tool_blocks=[{...}], real=True, meta={"workbuddy_conversation_id": conv_id})`；返回 `{"dispatched": True, "reply_text", "conversation_id", "model_id", "duration_s"}`。
- 测试（`tests/test_adapters.py`，注入 fake runner + fake spaces/models 输出）：
  - `test_parse_model_override`：`"模型=hy3 帮我跑"` → `("hy3","帮我跑")`；`"模型：hy4.1-flash"`；无标记返回 `("", 原文)`。
  - `test_workbuddy_registered_and_provision`：注册表含 `workbuddy`；provision 用 fake bridge 返回「学科」space（id/path），断言 workspace==space.path、config.model_id=="hy4.1-flash"、role docs 写到 `<data_dir>/workbuddy/<id>/roles`。
  - `test_workbuddy_send_success_and_override`：默认模型走 args `--model hy4.1-flash`；带 `模型=hy3` 且 models 列表含 hy3 → args 用 hy3 且 prompt 已剥离标记；reply meta.real / tool block / conversation_id。
  - `test_workbuddy_unknown_model_rejected`：`模型=nope` → runner 未被调用，reply 含可读说明。
  - `test_workbuddy_approval_denied_skips_bridge`。
  - `test_workbuddy_client_unavailable_maps_503`：bridge 返回 `client_unavailable`（且 `open`/等待被 mock 成失败）→ `AdapterUnavailableError`。
  - `test_workbuddy_needs_user_action_error`：bridge 返回 `needs_user_action` → `AdapterError` 文案含「人工确认」。
- [ ] Step 1 写测试 → Step 2 跑失败 → Step 3 实现（含 `__init__.py` 注册）→ Step 4 `pytest tests/ -q` 全绿。

---

### Task 4: 前端平台清单与新建向导字段

**Files:**
- Modify: `client/web/src/v3/types.ts`（PLATFORMS 加 `workbuddy: { name: "WorkBuddy", emoji: "🐧", color: "#07C160" }`——emoji/颜色可按设计微调）
- Modify: `client/web/src/v3/modals.tsx`（PLATFORM_CARDS 加 `{ key: "workbuddy", color: "#07C160", grad: "linear-gradient(135deg,#07C160,#0EA5E9)", desc: "日常办公专员 · 本机 WorkBuddy 客户端（指定空间+模型，需审批）" }`；WizardModal 增加 `wbSpace`（默认「学科」）、`wbModel`（默认 `hy4.1-flash`）两个 state；platform==="workbuddy" 时渲染「WorkBuddy 空间名称」「默认模型」两个输入框；提交时 `placement.config = { space_name: wbSpace.trim() || "学科", model_id: wbModel.trim() || "hy4.1-flash" }`）

- [ ] Step 1: 改 types/modals（沿用现有 `placement` 构造处，把 config 合并进 `placement`）。
- [ ] Step 2: `cd client/web && npm test && npm run build` PASS；手工在向导里看到 WorkBuddy 卡片与两个字段。

---

### Task 5: 建「学科专员」+ 真机 E2E + 文档

**Files:**
- Modify: `docs/V3-WORK-ORDER.md`、`docs/HANDOVER.md`、`CLAUDE.md`
- （运行时数据/DB）员工「学科专员」与频道成员

- [ ] **Step 1: 建员工**：`POST /api/employees` → `{name:"学科专员", platform:"workbuddy", placement:{config:{space_name:"学科", model_id:"hy4.1-flash"}}}`；确认 provision 成功且 workspace=学科 space 路径；拉进测试频道（如「研究组」）。
- [ ] **Step 2: E2E**：频道发 `@学科专员 模型=hy4.1-flash 在学科分组跑一个新任务：只回复两个字：收到` → 审批（或频道审批 off）→ WorkBuddy 客户端「学科」space 出现新会话 → IM 收到「收到」+ `workbuddy` 工具卡（空间/模型/会话）。
- [ ] **Step 3: 负例**：`模型=不存在的模型` → 收到可读拒绝且 WorkBuddy 无新会话；关掉 WorkBuddy 客户端后派活 → 自动拉起成功或返回「客户端未运行或未登录」。
- [ ] **Step 4: 文档**：进度记录补一行（spike 结论、适配器、E2E 结果、测试数字）；平台清单补 `workbuddy`。
- [ ] **Step 5: 全量验证**：`pytest tests/ -q`、`go test ./... -short`、`npm run build`、重启平台后 4 服务健康。
