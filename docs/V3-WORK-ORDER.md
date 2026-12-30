# Multi-agent-IM v3.0 工程单（Work Order）

> 撰写日期：2026-12-22
> 依据：[POSITIONING-V3.md](POSITIONING-V3.md)（v3.1 定位）· [demos/v31-prototype](../demos/v31-prototype/)（可交互原型）
> 目标：把"AI 版飞书"的最小闭环（原型里的 9 个场景）做成**能实际使用的系统**。

---

## 1. 范围

### v3.0 做什么

| 模块 | 内容 |
|---|---|
| 员工 | 员工名录 / 身份名片、三步「新建员工 → 安置」向导、安置管理（重新安置 / 下线） |
| 通讯 | 项目组（唯一群主）、私聊、消息、历史、@路由（@谁触发谁 · 未 @ 群主兜底）、Agent 互 @ 接力 + 防环（深度 3） |
| 协作 | 督促 / 巡检（只唤醒群主，可调间隔，连续无进展升级提醒人类）、群公告 / 共享工作区 |
| 上下文 | 压缩 / 归档（markdown）/ 重置；斜杠命令 |
| 办公室 | 三区状态（办公 / 对话 / 休闲底部固定队列）+ 实时动态 + 运维（重启网关 / 配置版本化与校验 / 模型模板 / 渠道） |
| 适配器 | 适配器协议 + **local-dev 适配器**（DeepSeek 驱动的本地模拟员工，OpenClaw 未安装时先用它跑通）+ **OpenClaw 适配器**（chat + provision，装好 OpenClaw 后启用）+ **Claude Code 工人适配器**（复用现有 `claude_code_cli`，真实执行） |
| 前端 | 以原型 UI 为设计基准，在 `client/web` 实现正式界面 |

### v3.0 不做什么（留给 v3.1+）

- Hermes 适配器、Codex 适配器、其他平台（Grok Bot / Antigravity / Trae / Workbuddy / DeepSeek Harness）
- 审批往返（原型/现有系统均为占位）、资产层、团队层（练虾 / 灵魂赋能）
- 移除旧 `agent-runtime` 的推理引擎 / WorkflowEngine（先停用不放主线，避免破坏现有测试）

---

## 2. 架构决策（ADR）

| # | 决策 | 理由 |
|---|---|---|
| 1 | **im-core 继续做 IM 核心**（Go）；新增 v3 API 与路由内核 | 现有 WS Hub / 消息落库 / 任务 / 审计 / 熔断可复用 |
| 2 | **`agent-runtime` 转为 Adapter Host**（Python）：承载适配器协议与外部平台对接，不再承担"平台内大脑"职责 | 已有 `claude_code_cli` / connector 基类可复用；Python 便于调 DeepSeek SDK / 子进程 |
| 3 | 员工 = `agents` 表扩列；安置 = 新表 `placements` | 少动现有外键（tasks.assignee_id 等引用 agents） |
| 4 | 群聊复用 `channels`（type=group / project），成员复用 `channel_members`；新增频道设置列（群主 / 公告 / 督促 / 上下文用量） | 兼容现有 WS 与历史消息 |
| 5 | **路由在 im-core 决定**；Adapter Host 只负责"把消息送进外部员工 + 把回复/事件送回" | 路由规则（@定向 / 群主兜底 / 防环）是 IM 的职责 |
| 6 | 事件：Adapter Host → Redis `events:agent` → im-core 订阅 → WebSocket 推送 `agent_event` | 现有 `EventBus` 设计即此，补上接线 |
| 7 | **OpenClaw 未安装时用 `local-dev` 适配器验收**：它把员工安置到本机目录（写 `SOUL.md` + 角色文档），回复由 DeepSeek API 生成 | 现在就能真正用；OpenClaw 适配器按 CLI 约定实现，装上即可切换 |
| 8 | 前端设计系统从原型迁移（同一套 CSS token / 组件类），在 `client/web`（React + Vite + Zustand）实现 | 原型已定稿并被确认，避免再做一套视觉 |

---

## 3. 数据模型（`deploy/migrations/02-v3.sql`）

> 现有表见 `deploy/init-scripts/01-init-db.sql`。以下为新增 / 扩列（均幂等，`IF NOT EXISTS` / `ADD COLUMN IF NOT EXISTS`）。

```sql
-- 1) 员工扩展（agents 原表已含 name/role/department/status/identity/persona/connector_*）
ALTER TABLE agents ADD COLUMN IF NOT EXISTS platform       VARCHAR(30) DEFAULT 'openclaw';  -- openclaw | hermes | claude_code | local_dev
ALTER TABLE agents ADD COLUMN IF NOT EXISTS en_name        VARCHAR(100);
ALTER TABLE agents ADD COLUMN IF NOT EXISTS tags           JSONB DEFAULT '[]';
ALTER TABLE agents ADD COLUMN IF NOT EXISTS soul           TEXT DEFAULT '';
ALTER TABLE agents ADD COLUMN IF NOT EXISTS avatar_emoji   VARCHAR(16) DEFAULT '🦞';
ALTER TABLE agents ADD COLUMN IF NOT EXISTS avatar_grad    VARCHAR(200) DEFAULT '';
ALTER TABLE agents ADD COLUMN IF NOT EXISTS role_docs      JSONB DEFAULT '[]';             -- ["角色设定.md", ...]
ALTER TABLE agents ADD COLUMN IF NOT EXISTS is_real_worker BOOLEAN DEFAULT FALSE;
ALTER TABLE agents ADD COLUMN IF NOT EXISTS active_since   BIGINT DEFAULT 0;                -- 最近一次开始忙碌的时间戳(ms)

-- 2) 安置（员工 ↔ 外部实例的绑定）
CREATE TABLE IF NOT EXISTS placements (
    id                 UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    agent_id           UUID NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    platform           VARCHAR(30) NOT NULL,
    endpoint           VARCHAR(500) NOT NULL,          -- 例如 localdev://employees/<id> / openclaw://local/agent-x / cli://local/claude-code
    workspace          VARCHAR(500),
    channels           JSONB DEFAULT '["内部 IM"]',
    model_template_id  UUID,
    credential_ref     VARCHAR(200),
    status             VARCHAR(20) NOT NULL DEFAULT 'active',   -- active | offline | error
    config             JSONB DEFAULT '{}',
    provisioned_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (agent_id)
);

-- 3) 频道扩展（项目组设置）
ALTER TABLE channels ADD COLUMN IF NOT EXISTS owner_id         UUID REFERENCES agents(id);   -- 群主 / 主 R（唯一）
ALTER TABLE channels ADD COLUMN IF NOT EXISTS announcement     JSONB DEFAULT '{}';          -- {title, path, docs:[...]}
ALTER TABLE channels ADD COLUMN IF NOT EXISTS context_tokens   INT DEFAULT 0;
ALTER TABLE channels ADD COLUMN IF NOT EXISTS context_limit    INT DEFAULT 200000;
ALTER TABLE channels ADD COLUMN IF NOT EXISTS nudge_enabled    BOOLEAN DEFAULT FALSE;
ALTER TABLE channels ADD COLUMN IF NOT EXISTS nudge_interval   INT DEFAULT 30;              -- 秒
ALTER TABLE channels ADD COLUMN IF NOT EXISTS nudge_checks     INT DEFAULT 0;
ALTER TABLE channels ADD COLUMN IF NOT EXISTS nudge_last_run   TIMESTAMPTZ;

-- 4) 消息扩展（路由标签 / 工具卡 / 真实 CLI 元数据 / 接力信息）
ALTER TABLE messages ADD COLUMN IF NOT EXISTS meta JSONB DEFAULT '{}';

-- 5) 归档（资产雏形）
CREATE TABLE IF NOT EXISTS archives (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    channel_id  UUID NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    name        VARCHAR(300) NOT NULL,
    markdown    TEXT NOT NULL,
    tokens      INT DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 6) 配置模板库（模型 / 渠道；平台只存配置，不下场推理）
CREATE TABLE IF NOT EXISTS config_templates (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    kind        VARCHAR(20) NOT NULL CHECK (kind IN ('model', 'channel')),
    name        VARCHAR(120) NOT NULL,
    provider    VARCHAR(60),
    model       VARCHAR(120),
    note        VARCHAR(300),
    config      JSONB DEFAULT '{}',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 7) 核心配置（JSON 文本 + 版本历史）
CREATE TABLE IF NOT EXISTS core_config (
    id          INT PRIMARY KEY DEFAULT 1,
    body        JSONB NOT NULL DEFAULT '{}',
    version     INT NOT NULL DEFAULT 1,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE TABLE IF NOT EXISTS core_config_versions (
    id          SERIAL PRIMARY KEY,
    version     INT NOT NULL,
    body        JSONB NOT NULL,
    note        VARCHAR(200),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
```

