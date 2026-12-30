# WorkBuddy / DeepSeek Harness 员工接入设计

> 日期：2026-12-28
> 状态：待郜老师确认（设计稿）
> 关联：[docs/V3-WORK-ORDER.md](../V3-WORK-ORDER.md) · [docs/POSITIONING-V3.md](../POSITIONING-V3.md)

## 一、意图与为什么

郜老师日常在 **Claude Code / WorkBuddy / DeepSeek Harness（DSH）** 三个软件里干活。希望在 Deep Thinker（AI 原生 IM）里建「连着这几个软件」的数字员工，让 COO 索菲娅统一派活；典型指令：

> 「在学科分组中帮我跑一个新任务，使用 Hy4 最新免费模型，做 xxx 事情」

优先级：**先用 WorkBuddy**（主用工具，账号里有赠送积分，能省钱）。WorkBuddy 走**客户端桥接**（郜老师已确认：WorkBuddy 客户端平时一般开着）。

## 二、目标

1. 平台新增两种员工平台类型：`workbuddy`、`deepseek_harness`；同一平台可建多个员工（绑定不同分组/工作区/默认模型/角色）。
2. 每个员工可按岗位配置：
   - WorkBuddy 员工：目标 **space**（如「学科」）+ 默认 **模型**（默认 `hy4.1-flash`，0 积分/限时免费）+ 审批/权限模式；派活时可用 `模型=<id>` 临时覆盖；
   - DSH 员工：**workspace** 目录 + DSH profile（默认 `headless`）+ 默认权限模式。
3. 人类或 COO 在频道里 `@员工` 派活 → 员工在对应软件里执行 → 结果以 IM 消息回传（摘要、产出位置/会话 id、模型、耗时），沿用现有路由/接力/审批/阶段汇报/结项汇报/工作区面板。
4. WorkBuddy 任务要**真的在 WorkBuddy 客户端的目标 space 里可见**，用的是 WorkBuddy 的登录态、积分与模型。
5. 客户端没开时尝试自动拉起（`open -a WorkBuddy`）；拉不起或未登录给出可读错误，不静默失败。

## 三、非目标 / 反目标

- 不做通用桌面 GUI 自动化（仅当客户端桥接彻底不可行时再和郜老师讨论）。
- 不复制/模拟 WorkBuddy 的模型与积分逻辑，不改 WorkBuddy 账号与积分归属。
- 不以平台假会话冒充软件真实执行：回传消息的 `meta.tool_blocks` / `real` 必须如实标注 `workbuddy` / `deepseek_harness`。
- 不要求郜老师一直开着 Claude Code；三个软件互相独立。
- 不改 WorkBuddy 的既有配置/自动化/数据库来「塞任务」。

## 四、现状事实（已侦察）

### DeepSeek Harness（DSH）
- CLI：`/Applications/DeepSeek Harness.app/Contents/Resources/runtime/cli/bin/dsh`（v0.2.2-rc.5）。
- 无界面入口：`dsh --profile headless "<task>"`，答案走 stdout、诊断走 stderr；支持 `--json`（NDJSON 事件）、`--session-id <id>`（复用已持久化 Session）、`--permission-mode <preset>`、`--approval-policy ask|never`、`--add-dir`。实测 `dsh --profile headless "只回复两个字：收到"` 返回「收到」。
- 默认走本机 DeepSeek API Key（`api.deepseek.com`，实测查询了 `/models`）。**注意：DSH 花的是 DeepSeek 余额，不是 WorkBuddy 积分。**
- profiles 在 `~/.dsh/profiles/`（`headless` 等），可用 `--patch` 叠加配置。