种子数据（`scripts/seed-v3-demo.sql`）：7 个员工（辛西亚 / 斯特拉 / 盖茨 / 萨默 / 奥利维亚 / 艾米丽 / Claude Code）、3 个项目组、4 份模板、初始群公告与消息。

---

## 4. API 契约（v3.0）

### 4.1 员工 / 安置（im-core REST）

| Method | Path | 说明 |
|---|---|---|
| GET | `/api/employees` | 员工名录（含 placement、状态、tags） |
| POST | `/api/employees` | 创建员工并安置：`{name, role, team, persona, soul, platform, model_template_id, channels[], docs[], workspace?, permission?}` → 调 Adapter Host provision → 写 agents + placements → 可选 `channel_id` 加入项目组 |
| GET | `/api/employees/{id}` | 身份名片（含角色文档、灵魂设定、安置信息） |
| PATCH | `/api/employees/{id}` | 编辑基础信息 |
| POST | `/api/employees/{id}/redeploy` | 重新安置 |
| DELETE | `/api/employees/{id}` | 下线（placement 置 offline，从频道移除） |

### 4.2 会话 / 消息

| Method | Path | 说明 |
|---|---|---|
| GET | `/api/conversations` | 项目组 + 私聊列表（含最后一条消息、未读数） |
| POST | `/api/conversations` | 新建项目组：`{name, owner_id, member_ids[], announcement}` |
| GET | `/api/conversations/{id}/messages?limit=50` | 历史消息（meta 里带 route/relay/tool 卡） |
| POST | `/api/conversations/{id}/messages` | `{content}` → 入库并走路由内核 |
| GET / POST | `/api/conversations/{id}/members` | 成员 |
| PATCH | `/api/conversations/{id}` | 改公告 / 群主 等 |

> 现有 WebSocket `/ws` 继续使用：`message` / `subscribe` / `history`；新增下行事件 `agent_event`、`route_info`、`provision_progress`。

### 4.3 督促 / 上下文 / 运维

| Method | Path | 说明 |
|---|---|---|
| PATCH | `/api/conversations/{id}/nudge` | `{enabled, interval}` |
| POST | `/api/conversations/{id}/nudge` | 立即督促一次 |
| POST | `/api/conversations/{id}/context/{op}` | op = compress \| archive \| reset |
| GET | `/api/conversations/{id}/archives` / `GET /api/archives/{id}` | 归档列表 / 下载 markdown |
| GET | `/api/templates?kind=model` | 模型 / 渠道模板 |
| GET / PUT | `/api/core-config` | 读 / 保存（校验 JSON，版本 +1，写版本历史） |
| POST | `/api/ops/restart-gateway` | 重启网关（Adapter Host 下发） |

### 4.4 Adapter Host 契约（`agent-runtime` 新增 `/adapters/...`）

```python
class AgentPlatformAdapter(Protocol):
    name: str                                   # "local_dev" | "openclaw" | "claude_code" ...
    capabilities: set[str]                      # {"chat","provision","events","sessions","ops"}
    async def provision(self, spec: ProvisionSpec) -> Placement: ...
    async def deprovision(self, placement_id: str) -> None: ...
    async def send(self, placement: PlacementRef, envelope: MessageEnvelope) -> None: ...  # 异步：回复经事件回传
    async def context_op(self, placement: PlacementRef, op: str) -> dict: ...
    async def ops(self, placement: PlacementRef, op: str) -> dict: ...
```

- **MessageEnvelope**：`{id, channel_id, from, mentions[], content, routing{reason, group_owner}, context{announcement, recent_messages[]}, created_at}`（字段同原型 + POSITIONING-V3 §7.1）
- **状态事件**（→ Redis `events:agent`）：`{employee_id, placement_id, state: thinking|working|done|error, activity, detail, message_id, ts}`
- 回复回传：`POST {im-core}/api/messages/ingest`（带 `sender_employee_id`、`meta.route/relay`）——im-core 落库 + 广播 + 必要时继续接力

**local-dev 适配器**：`provision` 在 `data/employees/<id>/` 写 `SOUL.md` + 角色文档；`send` 用 DeepSeek Chat API（`DEEPSEEK_API_KEY`）按 SOUL + 最近消息生成回复，走与外部平台一致的"先回事件后回消息"路径。
**openclaw 适配器**：`provision` 调 `openclaw` CLI / 配置目录生成实例并绑定回连通道；`send` 走 OpenClaw 的会话接口。**本机未安装 OpenClaw 时该适配器返回 `unavailable`，前端提示并按 local-dev 运行。**
**claude_code 适配器**：复用 `connector/claude_code_cli.py`（`claude -p - --output-format json --max-turns 4 --permission-mode acceptEdits`，cwd=workspace）。

---

## 5. 路由内核规则（im-core）

1. 人类消息到达 → 解析 @（aliases = 姓名 / 英文名 / handle，大小写不敏感）→ `targets = mentions ∩ 频道员工`。
2. 无 mentions：项目组 → `targets = [owner_id]`（群主兜底）；私聊 → 对方员工；无群主 → 不触发。
3. 触发目标（去重、并发）→ 调 Adapter Host `send(envelope)`，human 消息 `meta.chips` 写路由说明。
4. 员工回复入库后（`sender_type=agent`）→ 若内容里 @ 了其他员工：
   - `depth + 1 > 3` → 写系统消息「⛔ 防环保护：接力深度已达上限 3/3」；不触发；
   - 目标已在 `visited` 中 → 写系统消息跳过；否则继续触发（`meta.chips` 记 `深度 d/3`）。
5. **agent 消息永不触发"全员"**；只按规则 4 接力。
6. 触发链状态：`chain_id, depth, visited` 存内存（单实例）+ 写 `audit_logs`；单频道并发上限 4。
7. 督促：im-core 每秒 tick；对 `nudge_enabled && now - nudge_last_run >= nudge_interval` 的项目组触发群主（普通信封 + `routing.reason="nudge"`）；群主的回复若发现卡住→@ 对应员工；连续无进展（`nudge_checks` 累加未恢复）→ 发系统告警。
8. 上下文操作：`compress` = `context_tokens = max(900, tokens/2)`；`archive` = 生成 markdown 存 `archives`、清空消息、`context_tokens=0`；`reset` = 清空消息 + `context_tokens=0`。

---

## 6. 任务拆分（WBS）

| ID | 任务 | 产出 | 估时 |
|---|---|---|---:|
| **P0-1** | 数据迁移 | `deploy/migrations/02-v3.sql` + `scripts/seed-v3-demo.sql` | 0.3d |
| **P0-2** | 接口契约文档 | `docs/API-V3.md`（§4 细化） | 0.2d |
| **P1-1** | im-core 领域模型 + 仓储 | `domain` / `repository`：Employee / Placement / Conversation 扩展 | 0.5d |
| **P1-2** | 路由内核 + 防环 + 测试 | `service/router.go` + `router_test.go`（@定向 / 群主兜底 / 接力 / 防环 / 私聊） | 0.6d |
| **P1-3** | 督促定时器 | `service/nudge.go` + 测试 | 0.3d |
| **P1-4** | 上下文三档 + 归档 | `service/context_ops.go` + API | 0.3d |
| **P1-5** | 员工 / 安置 API + WS 事件桥 | `handler/employee_handler.go`、`events_bridge.go`、WS `agent_event` | 0.6d |
| **P1-6** | 配置模板 / 核心配置 / ops API | `handler/config_handler.go` | 0.3d |
| **P2-1** | Adapter Host 协议 + 注册表 | `agent-runtime` `/adapters/*` API + `adapter_base.py` | 0.4d |
| **P2-2** | local-dev 适配器（DeepSeek） | `adapters/local_dev.py`（provision / send / 事件） | 0.5d |
| **P2-3** | OpenClaw 适配器 | `adapters/openclaw.py`（chat + provision + 降级） | 0.6d |
| **P2-4** | Claude Code 工人适配器 | `adapters/claude_code.py`（复用 `claude_code_cli`） | 0.3d |
| **P3-1** | 前端骨架 + 设计系统 | `client/web` 迁移原型 token / 布局（rail / sidebar / main / right） | 0.8d |
| **P3-2** | 消息页（路由 / 接力 / 督促 / 上下文 / 斜杠命令 / 群公告） | React 组件 + store + WS | 1.0d |
| **P3-3** | 通讯录 + 向导 + 名片 | 名录、3 步向导、安置动画、名片弹窗 | 0.8d |
| **P3-4** | 龙虾办公室 + 运维弹窗 | 三区 / 底部休闲队列 / 动态 / 配置版本 | 0.6d |
| **P4-1** | 联调 + 端到端验收 | 按 §7 剧本跑通；`scripts/run-v3.sh` 一键启动 | 0.5d |
| **P4-2** | 回归测试 + 文档 | 现有 160 tests 不回归；README/运行说明更新 | 0.3d |

**合计约 7.9 人日**（可按 P0 → P1 → P2 → P3 → P4 顺序推进，每阶段可验收）。

---

## 7. 验收标准（v3.0 剧本，对应原型 9 个场景）

| # | 验收项 | 通过标准 |
|---|---|---|
| 1 | 启动 | `scripts/run-v3.sh` 起 PG/Redis + im-core + adapter-host + web；页面打开为冷色 Aurora 主题 |
| 2 | 通讯录 / 名片 | 点任意卡片（含头像）打开名片：安置端点 / 角色文档 / 灵魂设定；可重新安置 / 下线 / 发消息 |
| 3 | 新建员工 → 安置 | 3 步向导创建 → 真实调用 Adapter provision（local-dev 写目录 / OpenClaw 写实例）→ 员工入库并加入项目组 |
| 4 | 路由 | @ 某人只触发他；不 @ 时群主响应；消息 meta 带路由标签 |
| 5 | Agent 互 @ 接力 | 群主 → 盖茨 → 奥利维亚 → 萨默 逐层触发，深度 3/3 后拦截并提示防环 |
| 6 | 督促 | 开督促后按间隔只唤醒群主；第 2 次能发现卡住员工并唤醒；连续无进展发系统告警 |
| 7 | 上下文三档 | 压缩后 token 减半；归档生成可下载 markdown 并清空；重置需确认 |
| 8 | 斜杠命令 | `/帮助 /压缩上下文 /归档 /重置 /切换模型 /切换技能 /统计用量` 均可用 |
| 9 | 龙虾办公室 | 三区 + 底部休闲队列固定；刚开始忙的置顶第一位（FLIP 动画）；重启网关 / 配置版本化 |
| 10 | 真实 Claude Code | @ClaudeCode 真实调用本机 `claude` CLI，回复带真实 turns / cost / 耗时 |
| 11 | 回归 | 现有 Go / Python 单测不回归（`go test ./internal/... -short`、`pytest tests/`） |

---

## 8. 风险与未决

| 风险 | 应对 |
|---|---|
| 本机未安装 OpenClaw，OpenClaw 适配器无法端到端联调 | v3.0 先以 `local-dev` 适配器验收；OpenClaw 适配器按 CLI 约定实现 + 单元测试，安装后联调 |
| DeepSeek key 调用成本 / 延迟 | 仅 local-dev 适配器使用；设置 max_tokens / 超时；可切换为脚本回退 |
| 现有 `agent-runtime` 改造引发回归 | 新 API 挂在 `/adapters/*` 前缀，不动现有 `/api/think` 等；逐步停用旧路径 |
| 迁移与旧数据兼容 | 全部 `ADD COLUMN IF NOT EXISTS`；旧 agent 默认 `platform='openclaw'`、无 placement 时回退旧 connector 路径 |
| 前端移植工作量大 | 以原型 HTML/CSS/JS 为蓝本逐组件移植；先跑通 P3-2 消息页再补其他 |

---

## 9. 开工顺序

`P0 → P1 → P2 → P3 → P4`。每一步完成后跑对应测试与原型对照；P1-2 / P2-2 完成后即可用 curl 跑通"@ 路由 + 群主兜底 + 接力 + 防环"的接口级演示；P3 完成后进入界面验收。

---

## 10. 进度记录