### WorkBuddy（macOS 客户端）
- 客户端 `/Applications/WorkBuddy.app`；内置 CodeBuddy Code CLI：`Contents/Resources/app.asar.unpacked/cli/bin/codebuddy` → `dist/codebuddy-lite-wb.mjs`（v2.185.0），支持 `-p/--print --output-format json --model <id> --cwd … --session-id … --max-turns …`。
- **独立运行该 CLI 会报 `Authentication required`**：登录凭证在 `~/.workbuddy/auth/workbuddy-desktop.info`（`$wbEncrypted` 加密），由客户端拉起子进程时通过内部方式交接（`CODEBUDDY_AUTH_FILE_PATH` / `CODEBUDDY_AUTH_SESSION_FILE_DESCRIPTOR` 等机制）。
- 客户端运行时起本地 daemon（`daemon-app-server-entry.js`），写发现文件 `~/.workbuddy/wbipc/endpoint.json` = `{endpoint: unix socket 路径, ticket}`；日志中可见 WBBridge/MethodCh  RPC 方法（如 `wb:conversations:listScope`、`wb:notifications:summary`）与 `[DaemonRPC]` 调用。
- `~/.workbuddy/workbuddy.db` 有 `spaces`（**「学科」= id `a7961be7-c127-4107-af6c-78c80fcccf33`，目录 `/Users/gzhuai/WorkBuddy/spaces/2026_11_24_15-37-22`**；还有「产品探索」「学管管理」「日常任务」「健身」「商业运营」等）、`sessions`、`automations` 等表。
- 产品模型配置：`hy4.1-flash`（Hy4.1 flash）`credits: x0.00`、`isDefault: true`，且当前有 `hy4-flash-free-trial-202612` 限时免费活动（2026-12-01~2027-01-31，每日赠送免费额度）——**是免费的**；`hy4-preview` 是 x0.29；`hy3 / hy3-b / hy3-c` 为 x0.00；`hy4.1-flash-paid` 为 x0.03。

### 平台已有机制（直接复用）
- Python Adapter Host（`server/agent-runtime`，`/adapters/{platform}/{provision,send,...}`）；placement `config` 字典；审批 broker（通道审批模式 always/off 可跳过）；Redis→WS 事件桥；`/api/messages/ingest` 回传；阶段/结项汇报格式与卡片；同员工串行执行锁；工作区文件面板。

## 五、方案对比

| 方案 | 做法 | 利弊 |
|---|---|---|
| **A. WorkBuddy 客户端桥接（已选）** | 员工适配器经本机 unix socket + ticket 调用 WorkBuddy 客户端的本地 RPC，在指定 space/模型下新建任务并取结果 | ✅ 用客户端登录态/积分/模型/分组，任务在 WorkBuddy 界面可见；客户端平时就开着。⚠️ 依赖客户端运行；本地 RPC 协议需先 spike 摸清，客户端升级可能影响 |
| B. WorkBuddy 独立 CLI | 像 Claude Code 员工那样直接跑打包的 `codebuddy-lite-wb.mjs -p --output-format json` | ✅ 不依赖窗口。❌ 授权被客户端独占，需人工登录一次/逆向凭证交接，升级易碎 |
| DSH | 新增 `deepseek_harness` 适配器，直接调 `dsh headless` | ✅ 现成稳定 CLI，独立于 WorkBuddy 方案，可立即做 |

若 A 的 spike 失败，回退：① 请郜老师配合用 WorkBuddy CLI 登录一次走 B；或 ② 改走客户端已有 automation 机制的入口（需再确认）。

## 六、设计

### 6.1 平台通用
- `domain`/前端平台清单新增 `workbuddy`、`deepseek_harness`（`platformInfo` 名称/颜色/图标、新建员工向导平台卡片与配置字段、身份名片展示）。
- 员工 = 平台适配器 + placement.config：
  - `workbuddy`: `{ "space_id": "...", "space_name": "学科", "model_id": "hy4.1-flash", "require_approval": true, "permission_mode": "" }`
  - `deepseek_harness`: `{ "dsh_profile": "headless", "permission_mode": "workspace-write", "require_approval": true, "session_id": "" }`（workspace 用 placement.workspace）
- 同员工并发沿用 dispatcher 执行锁（串行）；多员工自然并行。
- 审批：默认走平台审批（`require_approval` 可关；`context.approval.mode=off` / review `auto_approve` 跳过），与现有适配器一致。
- 回传：走 `/api/messages/ingest`，`sender=员工`、`meta.real=true`、`tool_blocks` 记录 `{name: "workbuddy"|"dsh headless", target: "space/模型/会话", status: 时长}`；进度用 `thinking/working/progress` 事件。

### 6.2 DSH 适配器 `deepseek_harness`（P1，风险最低先做）
- 新文件 `server/agent-runtime/src/adapters/deepseek_harness.py`，注册名 `deepseek_harness`。
- provision：校验/创建 `placement.workspace` 目录，复用 `write_role_docs` 写 SOUL.md / 角色文档。
- send：
  1. 拼 prompt（复用 `format_documents_for_prompt` / `format_review_for_prompt` / `envelope_history` / 身份的既有拼装风格）；
  2. 调 `dsh --profile <dsh_profile> --json [--permission-mode <preset>] [--session-id <已保存>] -`（或直接传 prompt），cwd = workspace；
  3. 解析 NDJSON：把阶段事件转成 `progress/working`；取最终 assistant 文本与 session id；
  4. 保存 session id 到平台侧状态（placement.config 或 `data/adapters/deepseek_harness/<agent>/state.json`）以便续聊；
  5. `agent_done` + 回传 ingest。