| 日期 | 完成项 | 说明 |
|---|---|---|
| 2026-12-22 | **P0-1 数据迁移** | `deploy/migrations/02-v3.sql`（agents 扩列 / placements / channels 群主·公告·督促·上下文 / messages.meta / archives / config_templates / core_config + 种子模板） |
| 2026-12-22 | **P1-1（部分）领域模型** | `internal/domain/v3.go`（Employee / Placement / Announcement / ConversationSettings / MessageChip / MessageMeta）；`Message.Meta` 字段 |
| 2026-12-22 | **P1-2 路由内核** | `internal/service/router.go` + `router_test.go`：@提及解析（姓名/英文名/handle/别名，保序去重）、人类消息路由（@定向 / 未@群主兜底 / 私聊直连）、Agent→Agent 接力 + 深度/visited 防环、督促目标、NudgeDue、CompressTokens、ChainRegistry；**24 个新单测通过**，既有 Go 单测无回归，`go vet` 干净 |
| 2026-12-22 | **P1-1 仓储层** | `internal/repository/v3_store.go`：ListEmployees / GetEmployee / CreateEmployee（事务写 agents + placements，确保默认组织）/ UpdateEmployee / TouchPlacement / OfflineEmployee；GetChannelSettings / UpdateChannelSettings / GetChannelName；ListChannelMessages（JOIN 解析发送者名）/ DeleteChannelMessages；CreateArchive / ListArchives / GetArchive |
| 2026-12-22 | **P1-4 上下文三档 + 归档** | `internal/service/v3_conversation.go` + `handler/conversation_v3_handler.go`：`PATCH/GET /api/conversations/{id}/nudge`、`POST /api/conversations/{id}/context/{compress\|archive\|reset}`、`GET /api/conversations/{id}/archives`、`GET /api/archives/{id}`；归档 markdown 生成（`BuildArchiveMarkdown` / `ArchiveFileName` / `FormatTokens`） |
| 2026-12-22 | **P1-5（部分）员工 / 安置 API** | `internal/service/v3_employee.go` + `handler/employee_handler.go`：`GET/POST /api/employees`、`GET/PATCH/DELETE /api/employees/{id}`、`POST /api/employees/{id}/redeploy`；创建即登记安置（默认平台 openclaw、claude_code 视为真实工人、默认端点/头像/别名、可带 channel_id 自动拉群）；main.go 已挂载全部 v3 路由 |
| 2026-12-22 | **测试** | 新增 service 层内存假实现单测（`v3_service_test.go`）+ handler 层 httptest 测试（`v3_handler_test.go`）；**路由 + 服务 + handler 共 54 个新单测 PASS**，全量 im-core 测试无回归，`go build` / `go vet` 干净 |
| 2026-12-22 | **P1-3 督促定时器** | `internal/service/nudge_scheduler.go`（`NudgeScheduler`：`Tick` 扫描到期项目组→记录巡检→交给 `NudgeDispatcher` 下发；`Start` 后台 1s ticker；`NudgeNow` 手动立即督促；`LogNudgeDispatcher` 占位）；仓储 `ListDueNudges`（SQL 侧按 `nudge_enabled` + 间隔筛选）/ `RecordNudgeRun`（last_run + checks+1）；`POST /api/conversations/{id}/nudge`；main.go 在 DB 可用时启动定时器 |
| 2026-12-22 | **P1-5 WS 事件桥** | `internal/service/events_bridge.go`（`NormalizeAgentEvent` 解析 agent-runtime EventBus 消息：`type=agent_event`、`payload.channel_id` 优先 / `channel:<id>:events` 兜底；`EventBridge.Run` 用 `PSubscribe` 订阅 `agent:*:events` + `channel:*:events`）；`Hub.BroadcastEvent` 按频道广播给 WS 客户端；main.go 在 Redis 可用时启动事件桥 |
| 2026-12-22 | **P1-6 配置模板 / 核心配置** | `repository/v3_config_store.go`（`ListConfigTemplates`、`GetCoreConfig`、`SaveCoreConfig` 事务版本号 +1 并写版本历史、`ListCoreConfigVersions`）；`service/v3_config.go`（JSON 对象校验、note 截断 200 字符）；`handler/config_handler.go`：`GET /api/templates?kind=`、`GET/PUT /api/core-config`、`GET /api/core-config/versions`；main.go 挂载路由 |
| 2026-12-22 | **测试（本轮）** | 新增 **29 个单测**（service 24：督促定时器 Tick/NudgeNow/错误隔离、事件桥 Normalize/防误判、配置服务校验与版本；handler 5：POST nudge、模板/核心配置接口、Hub 广播）；全量 **88 个 PASS**，`go build` / `go vet` 干净 |
| 2026-12-22 | **P2-1 Adapter Host 协议 + 注册表** | `src/adapters/base.py`（`AgentPlatformAdapter` 协议：provision / deprovision / send / context_op / ops；`AdapterContext` 注入 emit_event / send_reply；`build_reply` / `make_event` / 信封工具；`AdapterUnavailableError` 等）；`adapters/host.py`（`AdapterHost.handle_post` 路由 `/adapters/{name}/{action}`，`list_adapters`，`from_env()` 注入 Redis 事件发布 + im-core 回复回传）；`grpc_server.py` 挂载 `GET /adapters`、`POST /adapters/*` |
| 2026-12-22 | **P2-2 local_dev 适配器** | `src/adapters/local_dev.py`：provision 在 `data/adapters/employees/<id>/` 写 SOUL.md + 角色文档；send 走注入 `llm_fn` → DeepSeek Chat API（httpx，`DEEPSEEK_API_KEY`）→ 确定性兜底回复；发 thinking / agent_done 事件并回传回复（带 chain meta） |
| 2026-12-22 | **P2-3 OpenClaw 适配器** | `src/adapters/openclaw.py`：HTTP 网关模式（placement.config.base_url / `OPENCLAW_BASE_URL`，POST `{base}/agent/think`，Bearer `OPENCLAW_API_KEY`）；CLI 可用时 provision 写工作区；未安装且未配置网关 → `health_check=False`，provision/send 抛 `AdapterUnavailableError`（Host → 503 + `unavailable:true`）；实测本机列表：`openclaw: available=False` |
| 2026-12-22 | **P2-4 Claude Code 工人适配器** | `src/adapters/claude_code.py`：`claude -p - --output-format json --max-turns N --permission-mode acceptEdits`（prompt 走 stdin，cwd=workspace）；`parse_claude_cli_output` 容错解析；回复 meta `real=true` + `tool_blocks`（turns / cost / 耗时）；runner 可注入便于测试；本机 `claude` CLI 可用 → `available=True` |
| 2026-12-22 | **im-core 回复回传（ingest）** | `POST /api/messages/ingest`（`handler/ingest_handler.go`）：校验 channel_id / sender_id / content / sender_type，构造 `domain.Message`（含 `meta`）交给 Hub 广播（落库 + WS）；`MessageService.PersistMessage` 写入 `messages.meta`，`GetChannelHistory` 读回 meta |
| 2026-12-22 | **测试（P2）** | Python 新增 **26 个适配器/Host 单测**（`tests/test_adapters.py`）：注册表、信封/回复工具、docs 写入、local_dev provision/send（注入 LLM / 兜底 / DeepSeek HTTP / 失败回退）、OpenClaw 不可用与 HTTP 网关、Claude Code 成功/错误/非 JSON/runner 异常、Host 路由与错误码（400/404/501/503）；全量 Python **186 passed, 6 skipped**；Go 新增 5 个 ingest 单测，全量 **93 PASS**，`go build` / `go vet` 干净 |

| 2026-12-22 | **v3 调度接线（im-core）** | `internal/service/v3_dispatcher.go`：`V3Dispatcher.DispatchHumanMessage`（`ResolveHumanMessage` → 查员工/安置 → `HTTPAdapterSender` POST `{ADAPTER_HOST_URL}/adapters/{platform}/send`，信封含 `to_employee / from / content / routing / context / chain`）+ `route_info` 事件；`DispatchAgentMessage`（`ResolveAgentReply` → 接力 / 防环系统消息，接力链快照存 `ChainRegistry.PutForTarget/GetForTarget`，含重启后按 meta 重建的降级）；`DispatchNudge`（群主督促真实下发）；`main.go` 用 v3 路由替换旧的"全员 Think"派发，`NudgeDispatcher` 改为真实下发，`/api/messages/ingest` 挂 `AgentFollowup` 接力；`repository.GetChannelRoutingInfo`；`domain.ChannelRoutingInfo` |
| 2026-12-22 | **测试（调度接线）** | Go 新增 **24 个单测**（dispatcher：@定向 / 群主兜底 / 无主不触发 / 无安置跳过 / 接力 / visited 防环 / 深度 3 拦截 / 无 meta 新链 / 注册表缺失降级 / 督促下发 / 信封构建 / HTTP sender 200·503·不可达 / ChainRegistry target 快照；ingest followup 异步触发）；全量 Go **117 PASS**，`go build` / `go vet` 干净 |

| 2026-12-22 | **P3 前端迁移（React）** | `client/web/src/v3/`：`types.ts` / `api.ts`（v3 REST 客户端，X-User-ID + Authorization）/ `store.ts`（Zustand：员工、频道、消息、设置、归档、route_info、事件流、agentActivity）/ `useV3Socket.ts`（`/ws?user_id=&username=`，重连 + 订阅）/ `icons.tsx` / `ui.tsx` / `ChatView.tsx`（@提及浮层、/ 斜杠命令、接力·防环 chips、tool_blocks、真实 CLI 徽章、督促开关+间隔+立即督促、上下文三档、群公告条）/ `RightPanel.tsx`（公告+文档+上下文用量+归档预览/下载+群主；成员；动态）/ `DirectoryView.tsx` + `modals.tsx`（身份名片 / 三步新建员工向导 / 新建项目组 / 核心配置编辑器+版本历史 / 模型模板 / 归档预览）/ `OfficeView.tsx`（统计块、办公区/对话区、底部休闲 Dock、动态、运维入口）；`App.tsx` 改为挂载 `<V3App/>`；`vite.css` 拷入原型设计系统（`v3.css` + 少量补充）；`index.html` 去掉旧 `text-white` body 类；vite `/api` 代理改为 im-core `:8080` |
| 2026-12-22 | **后端补充** | `PATCH /api/conversations/{id}`（修改群主 / 群公告）+ `ConversationV3Service.UpdateSettings` + 单测；修复 7 个既有前端 TS 报错（`AgentsPage` / `ChatPage`），`npm run build`（tsc -b + vite build）全绿；`npm test` 4 passed |
| 2026-12-22 | **前端验证** | 用临时 REST mock（8080）+ Vite dev（5173）在真实浏览器（Playwright）逐屏检查：消息页 / 通讯录 / 身份名片 / 新建员工向导 / 龙虾办公室 均正常渲染真实 API 数据（WS 未接时自动重连，不崩溃）；控制台无应用异常 |

| 2026-12-22 | **P4-1 安置 provision 联动** | `internal/service/v3_provisioner.go`：`Provisioner` 接口 + `HTTPAdapterSender.Provision`（POST `{ADAPTER_HOST_URL}/adapters/{platform}/provision`；503 → `ErrAdapterUnavailable`）；`EmployeeService.Create / Redeploy` 先调 provision 写工作区（SOUL.md / 角色文档）再用返回值补齐 placement（endpoint / workspace / channels / config / status），失败不落库；handler 把 `ErrAdapterUnavailable` 映射为 503 + `unavailable:"true"`；main.go 注入 `adapterSender`；前端向导对 unavailable 给出「可改选 local_dev」提示 |
| 2026-12-22 | **P4-2 种子数据 + 一键启动** | `scripts/seed-v3-demo.sql`（幂等：默认组织、dev 用户固定 UUID `11111111-…`、7 员工（6 local_dev + Claude Code 真实工人）、placements、2 个项目组含 owner/群公告、成员、3 条带 meta 的初始消息）；`deploy/migrations/02-v3.sql` 增加 `messages_default` DEFAULT 分区（修复原 init 只有 2024-06 分区、无法写入当前时间消息的问题）；`scripts/run-v3.sh`（docker compose 起 infra → psql 应用迁移+种子 → im-core / agent-runtime → vite dev） |
| 2026-12-22 | **P4-3 前端 DEV 用户对齐** | `DEV_USER_ID = 11111111-1111-1111-1111-111111111111`（与种子用户一致）作为未登录时的默认 `X-User-ID` 与 WS `user_id`；`npm run build`（tsc + vite）全绿 |
| 2026-12-22 | **测试（P4 本轮）** | Go 新增 **8 个 provisioner 单测**（Create 调 provision 并补齐 placement / provision 失败不落库 / unavailable 包装 / Redeploy 再 provision / HTTP Provision 200·503·400 / applyProvisionResult 部分字段与 nil 安全）；全量 Go **126 PASS**、Python **186 passed, 6 skipped**、前端 `npm test` 4 passed、`npm run build` 通过，`go build` / `go vet` 干净 |

| 2026-12-23 | **P4 真机端到端联调（通过）** | Docker 启动 PG/Redis（镜像经 `docker.1panel.live` 拉取后 tag 为 `pgvector/pgvector:pg16` / `redis:7-alpine`）；应用迁移 + 种子；启动 im-core(:8080) / agent-runtime Adapter Host(:50051) / vite(:5173)。真实浏览器（Playwright）验证：① UI 加载种子数据 + WS 实时连接；② 发「@辛西亚 …」→ DeepSeek 回复 + 回复里 @盖茨 → 自动接力盖茨回复；③ @ClaudeCode → 本机 claude CLI 真实回复（`真实 CLI` 徽章 + `claude -p · 1 turns · $0.0936 · 0.6s` 工具卡）；④ 「立即督促」→ 系统消息「📋 督促巡检 #1 → 群主 辛西亚」+ 群主巡检回复 + @盖茨 接力；⑤ 不 @ 发消息 → 「路由 · 未 @ → 群主兜底：辛西亚」；⑥ 龙虾办公室实时三区/动态流（有人类对话期间 对话中 3 人、实时动态「开始思考/完成回复/路由」）；⑦ API：`context/compress` 18400→9200；`POST /api/employees`(local_dev) 经 Adapter Host 在 `data/adapters/employees/<id>/` 写出 `SOUL.md` + 角色文档；`POST /api/employees`(openclaw) → 503 + `unavailable:"true"` |
| 2026-12-23 | **联调中发现并修复** | ① `ListDueNudges` SQL：`$1` 需显式 `::timestamptz`（否则报 `timestamp with time zone <= interval`，督促定时器每秒报错）；② 系统消息 `sender_id` 需为 UUID（`messages.sender_id` 为 UUID NOT NULL）→ 防环/督促系统消息改用 `00000000-0000-4000-8000-000000000000`，落库成功；③ 关闭 v2 `AutonomyManager`（每 3 分钟唤醒空闲 Agent 已被 v3 督促取代，且触发旧 `/api/agents` 报错） |

| 2026-12-24 | **P0-1 审批往返（审批流闭环）** | Python `adapters/approval.py`（`ApprovalBroker`：`approval_needed` → 等待 → `approval_granted/denied/timeout`，幂等、超时自动拒绝）；`AdapterHost` 新增 `POST /approvals/{id}`（`grpc_server` 路由 + ThreadingHTTPServer + Adapter 专用事件循环，解决 send 阻塞时审批无法并发的死锁）；Claude Code 适配器默认执行前请求审批（`require_approval` 可配置，拒绝不执行 CLI 并回「操作未获人类批准」）；im-core `POST /api/approvals/{id}`（`handler/approval_handler.go` + `service/approval.go`，404 过期映射）；前端 `ApprovalCard` + store `approvalsByChannel`（needed/granted/denied/timeout 事件）+ 倒计时自动拒绝。真机 E2E：`approval_needed` → im-core 回传拒绝 → `approval_denied` → 拒绝消息落库，第二次回传 404 |
| 2026-12-24 | **P0-2 JWT 鉴权** | 前端 Vite `/api` + `/ws` 代理改走 API Gateway :3000；App 未登录显示 LoginPage；`useV3Socket` 带 token；authStore API 改相对路径；401 自动登出；Gateway `ProxyToIMCore` 注入并覆盖 `X-User-ID`/`X-Username`；种子 dev 用户写入 bcrypt hash（密码 `dev123456`，旧库 placeholder 自动补齐）；`run-v3.sh` 启动 Gateway。验证：未带 token 401、登录得 token、鉴权后员工 7 / 频道 2、伪造 X-User-ID 无效、WS 经 vite→gateway 鉴权握手成功 |
| 2026-12-24 | **P0-3 种子员工灵魂生效** | im-core `BuildDispatchEnvelope` 的 `to_employee` 携带 `soul`；local_dev 在无 SOUL.md 时用信封 soul 作 system prompt 兜底；补 Go/Python 单测 |
| 2026-12-24 | **测试（v3.1 P0）** | Go im-core **133 PASS**、api-gateway 1 PASS、Python **193 passed, 6 skipped**、前端 6 passed + build 通过 |

| 2026-12-24 | **P1 Hermes v3 适配器（真实联调通过）** | 新增 `src/adapters/hermes.py`（注册 `hermes`；健康检查 `which hermes`；provision 写 SOUL.md/角色文档；send 调本机 `hermes chat -q <prompt> -Q --max-turns N`，解析去 ANSI/⚠ 告警噪音 + stderr session_id，回复带 `hermes chat` 工具卡 + `real:true`；员工 soul 注入 prompt；默认执行前走审批往返）。向导新增 Hermes 说明与工作目录。真机 E2E：创建员工→provision 写出 SOUL.md→WS @赫尔墨斯→approval_needed→批准→真实 Hermes CLI 回复「收到」→ingest 落库；全链路 15s。顺带修复事件桥重复广播（EventDeduper，2s 窗口去重）。测试：Python **199 passed, 6 skipped**、Go im-core **134 PASS**、Web 6 passed + build |