- 无 `dsh` 可执行 → `AdapterUnavailableError`（503 + 可读提示）；超时/非零退出 → `agent_error`。
- 测试：假 runner 覆盖成功/JSON 解析/失败/无 CLI/审批拒绝；实现时补一条真机 smoke。

### 6.3 WorkBuddy 客户端桥接（P2 spike → P3 适配器）
**先 Spike（一次性、不上线，产出写在 docs 或回复里）**：
1. 确认客户端未运行时 `open -a WorkBuddy` 后 `wbipc/endpoint.json` 就绪所需时间；
2. 找到并验证经 `endpoint.json`（socket + ticket）调用本地 RPC（WBBridge/MethodCh）的方式：列出 space → 在指定 space 新建会话/任务并设 `model_id` → 发送 prompt → 订阅/读取最终 assistant 文本与 conversation id；
3. 实测在「学科」space 用 `hy4.1-flash` 跑一条极小任务（如「只回复：收到」）并拿到结果；
4. 记录认证方式、并发/超时限制、客户端关闭/未登录时的错误形态。
→ **Go / No-Go 检查点：结果回报郜老师后再决定是否建适配器。**

**Spike 通过后建适配器**：
- `src/adapters/workbuddy.py` + 一个小桥接 helper（Node，使用 WorkBuddy 自带 node 或系统 node，经 unix socket 走本地 RPC；helper 与 Python 之间用 stdin/stdout JSON 行交互），放在 `src/adapters/workbuddy_bridge/`。
- provision：通过桥接校验 space（`space_id` 或 `space_name` 匹配，如「学科」），写角色文档到平台侧 workspace（不写 WorkBuddy space 目录），保存 config。
- send：审批（可选）→ 在目标 space 建/复用会话（模型取 `model_id`；若任务文本含显式覆盖如 `模型=xxx`/`用 Hy4`，校验合法 id 后覆盖）→ 提交 prompt（员工角色设定 + 最近上下文摘要 + 任务）→ 订阅事件转发进度 → 完成回传（摘要 + WorkBuddy 会话引用/链接 + 模型 + 时长）。
- 错误：客户端没开 → 尝试 `open -a WorkBuddy` 等 endpoint（超时则报可读错误）；未登录/授权失效 → 提示「WorkBuddy 客户端未登录」；超时/异常退出 → `agent_error`。
- 并发：同员工由平台锁串行；不同员工需实测客户端并发承载（必要时桥接层限制全局 2–3 个并行）。
- 测试：桥接协议解析/错误映射单测 + 录制假数据；真机 smoke 一条。

### 6.4 初始员工与 COO 协作
- 先建两个可用的示例员工（最终名字/个数实现时与郜老师确认）：
  - 「学科专员」：workbuddy · space=学科 · 默认 `hy4.1-flash`（免费）
  - 「DSH 分析员」：deepseek_harness · workspace 指向 DSH 工作区
- 按需可再加多个（不同 space / 模型）。
- 放入相应频道（如「研究组」/「总经办」），COO 索菲娅可直接 @ 派活；
- 员工 SOUL/岗位说明写清默认行为（「WorkBuddy 任务在学科 space 用 Hy4 跑，结果回传摘要+位置」）；
- 回复沿用【阶段汇报】/【结项汇报】卡片约定。

## 七、安全与权限
- WorkBuddy 桥接只连本机 unix socket + 现用 ticket，不落盘、不打印 ticket/token，不写日志。
- 平台审批默认开启；任务只投递到员工配置的 space；DSH 默认安全权限 preset（workspace-write 类），不默认 bypass。
- 费用可追溯：回复 meta 记录实际使用的模型（如 `hy4.1-flash`）与耗时。