| 2026-12-24 | **P1 多员工隔离：Hermes profile 隔离 + OpenClaw 真实联调** | Hermes：`provision` 调 `hermes profile create <name> --clone` 建独立 profile（`~/.hermes/profiles/<name>`，独立配置/记忆/session/skills/SOUL.md），员工 soul 写入 profile SOUL.md，`send` 带 `--profile`；id 幂等。OpenClaw：重装 `openclaw@2026.7.1`（Node 22.23.4-6，`~/.local/bin/openclaw` wrapper）+ `@openclaw/deepseek-provider` 插件 + `~/.openclaw/.env` 有效 key；适配器改为真实 CLI：`openclaw agents add <id> --non-interactive --workspace` + `openclaw models --agent <id> auth paste-api-key --provider deepseek` + `openclaw agent --local --agent <id> --message --json`，一员工一隔离 agent（独立 workspace/agentDir/sessions/auth）；恢复审批默认开启。修复 Redeploy 未应用/持久化 provision 结果（`UpdatePlacement` + PostgresStore SQL + 2 个 fake）。真机验证：2 个 Hermes 员工（不同 profile/SOUL）与 2 个 OpenClaw 员工（不同 agentDir/SOUL/session）均真实回复「收到」并经 ingest 落库。测试：Python **205 passed, 6 skipped**、Go im-core **134 PASS** |

| 2026-12-24 | **P2 审批列表恢复 + 私聊 + 未读数** | 审批：`ApprovalBroker.list_pending()` + Adapter Host `GET /approvals` + im-core `GET /api/approvals?channel_id=` + 前端 `refreshChannelData` 拉取（刷新后恢复审批卡片）。私聊：`POST /api/channels/direct`（`GetOrCreateDirectWithAgent` 幂等查找/创建 direct 频道，名称=员工名），`deploy/migrations/03-unread.sql`（`channel_reads` 表）+ `GET /api/channels` 返回 `unread_count` + `POST /api/channels/{id}/read`；前端左侧拆「项目组 / 私聊」两段、新增「发起私聊」弹窗与未读红点，进入频道 / 当前频道收到员工消息自动已读。真机验证：创建辛西亚私聊（幂等）→ WS 无 @ 消息直连路由 → 回复「收到」→ unread=1 → mark read → 0；Hermes 挂起审批 → GET /api/approvals 能看到 → 拒绝后清空。测试：Python **206 passed, 6 skipped**、Go im-core **137 PASS**、Web 7 passed |

| 2026-12-24 | **P2 收尾：频道列表最新消息预览 + 渠道配置弹窗** | `GET /api/channels` 增加 `last_message / last_message_sender_type / last_message_sender_id / last_message_at`（LATERAL 取最新非系统消息，按最新消息时间排序）；前端 `channelPreview` 统一预览逻辑（已加载消息优先、否则用列表字段）；龙虾办公室「渠道配置」由占位提示改为真实弹窗（展示 `config_templates kind=channel` 模板 + 各渠道员工数）。测试：Web **10 passed**；Go 137 PASS；Python 206 passed,6 skipped |

| 2026-12-24 | **P2 办公室占位收尾：重启网关 / 定时任务做实** | Adapter Host `POST /ops/restart`（`reload_adapters()` 按注册表重实例化适配器，保持 AdapterContext/审批代理）+ im-core `POST /api/ops/restart-gateway`（`OpsHandler` + `HTTPAdapterSender.RestartGateway`）；前端办公室「重启网关」按钮真实调用并 toast/feed；「定时任务」改为实时展示各项目组督促巡检（开/关、间隔、已巡检次数、上次时间）。真机验证：网关返回 `网关已重启（适配器已重载）`，4 个适配器仍可用。测试：Go im-core **140 PASS**、Python **207 passed, 6 skipped**、Web 10 passed |

| 2026-12-24 | **P1/P2 收尾：Codex 适配器 + 审批 DB 持久化 + 成员状态持久化** | Codex：新增 `adapters/codex.py`（`codex exec --json --skip-git-repo-check --sandbox workspace-write --output-last-message <tmp> -`，解析 JSONL thread_id/usage + 文件最终消息；默认审批；前后端平台 `codex` 支持）。本机已装 Codex CLI 0.180.0，但 provider `api.ofox.ai` 网络不可达且 Codex 只支持 Responses API（DeepSeek 不支持），真机 E2E 待 provider 恢复。审批持久化：`04-approvals.sql` `approvals` 表 + `approval_store.py`（save_pending/resolve/expire_pending）；Adapter Host 重启时遗留 pending 自动标 timeout。成员状态持久化：事件桥 `EventToAgentStatus` 映射 THINKING/WORKING/WAITING/IDLE 写回 `agents.status`，前端刷新后兜底显示。真机验证：Hermes pending → DB status=pending / agents.status=WAITING → 拒绝 → DB denied / IDLE；kill + 重启 Adapter Host → 遗留 pending 自动 timeout。测试：Go im-core **141 PASS**、Python **214 passed, 6 skipped**、Web 10 passed |

| 2026-12-24 | **P2 资产层起步：项目组文档库 / 共享工作区** | 新增 `deploy/migrations/05-documents.sql`（`documents` 表 + 绘本相册项目 3 篇种子文档）；im-core `DocumentService` + `PostgreSQL` 仓储 + `DocumentHandler`（`GET/POST /api/documents`、`GET/PUT/DELETE /api/documents/{id}`）；dispatch 信封 `context.documents` 注入（最多 6 篇 / 单篇 2000 字 / 总计 8000 字），local_dev / Claude Code / Hermes / OpenClaw / Codex prompt 均拼接项目文档；前端右侧「群公告 · 文档库」支持新建、编辑、上传 .md/.txt、删除；`ChatView` 公告条文档数改为真实文档数。真机验证：3 篇种子文档 → 新建/更新/读取/删除 → @辛西亚「根据 PRD.md 总结核心功能」回复命中 PRD 内容（上传照片/语音、生成故事与配图、导出 PDF） |

| 2026-12-25 | **P2 评审工作流（平台内自治评审闭环）** | 新增 `06-review-workflow.sql`（文档版本 / 评审工作流 / 评审记录三表）+ `ReviewWorkflowService`（`StartReview` / `HandleAgentReply` / `Get` / `List`；解析 `VERDICT: PASS/REVISE` 与 `## 必改项`，漏写 VERDICT 但有必改项视为 REVISE）；`V3Dispatcher.SendReviewTask` 通过 `context.review` 注入完整文档（≤60k 字符，适配器 `format_review_for_prompt`），`auto_approve` 仅用于平台工作流任务；Ingest 复合 followup：工作流优先消费评审官/作者回复，否则走原 @ 接力；API `POST/GET /api/reviews`、`GET /api/reviews/{id}`；前端文档库「发起评审」弹窗（选文档/作者/评审官/轮次）+ 右侧评审工作流状态列表 + 频道系统消息进度。真机验证：① 短方案 2 轮全自动：赫尔墨斯评审 REVISE 3 条 → 奥丁修订 v2 → 复审 → 达最大轮次升级人类；② 造人法 v0.3 真实评审：新建「数字员工造人法评审」项目组 + 「评审官」Hermes 员工，导入 24,750B 文档，1 轮评审约 84s 输出 1,946 字评审（VERDICT: REVISE，3 条必改项）并升级人类。测试：Go im-core **151 PASS**、Python **217 passed, 6 skipped**、Web 10 passed |

| 2026-12-27 | **fix(v3.1): 持续协作闭环 + 多员工并行 + 常见指令浮层** | ① **回报派活人**：`ResolveAgentReply` 放行 `@ 回当前派活人（chain.RequesterID）`（仍受深度上限约束，MaxRelayHops 3→8），员工完成后 `@ 派活人` 回报会真正唤醒 TA 继续推进（此前被 visited 防环拦掉，群主收不到回报 → 全队停滞）；OpenClaw/Hermes/Claude Code/Codex/local_dev prompt 统一加 `requester_report_hint`（来自同事的任务请 @ 对方汇报）。② **多员工并行**：`DispatchHumanMessage` / `DispatchAgentMessage` 对各目标并行下发（原来同步串行，@多人时一次只跑一个）；同一员工加执行锁串行（防止同一 session 并发写入）；督促巡检在群主忙碌时跳过不叠任务，`main.go` 督促下发改异步不阻塞定时器。③ **督促巡检带实时状态**：督促正文注入频道成员实时状态（IDLE/THINKING/WORKING/WAITING），明确「IDLE≠已完成，有空闲未交付就用 @ 派活；工作中的不要打扰；只有交付物确认产出才回复无需督促」，解决群主凭截止时间回「无需督促」的问题。④ **前端**：`thinking` 改为按频道×员工记录，消息页可同时显示多个正在思考/执行的员工；常见指令等浮层支持点击外部/按 Esc 关闭。测试：Go im-core `go test ./... -short` 全绿（含并发/回报/督促状态新单测 + `-race` 通过）、Python **220 passed, 6 skipped**、Web **12 passed** + build 通过 |

| 2026-12-27 | **fix(v3.1): 系统提示误触发群主兜底 + OpenClaw 空回复回传原始 JSON** | 真机轨迹发现：督促 chip / 防环提示等 system 消息经 `Hub.BroadcastMessage` 被当成「未 @ → 群主兜底」再唤醒群主（日志 3 次 `未 @ → 群主兜底` 均无人类消息）；群主 OpenClaw 对这类提示回 `NO_REPLY` → `payloads: []` → 适配器把原始 CLI JSON 当员工消息落库（两段纯代码）。修复：① `Hub.BroadcastMessage` 与 `V3Dispatcher.DispatchHumanMessage` 只路由 `human` 消息（system/agent 不触发）；② OpenClaw 适配器遇正常退出且 payloads 为空时视为「本轮不回话」，只发 `agent_done` 不再回传原始 JSON；③ 各适配器 prompt 增加协作提示：直接在回复正文 @ 同事即可自动分发，不要用脚本直写数据库/调 ingest（否则重复派活）；④ 接力深度上限提示文案更清晰（8/8 是防死循环刹车，需继续时由人类 @ 或督促开新一轮）。测试：Go im-core 全绿（新增 system 忽略 / Hub 只路由 human 单测）、Python **221 passed, 6 skipped** |

| 2026-12-27 | **feat(v3.1): 结项汇报卡片（结项时给人类一页卡片）** | ① 平台约定（`wrapup_report_hint`，五个适配器 prompt 统一加入）：任务/项目全部交付结项时输出固定格式 `【结项汇报】`（完成 / 做了什么 / 产出位置 / 待你确认的口径·事项 / 待排版内容）；督促巡检文案同步要求「全部交付时不要只回无需督促，按约定输出结项汇报」。② 后端 `POST /api/conversations/{id}/wrapup`（`V3Dispatcher.DispatchWrapUp`，reason=wrapup）+ 前端顶部「结项汇报」按钮 + 并发保护（群主忙碌返回 409 / 系统提示稍后再试）。③ 前端 `reportCardParser.ts` 解析 + `ReportCard.tsx` 卡片渲染（产出位置带复制按钮、待确认高亮、可展开原文），并做单测。真机验证：12:56 触发 2026 年会汇报 → 索菲娅 22s 内输出完整结项汇报（含 3 条待确认 + 5 条待排版）。测试：Go im-core 全绿、Python **221 passed, 6 skipped**、Web **16 passed** + build |

| 2026-12-27 | **feat(v3.1): 工作区文件面板 + 清理演示员工 + @提及只限本群 + 顶部栏精简** | ① **工作区文件面板**：`service/workspace.go` + `handler/workspace_handler.go`：`GET /api/workspaces/{emp}/files?path=`（列目录，目录在前/文件按修改时间倒序）、`GET /api/workspaces/{emp}/file?path=`（文件内容，正确 Content-Type / 下载）、`POST /api/workspaces/{emp}/open`（用本机应用打开 / Finder 显示）；严格限制在 placement.workspace 内（拒绝 `..` 与符号链接逃逸）。前端右侧新增「工作区」tab（`WorkspacePanel.tsx`）：员工选择、目录导航、Markdown 渲染预览、图片预览、PPT 等「用本机打开」/下载。② **删除 6 名 local_dev 演示员工**（辛西亚/斯特拉/盖茨/萨默/奥利维亚/艾米丽：仅聊天、无真实工具与工作区），删除 placements / channel_members / 18 条种子消息；更新 `scripts/seed-v3-demo.sql` 避免重启再次写入（重启后验证仍为 10 名真实员工）。③ **@提及候选只显示当前频道成员**（含群主，`ChatView` 按 `membersByChannel` 过滤；后端路由本来就会忽略非成员 @）。④ **顶部栏精简**：审批/督促合为两枚紧凑 pill（需审批/免审批、督促开关+间隔），「立即督促」「结项汇报」合成动作组，复制对话/压缩/归档/重置收进「⋯ 更多」下拉菜单（点外/ Esc 关闭）。测试：Go im-core 全绿（新增 workspace 服务/handler 单测）、Python 221 passed, 6 skipped、Web 16 passed + build；重启后台验证工作区 API 可列出索菲娅 work/ 产出（真机） |

| 2026-12-27 | **fix(v3.1): 员工回复跨群 @ 不再静默丢弃** | 事故：知识库检索员在「资料室」回复里 `@索菲娅` 同步待办，但索菲娅不是资料室成员 → `ResolveAgentReply` 的成员过滤把它静默丢掉（此前它尝试 OpenClaw 内部跨 agent 直发也被 `tools.agentToAgent` 默认策略 403 拒绝）。修复：① `ResolveAgentReply` 在群/项目组里允许员工 @ 任何员工（跨群接力，目标带该频道上下文并被唤醒），私聊仍只允许本会话成员；人类消息的 @ 仍按频道成员过滤（与前端 @ 选择器一致）；② 适配器协作提示更新：说明群内 @ 跨群同事会由平台路由，禁止用 OpenClaw 跨 agent / sessions_send 直发或脚本直连 ingest；③ 不开启 OpenClaw `tools.agentToAgent`（避免绕过平台总台的路由/审计/防环）。测试：新增跨群 @ / 私聊限制 / dispatcher 跨群投递单测，Go 全绿 + race 通过、Python 221 passed, 6 skipped |

| 2026-12-27 | **feat(v3.1): 目标模式自动收口（群主结项汇报 → 自动关闭督促）** | 针对「睡觉时目标模式跑着跑着停在 8 跳、做完还空转烧钱」：`V3Dispatcher.OnAgentMessage` 在每条员工回复处理前观察——群主输出【结项汇报】时调用 `PostgresStore.AutoStopNudge` 自动关闭该频道督促并广播系统提示「✅ 已收到群主结项汇报 · 自动关闭督促巡检（目标模式收口）」；非群主的结项汇报不误关。配合督促巡检（每 tick 开新链、深度归零、群主忙则跳过）即可实现无人值守长周期任务 + 完成后自动停。测试：Go 新增 OnAgentMessage 单测全绿、Web 16 passed + build、Python 221 passed, 6 skipped |

| 2026-12-28 | **feat(v3.1): 阶段汇报卡片 + Hermes 汇报噪音/轮次上限修复** | 针对问渠阶段汇报「像散文、编号混乱、每轮重复长清单」：① 平台约定 `stage_report_hint` 加入全部适配器 prompt：任务未完成/待确认/被打断时输出固定格式 `【阶段汇报】`（状态 / 本轮进展 / 关键结论·证据 / 下一步 / 需要你决定），要求只写本轮新增、≤12 行、不贴 diff 与完整清单；② 前端 `parseStageReport` + `StageReportCard`（状态徽章按 进行中/待你确认/卡住/已完成 着色，卡片展示 + 查看原文），ChatView 自动识别渲染；③ Hermes `display.inline_diffs=false`（4 个 profile）+ `parse_hermes_cli_output` 清洗 `┊ review diff` 等工具预览行，避免 diff 串进 IM 消息；④ Hermes `max_turns`：问渠 4→16、其余 3 人 4→12（解决「工具轮次用尽、本轮未落盘」反复出现）。测试：Web 18 passed + build、Python 221 passed, 6 skipped；实测 Hermes 写文件后输出无 diff 噪音；平台已重启 |