## 八、分期与验收
| 阶段 | 内容 | 验收 |
|---|---|---|
| P1 | DSH 适配器 + 1 个 DSH 员工 | 频道 @DSH 员工 → 真回复落库，带真实工具卡；假 runner 单测通过 |
| P2 | WorkBuddy 客户端桥接 spike | 在「学科」space 用 `hy4.1-flash` 跑通小任务并拿回结果；向郜老师回报 Go/No-Go |
| P3 | WorkBuddy 适配器 + 「学科专员」 | @它「模型=hy4.1-flash 在学科分组跑一个新任务，做 xxx」→ WorkBuddy 客户端学科 space 可见新会话/结果 → IM 收到汇报 |
| P4 | UI 平台选项/配置、多员工、文档 | 新建向导可选两个新平台并配置字段；多个员工并行派活验证；CLAUDE.md/HANDOVER 更新 |

## 九、留给构建者 / 待 spike 确认
- **WorkBuddy 本地 RPC 协议**：帧格式、ticket 认证、方法名（列 space、创建/复用会话、设模型、发消息、订阅事件/取结果）。这是 P2 spike 的首要目标。
- WorkBuddy 任务结果是流式订阅还是轮询/读会话记录取最终文本；会话 id 如何记录与引用。
- 客户端未开 → 自动拉起到可用的时间；未登录时的确切错误形态。
- 模型 id（如 `hy4.1-flash`）在 RPC 里的字段与合法值来源（当前从 `wb-product-config.json` 读到）。
- DSH `--json` NDJSON 事件 schema、session id 生成/复用、模型是否/如何在 profile 中指定（v1 先用 headless profile 默认）。
- 平台 UI 平台选项细节（名称/徽章/图标/字段）；新建向导里 WorkBuddy 的 space/model 是否需要实时下拉（可先文本输入/接口列表）。
- 示例员工的名字与所属频道。

## 十、已做决定（一轮评审后的默认取舍，郜老师可改）
1. **审批边界**：平台里批准一次 = 授权这**整次任务**在 WorkBuddy / DSH 里自动执行完；运行中不再逐条弹确认。DSH 用 `--approval-policy never` + 安全权限 preset（workspace-write 类）；WorkBuddy 用固定的非交互权限模式（spike 时确认它不会弹桌面对话框卡住）。运行中遇到需要人类拍板的事，员工回一条消息说明并结束本轮。
2. **会话连续性**：DSH 每个「员工 × 频道」维护一个 session id（可续聊）；WorkBuddy v1 **每次任务新建一个会话**（在目标 space 里能按任务区分），回复带会话 id/引用，后续再加「继续上个任务」。
3. **账号边界**：单用户本机部署；平台内已登录成员/COO 派活即视为郜老师授权（沿用现有鉴权与频道成员规则）；不做多租户。
4. **DSH profile**：v1 共用 `headless` profile + 各员工独立 workspace；如需按员工设模型，用可选的 `dsh_patch`（YAML overlay）或后续建独立 profile，v1 默认用 headless 配置。
5. **产出位置 / 工作区面板**：WorkBuddy 员工的 `placement.workspace` 指向其绑定的 WorkBuddy space 目录（如「学科」：`/Users/gzhuai/WorkBuddy/spaces/2026_11_24_15-37-22`），工作区面板直接看到真实产出；角色文档放平台侧 `data/adapters/workbuddy/<agent>/`（`config.role_docs_dir`），不写进 WorkBuddy space 目录。
6. **生命周期**：v1 不做 IM 内取消 / 重启续跑；沿用超时（默认 3600s，可配）与 `agent_error` 提示；任务本身仍在 WorkBuddy 客户端可见。取消/恢复列为后续。

### 模型决定（已与郜老师确认）
- **默认模型**：WorkBuddy「学科专员」默认用 **`hy4.1-flash`（Hy4.1 flash，`credits: x0.00`，且当前有 `hy4-flash-free-trial-202612` 限时免费活动：2026-12-01 ~ 2027-01-31 每日赠送免费额度）**。`hy4-preview` 是 x0.29（要积分），不再作为默认。
- **派活时临时指定模型（支持）**：消息里用**确定写法** `模型=<model_id>`（支持 `/ = ：` 等分隔，如 `模型=hy4.1-flash`）→ 适配器解析后从 prompt 中剥离该标记；按 WorkBuddy 产品模型列表校验 id 合法性（不合法则拒绝并在回复里说明）；未写则用员工名片里的默认模型。不靠自然语言「用 Hy4」猜。
- **审批边界**（已确认）：平台批准一次 = 授权本次任务自动跑完，运行中不逐条确认（见第十节第 1 条）。