| 2026-12-28 | **feat(v3.1): DeepSeek Harness（DSH）适配器 + 真机 E2E** | 新增平台 `deepseek_harness`（Go `domain.PlatformDeepSeekHarness` / 前端平台选项 / 创建员工校验并视为真实执行工人 `is_real_worker=true`）；`adapters/deepseek_harness.py`：`dsh --profile headless --json --permission-mode workspace-write --approval-policy never <prompt>`，`parse_dsh_headless_output` 解析 NDJSON（session/text/status/final；未知事件忽略），provision 写 SOUL.md、默认执行前走审批往返（拒绝回「操作未获人类批准」）、未装 CLI 返回 unavailable；会话连续性按（员工×频道）持久化 `sessions.json`（原子写），旧 session 失效自动去 `--session-id` 重试一次；回复带 `dsh headless · session <id>` 工具卡 + `real:true`。真机：① Adapter Host 直连（临时员工 UUID + 默认 require_approval=true）：`GET /api/approvals` 看到 `dsh headless` 待审批 → `POST /api/approvals/{id}` 批准 → 真实 `dsh` 0.2.2-rc.5 回复「收到」，session `session-2cc2bca6-…`，`sessions.json` 落盘；② 正式员工「DSH 分析员」（`POST /api/employees`，不填 workspace → 默认 `data/adapters/deepseek_harness/<id>/workspace`，加入「研究组」）：`@DSH 分析员 只回复：收到` → 回复「收到」落库（`sender_id=员工 ID`、`meta.tool_blocks=[{name:"dsh headless", target:"session session-44fd95cf-…", status:"2.4s"}]`、`real:true`），Redis `agent:<id>:events` / `channel:<id>:events` 收到 `thinking` + `agent_done`，`sessions.json` 记录「研究组 → session」。顺带修复 `scripts/run-v3-daemon.sh`：`set -u` 下 source `~/.zshrc` 会因 `_WORKBUDDY_NODE_BIN` 未定义中断，LaunchAgent 启动的 Adapter Host 拿不到 `DEEPSEEK_API_KEY`（dsh 报 401）；改为 source 期间临时 `set +u`。测试：Python **236 passed, 6 skipped**；Go im-core `go test ./... -short` 全绿；Web **18 passed** + build |

| 2026-12-30 | **spike(v3.1): WorkBuddy 客户端桥接（No-Go）** | 原计划「经 `~/.workbuddy/wbipc/endpoint.json` 的 unix socket + ticket 调 `wb:conversations:*`」不成立：实测 WBIPC 只开放 4 条技能管道（`wb.entitlement` / `wb.request(http.fetch)` / `wb.slidep-telemetry` / `wb.wecom-a2a`），会话 RPC 只在 Electron 主进程 ↔ daemon 的 stdio 通道；无本地 HTTP/WS 会话入口；凭证只在 daemon 内存还原，独立 CLI 认证不可得。郜老师确认「接不进客户端就没有意义」，WorkBuddy 适配器（原 Plan Task 2–5）取消；证据见 `docs/superpowers/spikes/2026-12-28-workbuddy-bridge-spike.md` |
| 2026-12-30 | **调研：Trae CN / TRAE CLI 2.0（未开始开发）** | 已装 `Trae CN 3.4.24` 与 `TRAE SOLO CN`：应用内 `trae-cn`/`code` CLI 只是 VS Code 分支的打开文件入口，AI 能力走原生 `modules/ai-agent/libai_agent.dylib` 内部 AhaIpc，外部无头入口不可用。官方独立 CLI **TRAE CLI 2.0（`traecli`）** 是可行方向：非交互 `traecli exec --json`、`-m/--model`、`--sandbox`、`--ask-for-approval`、`--permission-mode`、`-C/--cd`、`exec resume`、`traecli models --json`、`traecli login status`、`traecli acp serve`；安装脚本 `sh -c "$(curl -fsSL https://trae.cn/trae-cli/install_v2.sh)"`（装到 `~/.local/bin`）。**风险/待验证**：官方文档称仅 TRAE 企业版旗舰版可用，个人版可能在登录/entitlement 失败（第三方报告可用隐藏参数 `traecli --enable personal_user_login login --personal`，不稳）。当前本机未安装 `traecli`；后续开发入口：先安装 → `login status` / `models --json` / 临时目录 `exec --json "只回复两个字：收到"` 验通 → 仿 DSH/Codex 加 `trae_cn` 适配器 |

| 2026-12-31 | **优化：Token 成本复盘与压缩阈值调整** | 复盘 12-23~12-30 用量：开发 Claude Code 约占总估算成本 78%（cache read 为主，长会话上下文 30–77 万）；12-27 平台 OpenClaw 三个长会话 687 次调用/1.37 亿 cache read（约当天 41%）。已实施：① `~/.claude/settings.json` `autoCompactWindow` 900000→250000（约 21.7–23 万触发压缩，新会话生效）；② `~/.openclaw/openclaw.json` `agents.defaults.contextTokens`=100000（约 8 万触发自动压缩，热加载无需重启，validate 通过）。复盘方法、基线、持续优化清单与监控表见 `docs/TOKEN-COST-OPTIMIZATION.md`；后续按周复盘并调参 |

**联调后待办（v3.1）**：
- [x] 审批往返（v3.1 完成，见上）
- [x] 审批列表刷新恢复 + 私聊 + 未读数（v3.1 完成，见上）
- [x] 频道列表最新消息预览 + 渠道配置弹窗（v3.1 完成，见上）
- [x] 办公室重启网关 / 定时任务做实（v3.1 完成，见上）
- [x] 文档库 / 共享工作区（v3.1 完成，见上；资产层起步）
- [ ] 路径级审批 / 工作区边界（未来）：工作区内自动执行，工作区外/删除/外发/超预算才审批；需载体沙箱配置 + 平台工具网关/路径策略（当前仅有频道级 always/off 开关，见 HANDOVER §7.10）
- [x] 评审工作流（v3.1 完成，见上；平台内自治评审闭环）
- [x] Hermes 适配器（v3.1 完成，见上；支持多员工）
- [x] OpenClaw 真实联调（v3.1 完成，见上；支持多员工）
- [x] Codex 适配器（v3.1 完成；真机 E2E 待 provider 恢复）
- [x] DeepSeek Harness（DSH）适配器（v3.1 完成，见上；真机 E2E 通过）
- [x] 审批记录 DB 持久化 + 成员状态持久化（v3.1 完成）
- [ ] 前端「新建项目组」联调确认（PATCH `/api/conversations/{id}` 设 owner/公告已就绪）；成员状态改用最近 agent_event 判断（当前 idle 逻辑够用）
- [x] 开放接口 JWT 鉴权（v3.1 完成，见上；im-core :8080 仍为开发直连端口）
- [ ] Trae CN 员工（TRAE CLI 2.0 `traecli`）：待安装并验证 `login status` / `models --json` / `exec --json`（注意企业版旗舰版套餐限制与个人版隐藏登录参数风险），通过后仿 DSH 加 `trae_cn` 适配器；调研见进度 2026-12-30 行
- [ ] WorkBuddy 员工：已判定 No-Go（客户端无外部会话入口），暂不做；如官方开放 API/CLI 再评估
- [ ] Token 成本持续优化：按 `docs/TOKEN-COST-OPTIMIZATION.md` 每周复盘用量、观察压缩阈值（Claude autoCompactWindow 250000 / OpenClaw contextTokens 100000）并调参、控制长会话与督促/子代理开销
