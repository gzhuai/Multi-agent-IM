# v3.0 交接文档 —— 在新电脑上测试

> 日期：2026-12-23
> 版本：v3.0-alpha（"AI 版飞书"最小闭环，真机端到端已验证）
> 关联：[POSITIONING-V3.md](POSITIONING-V3.md) · [V3-WORK-ORDER.md](V3-WORK-ORDER.md) · [demos/v31-prototype](../demos/v31-prototype/)

---

## 0. 先看这个：现在到底是什么状态

| 部分 | 状态 | 说明 |
|---|---|---|
| 平台内核（IM / 路由 / 群主兜底 / 接力防环 / 督促 / 上下文三档 / 归档 / 配置 / 事件桥） | ✅ 真实可用 | Go im-core + PostgreSQL + Redis，133 个单测 + 真机验证 |
| **审批往返（v3.1）** | ✅ 真实可用 | `approval_needed` → 前端 ApprovalCard → `POST /api/approvals/{id}` → Adapter Host 唤醒；Claude Code 默认执行前需人类批准（拒绝/超时自动取消，不执行 CLI） |
| **JWT 鉴权（v3.1）** | ✅ 真实可用 | 前端经 Vite 代理走 API Gateway（:3000）JWT；Gateway 覆盖伪造身份头；未登录 401，登录页 dev / dev123456 |
| 前端（消息 / 通讯录 / 安置向导 / 身份名片 / 龙虾办公室 / 核心配置） | ✅ 真实可用 | `client/web` React，`src/v3/` 下；build 全绿 |
| **文档库 / 共享工作区（v3.1）** | ✅ 真实可用 | `documents` 表（`05-documents.sql`，含 3 篇种子文档）+ `GET/POST /api/documents`、`GET/PUT/DELETE /api/documents/{id}`；右侧群公告「文档库」新建/编辑/上传 .md/.txt/删除；文档内容自动注入每次对话的 `context.documents`（所有适配器 prompt 可见） |
| **评审工作流（v3.1）** | ✅ 真实可用 | `06-review-workflow.sql`（`document_versions` / `review_workflows` / `document_reviews`）+ `ReviewWorkflowService`：`评审官读冻结版本 → VERDICT: PASS/REVISE → 必改则转作者修订成新版本 → 复审 → 通过/达最大轮次升级人类`；适配器 `context.review` 注入完整文档（≤60k 字符）；前端文档库「发起评审」弹窗 + 评审工作流列表；真机试跑见下 |
| **Claude Code** 员工 | ✅ **真连上** | `claude_code` 适配器调本机 `claude` CLI（headless），真实执行、真实计费/turns |
| **local_dev** 员工（本地替身） | ✅ 真实运行 | DeepSeek API 真实生成回复（**不是** OpenClaw/Hermes）；仅对话+人格，无工具 |
| **OpenClaw（v3.1）** | ✅ **真连上（可多员工）** | `openclaw` 适配器（CLI 模式）：provision 调 `openclaw agents add <id> --non-interactive --workspace <dir>` 创建隔离 agent（独立 workspace/agentDir/sessions/auth，`~/.openclaw/agents/<id>`），并用 `openclaw models --agent <id> auth paste-api-key` 写该 agent 的 DeepSeek 鉴权；send 用 `openclaw agent --local --agent <id> --message <prompt> --json`；默认执行前需人类审批 |
| **Codex（v3.1）** | 🟡 适配器已接入 / 真机 E2E 待 provider | `codex` 适配器调本机 `codex exec --json --skip-git-repo-check --sandbox workspace-write --output-last-message <tmp> -`，默认需审批；CLI 已安装（0.180.0，`~/.local/bin/codex`）；本机 provider `api.ofox.ai` 网络不可达且 Codex 只支持 Responses API，故真机回复待 provider 恢复后验证（单测覆盖解析/审批/拒绝） |
| **Hermes（v3.1）** | ✅ **真连上（可多员工）** | `hermes` 适配器一员工一 profile：provision 调 `hermes profile create <name> --clone`（独立配置/记忆/session/skills/SOUL.md，`~/.hermes/profiles/<name>`），send 用 `hermes --profile <name> chat -q <prompt> -Q`；默认执行前需人类审批 |
| **DeepSeek Harness（DSH，v3.1）** | ✅ **真连上** | `deepseek_harness` 适配器调本机 `dsh --profile headless --json --permission-mode workspace-write --approval-policy never <prompt>`（CLI 0.2.2-rc.5，`/Applications/DeepSeek Harness.app/.../dsh`）；provision 写 `SOUL.md`，默认执行前需人类审批；会话按（员工×频道）持久化在 `data/adapters/deepseek_harness/<id>/sessions.json`（旧 session 失效自动重试一次）；回复带 `dsh headless · session <id>` 工具卡 |
| Grok Bot / Antigravity / Trae / WorkBuddy | ❌ 未开始 | |

**不是预设剧本**：只有种子数据（7 个员工、2 个项目组、3 条初始消息）是预置的；之后的消息路由、DeepSeek 生成回复、回复里 @ 了谁就触发下一跳接力、Claude Code 执行，全部是真实的（Adapter Host 日志可见 `POST https://api.deepseek.com/chat/completions 200 OK` / `claude -p` 用量）。

---

## 1. 新电脑需要准备什么

| 依赖 | 版本 | 用途 |
|---|---|---|
| Git | 任意 | 拉代码 |
| Docker Desktop | 运行中 | PostgreSQL 16 (pgvector) + Redis 7 |
| Go | 1.23+（本机 1.26.4） | im-core |
| Python | 3.12+（本机 3.14） | agent-runtime（Adapter Host） |
| Node.js | 20+ | 前端 dev |
| Claude Code CLI | 已安装并登录（`claude --version`） | 只有测「真实 Claude Code 员工」才需要 |
| Hermes Agent CLI | 已安装（`hermes --version`，本机 v0.18.0，已配置 provider） | 测「真实 Hermes 员工」才需要 |
| OpenClaw CLI | 已安装（`openclaw --version`，本机 2026.7.1，需 Node ≥22.22.3；wrapper 在 `~/.local/bin/openclaw`；已装 `@openclaw/deepseek-provider` 插件并配置 `~/.openclaw/.env` 的 `DEEPSEEK_API_KEY`） | 测「真实 OpenClaw 员工」才需要 |
| DeepSeek Harness CLI | 已安装（`/Applications/DeepSeek Harness.app/Contents/Resources/runtime/cli/bin/dsh --version`，本机 0.2.2-rc.5；鉴权走进程环境变量 `DEEPSEEK_API_KEY`，LaunchAgent 由 `scripts/run-v3-daemon.sh` source `~/.zshrc` 注入） | 测「真实 DeepSeek Harness 员工」才需要 |
| DeepSeek API Key | — | local_dev 员工生成回复用（在 `.env` 里配置） |

### 1.1 拉代码

```bash
git clone https://github.com/gzhuai/Multi-agent-IM.git
cd Multi-agent-IM
git log --oneline -5   # 应看到 v3.0 相关提交
```

### 1.2 环境变量（`.env` 不进 Git，需手动创建/拷贝）

从旧电脑把 `D:/projects/Multi-agent-IM/.env` 拷过去（或参考 `.env.example` 新建）。v3 关键项：

```ini
DEEPSEEK_API_KEY=sk-xxxx          # ★ local_dev 员工必须；没有会退化为固定兜底回复
# 其它保持默认即可：DB_HOST=localhost DB_PORT=5432 DB_USER=maim DB_NAME=multiagent
# REDIS_HOST=localhost REDIS_PORT=6379  SERVER_PORT=8080  GRPC_PORT=50051
```

- `ANTHROPIC_API_KEY` 可以是占位符 —— Claude Code 员工走的是本机 `claude` CLI 自己的登录态
- `claude` CLI 确认：`claude --version` 能出版本号；没登录过就先 `claude` 登录一次

### 1.3 安装依赖（首次）

```bash
cd server/agent-runtime && pip install -e ".[test]" && cd ../..
cd client/web && npm install && cd ../..
```

### 1.4 Docker 镜像（重要坑）

本机的 Docker 镜像源 `docker.m.daocloud.io` 的 blob 下载会失败。如果 `docker compose up` 拉不动镜像，改用 1panel 镜像站拉取后打 tag：

```bash
docker pull docker.1panel.live/pgvector/pgvector:pg16 && docker tag docker.1panel.live/pgvector/pgvector:pg16 pgvector/pgvector:pg16
docker pull docker.1panel.live/library/redis:7-alpine && docker tag docker.1panel.live/library/redis:7-alpine redis:7-alpine
```

> 本轮不需要 MinIO（`run-v3.sh` 只起 postgres + redis）。

---

## 2. 一键启动

```bash
bash scripts/run-v3.sh
```

脚本依次做：
1. `docker compose -f deploy/docker-compose.dev.yml up -d postgres redis`（首次会自动跑 `01-init-db.sql` 建基础表）
2. 等 `maim-postgres` 就绪
3. 应用 `deploy/migrations/02-v3.sql`（v3 扩列/新表 + `messages_default` 分区）
4. 应用 `scripts/seed-v3-demo.sql`（7 员工 / 2 项目组 / 群主 / 群公告 / 3 条初始消息；幂等）
5. 后台起 im-core（`:8080`）、API Gateway（`:3000`）与 agent-runtime / Adapter Host（`:50051`，`IM_CORE_URL=http://localhost:8080`）
6. 前台起前端（`:5173`）

**打开 http://localhost:5173**，用种子账号 **`dev` / `dev123456`** 登录（未登录会停在登录页；所有 /api 与 /ws 请求经 Vite 代理到 API Gateway，带 JWT）。登录后是同一位种子用户 `dev / 你 · CEO`（UUID `11111111-1111-1111-1111-111111111111`）。

### 手动分步启动（脚本不顺手时）

```bash
docker compose -f deploy/docker-compose.dev.yml up -d postgres redis
# 等 pg 就绪后：
docker exec -i maim-postgres psql -U maim -d multiagent -v ON_ERROR_STOP=1 < deploy/migrations/02-v3.sql
docker exec -i maim-postgres psql -U maim -d multiagent -v ON_ERROR_STOP=1 < scripts/seed-v3-demo.sql
# 四个终端：
cd server/im-core && go run ./cmd/server/main.go
cd server/api-gateway && go run ./cmd/server/main.go
cd server/agent-runtime && IM_CORE_URL=http://localhost:8080 python -m agent_runtime.app
cd client/web && npm run dev
```

> 在 Git Bash 里执行 `psql ... < file` 正常；建议用 Git Bash 跑 `run-v3.sh`。

---

## 3. 测试剧本（10 步，约 10 分钟）

| # | 操作 | 预期 |
|---|---|---|
| 1 | 打开 http://localhost:5173 | 左侧「绘本相册项目 / 快速研发小组」；主区 3 条种子消息；右上群主「辛西亚」；公告 3 份文档；上下文 18.4k；左下「实时连接中」 |
| 2 | 输入 `@辛西亚 请用一句话同步一下当前项目进度` 回车 | 路由标签「@定向触发：辛西亚」；几秒后辛西亚用 DeepSeek 回复；**若回复里 @ 了盖茨，会自动触发盖茨接力回复**（这是真接力，不是脚本） |
| 3 | 输入 `@ClaudeCode 只回复四个字：收到确认` | 路由指向 Claude Code；**先弹出审批卡片**（高风险操作需人类确认）：点「✅ 批准」后执行，回复带 `真实 CLI` 徽章 + 工具卡 `claude -p · N turns · $x · 耗时`；点「❌ 拒绝」则不执行 CLI，频道里回一条「操作未获人类批准」 |
| 4 | 点右上「立即督促」 | 系统消息「📋 督促巡检 #N → 群主 辛西亚」+ 群主巡检回复（可能再接力 @ 别人）；「督促」开关 / 间隔（5 分钟等）可改 |
| 5 | 不发 @，直接发 `大家同步一下当前项目进度` | 路由标签「未 @ → 群主兜底：辛西亚」，只有群主响应 |
| 6 | 左侧切到「通讯录」→ 点任意卡片 | 弹出身份名片：安置平台 / 端点 / 工作目录 / 渠道 / 灵魂设定 / 角色文档；可「重新安置」「下线」 |
| 7 | 通讯录「新建员工」：3 步向导（选 `local_dev`，填昵称/岗位）→ 创建并安置 | 成功页；`server/agent-runtime/data/adapters/employees/<新员工UUID>/SOUL.md` 与「角色设定.md」被真实写出；@新员工 对话（会按 SOUL.md 人设回答） |
| 8 | 再新建一个员工，安置平台选 `OpenClaw` | 报错 `503 … adapter unavailable: OpenClaw 未安装…`（预期；提示可改选 local_dev） |
| 9 | 右上「压缩」→ token 减半；「归档」→ 生成 markdown（右侧「公告」里可预览/下载），消息清空；「重置」→ 清空；输入框打 `/` 看斜杠命令 | 逐项生效；`/帮助` `/统计用量` 等会在频道里回系统提示 |
| 10 | 左侧「龙虾办公室」 | 在线员工 / 工作中 / 对话中 / 休息中统计；对话区显示刚回复过的员工（带光环）；实时动态流；运维里的「核心配置」可编辑 JSON、校验、保存新版本（v1→v2…）|
| 11 | 左侧「新建项目组」→ 填名称/选群主（辛西亚）/勾成员 → 创建 | 新频道出现在左侧并选中；@ 成员能看到路由 |

### 怎么确认“不是剧本”
- 随便问一句不在任何模板里的问题（例如 `@辛西亚 用一句话解释量子纠缠`），看她现场回答
- 看 Adapter Host 终端日志：`POST https://api.deepseek.com/chat/completions 200 OK` / `POST /adapters/claude_code/send`
- 看 im-core 终端日志：`v3 route (…): @定向触发：…` / `未 @ → 群主兜底：…`
- 查数据库：
  ```bash
  docker exec maim-postgres psql -U maim -d multiagent -c "SELECT sender_type, left(content->>'body', 50) FROM messages ORDER BY created_at DESC LIMIT 10;"
  ```

---

## 4. 服务 / 端口 / 数据速查

| 组件 | 地址 | 备注 |
|---|---|---|
| 前端 | http://localhost:5173 | Vite dev；`/api` 与 `/ws` 代理到 API Gateway:3000（JWT 鉴权） |
| API Gateway (Go) | http://localhost:3000 | `/api/auth/login` 签发 JWT；其余 `/api/*` 与 `/ws` 校验后反代 im-core，并覆盖 `X-User-ID` |
| im-core (Go) | http://localhost:8080 | v3 REST + `/ws` WebSocket；`/health`（仅本机开发直连，外部访问走 Gateway） |
| Adapter Host (agent-runtime) | http://localhost:50051 | `GET /adapters`、`POST /adapters/{name}/{action}` |
| PostgreSQL | localhost:5432 | 用户 `maim` / 库 `multiagent`（容器名 `maim-postgres`） |
| Redis | localhost:6379 | 事件总线 `agent:*:events` / `channel:*:events`（容器名 `maim-redis`） |

**v3 关键接口**（前端经 Gateway :3000 带 JWT；im-core :8080 为开发直连，带 `X-User-ID`）：

```
POST   /api/auth/login              （Gateway；种子账号 dev / dev123456 → token）
GET    /api/employees              POST /api/employees              GET/PATCH/DELETE /api/employees/{id}
POST   /api/employees/{id}/redeploy
GET    /api/channels?user_id=      POST /api/channels               GET /api/channels/{id}/members  POST …/members
GET    /api/messages?channel_id=
GET/PATCH/POST /api/conversations/{id}/nudge   （POST = 立即督促）
PATCH  /api/conversations/{id}     （改群主 / 群公告）
POST   /api/conversations/{id}/context/{compress|archive|reset}
GET    /api/conversations/{id}/archives     GET /api/archives/{id}
GET    /api/templates?kind=model   GET/PUT /api/core-config         GET /api/core-config/versions
POST   /api/messages/ingest        （Adapter Host 回传员工回复，带 meta.chain_id/depth）
POST   /api/channels/direct        {"agent_id":"…"} → 获取/创建私聊频道（幂等）
POST   /api/channels/{id}/read     标记当前用户在该频道已读（GET /api/channels 返回 unread_count）
GET    /api/approvals?channel_id=  当前挂起审批列表（前端刷新后恢复审批卡片）
POST   /api/approvals/{approval_id}  {"approved":true|false,"comment":"…"} → Adapter Host POST /approvals/{id}
POST   /api/ops/restart-gateway     重载 Adapter Host 适配器（办公室「重启网关」）
GET    /api/documents?channel_id=   列出频道文档（含内容）
POST   /api/documents               {channel_id,name,content} 新建文档
GET/PUT/DELETE /api/documents/{id}  读取 / 更新 / 删除文档
POST   /api/reviews                启动方案评审 {"channel_id","document_id","author_id","reviewer_id","max_rounds"}
GET    /api/reviews?channel_id=    列出频道评审工作流
GET    /api/reviews/{id}           单个工作流详情（含评审记录）
```

**Reset 数据**（清空库重新初始化）：

```bash
docker compose -f deploy/docker-compose.dev.yml down -v
bash scripts/run-v3.sh
```

---

## 5. 代码地图（看哪里）

```
docs/
  POSITIONING-V3.md            # 产品定位 v3.1（核心基准）
  V3-WORK-ORDER.md             # v3.0 工程单 + §10 进度记录（到真机联调）
  HANDOVER.md                  # 本文件
demos/v31-prototype/           # 独立可交互原型（纯静态 + server.py 调真实 claude CLI，:8137）
deploy/migrations/02-v3.sql    # v3 数据模型迁移（employees 扩列 / placements / channels 设置 / messages.meta / archives / config_templates / core_config / messages_default 分区）
scripts/seed-v3-demo.sql       # 演示种子（7 员工 / 2 项目组 / 群主 / 群公告 / 初始消息）
scripts/run-v3.sh              # 一键启动

server/im-core/                # Go：IM 核心 + v3 路由内核
  internal/domain/v3.go        # Employee / Placement / ConversationSettings / MessageMeta / Archive / ConfigTemplate …
  internal/service/router.go   # 路由内核：@提及解析 / 人类消息路由 / 接力+防环 / NudgeDue / CompressTokens
  internal/service/v3_dispatcher.go  # 调度接线：信封构建 / 调 Adapter Host / 接力 / 督促 / 系统消息
  internal/service/v3_employee.go    # 员工 CRUD + provision 联动 + redeploy/offline
  internal/service/v3_provisioner.go # HTTPAdapterSender.Provision（/adapters/{platform}/provision）
  internal/handler/document_handler.go + service/document.go + repository/v3_document_store.go  # 文档库
  internal/service/v3_conversation.go# 督促设置 / 上下文三档 / 归档 markdown
  internal/service/v3_config.go      # 模板库 / 核心配置（版本化 + 校验）
  internal/service/nudge_scheduler.go# 督促定时器（只唤醒群主）
  internal/service/events_bridge.go  # Redis agent_event → WebSocket
  internal/repository/v3_store.go / v3_config_store.go  # 仓储 SQL
  internal/handler/{employee,conversation_v3,config,ingest}_handler.go  # HTTP API
  cmd/server/main.go           # 装配：hub + dispatcher + nudge + events bridge + 路由

server/agent-runtime/          # Python：Adapter Host
  src/adapters/base.py         # 适配器协议 + 注册表 + 信封/回复工具
  src/adapters/host.py         # AdapterHost：/adapters/* 路由、Redis 事件发布、回传 im-core ingest
  src/adapters/local_dev.py    # 本地调试适配器（DeepSeek；写 SOUL.md）
  src/adapters/openclaw.py     # OpenClaw 适配器（openclaw agents add + agent --local；一员工一隔离 agent）
  src/adapters/claude_code.py  # Claude Code 工人适配器（claude -p CLI，真实执行）
  src/adapters/hermes.py       # Hermes 适配器（hermes chat -q CLI，真实执行，默认需审批）
  src/adapters/codex.py        # Codex 适配器（codex exec --json，默认需审批）
  src/adapters/deepseek_harness.py # DeepSeek Harness 适配器（dsh --profile headless --json；按频道续 session，默认需审批）
  src/adapters/approval_store.py # 审批记录 DB 持久化（approvals 表）
  src/adapters/docs.py         # 写 SOUL.md / 角色文档
  src/api/grpc_server.py       # 挂载 /adapters 路由（+ 旧 v2 接口保留）
  tests/test_adapters.py       # 26 个适配器单测

client/web/src/v3/             # 前端（React + Zustand，设计系统复用原型 v3.css）
  V3App.tsx / ChatView.tsx / RightPanel.tsx / DirectoryView.tsx / OfficeView.tsx
  modals.tsx (身份名片 / 新建员工向导 / 新建项目组 / 核心配置 / 模型模板 / 归档预览)
  store.ts / api.ts / useV3Socket.ts / types.ts / icons.tsx / ui.tsx
```

---

## 6. 测试命令

```bash
# Go（im-core）
cd server/im-core && go test ./internal/... -short -count=1 && go vet ./...
# 预期：全部 ok（133 PASS）

# Go（api-gateway）
cd server/api-gateway && go test ./... -count=1 && go vet ./...
# 预期：全部 ok（1 PASS）

# Python（agent-runtime）
cd server/agent-runtime && python -m pytest tests/ -q
# 预期：236 passed, 6 skipped

# 前端
cd client/web && npm test && npm run build
# 预期：18 passed；build 通过
```

---

## 7. 已知限制 / 待办（v3.1）

1. **OpenClaw 已真连（v3.1）**：CLI 模式一员工一隔离 agent；LaunchAgent 服务已修复（2026-12-24 跑过 `openclaw gateway install --force`，现指向 Node 22.23.4-6，gateway 运行中 pid 13025 / 127.0.0.1:18789）；适配器用 `--local` 不依赖 gateway 进程
2. **Hermes 已真连（v3.1）**：一员工一 profile（`hermes profile create --clone` + `--profile` 调用）；每次回复为新 session，上下文靠信封 recent_messages 拼入 prompt；默认执行前需人类审批（`placement.config.require_approval=false` 或 `HERMES_REQUIRE_APPROVAL=0` 可关）
3. **审批往返已实现（v3.1）**：内存 pending futures 仍是实时决策来源；每次审批（pending→approved/denied/timeout）持久化到 PostgreSQL `approvals` 表（`04-approvals.sql` + `adapters/approval_store.py`）；Adapter Host 重启时遗留 pending 自动标记 timeout；`GET /api/approvals` 刷新恢复卡片；Claude Code / Hermes / OpenClaw / Codex / DeepSeek Harness 默认执行前需审批（`placement.config.require_approval=false` 或各自 `*_REQUIRE_APPROVAL=0` 可关）
4. **鉴权已接入（v3.1）**：前端 → Vite 代理 → API Gateway JWT；im-core :8080 仍为开发直连端口，仅应监听本机/内网
5. **私聊 + 未读数已实现（v3.1）**：左侧「发起私聊」→ `POST /api/channels/direct`（幂等），私聊无需 @ 直连对方员工；`GET /api/channels` 返回 `unread_count` 与 `last_message` / `last_message_sender_*` / `last_message_at`，进入频道 / 新消息到达自动 `POST /api/channels/{id}/read`；侧栏所有频道都显示最新消息预览
6. **办公室运维已做实（v3.1）**：「重启网关」→ `POST /api/ops/restart-gateway`（Adapter Host 适配器重载）；「渠道配置」→ 真实渠道模板弹窗；「定时任务」→ 实时展示各项目组督促巡检开关/间隔/已巡检次数/上次时间
7. **种子员工 SOUL.md 仍不在磁盘**，但 local_dev 已改为在无 SOUL.md 时用信封携带的 `to_employee.soul` 兜底生效；通过向导/API 新建的员工仍会写出真实 SOUL.md
8. **local_dev 无工具调用/技能**：只有对话人格 + 上下文（最近消息），不等同于 OpenClaw/Hermes 的完整员工

9. **成员状态持久化（v3.1）**：事件桥把 `thinking/tool_executing/approval_needed/agent_done` 映射为 `THINKING/WORKING/WAITING/IDLE` 写回 `agents.status`；前端刷新后以员工状态兜底显示（实时仍优先 agent_event）。
10. **路径级审批 / 工作区边界（未来待解决）**：当前审批为「频道级 always/off（`PATCH /api/conversations/{id}/approval`）+ 适配器整轮任务级」；无法在平台层看到外部 CLI 具体读写了哪些路径。目标：工作区内自动执行；工作区外 / 删除 / 外发 / 超预算才审批。实现路径：① 先按载体开沙箱/工作区限制（Codex `--sandbox workspace-write` 已带、OpenClaw `tools.fs.workspaceOnly` / `agents.defaults.sandbox`、Claude Code / Hermes 各自权限配置）；② 建平台级工具网关（MCP/代理）统一拦截文件与命令调用，按路径策略自动/审批，并给员工名片加审批策略配置。
11. **评审工作流限制（v3.1）**：同一频道同时只消费最新活跃工作流（`FindActiveReviewWorkflow`）；平台发起的工作流任务带 `context.review.auto_approve=true`，跳过适配器级人工审批（文档评审/修订属低风险自动任务；普通用户消息仍走审批）；评审官回复直接以 agent 消息形式可见，结构化结论另存 `document_reviews`。
12. **DeepSeek Harness（DSH）已真连（v3.1）**：`deepseek_harness` 适配器一员工一默认工作区（不填 `placement.workspace` 时用 `data/adapters/deepseek_harness/<id>/workspace`，后续可改指向独立目录）；会话按（员工×频道）持久化 `sessions.json`（旧 session 失效自动重试一次）；回复工具卡 `dsh headless · session <id>`；dsh 鉴权读进程环境 `DEEPSEEK_API_KEY` —— LaunchAgent 由 `scripts/run-v3-daemon.sh` source `~/.zshrc` 注入（source 期间临时关 `set -u`，否则 `_WORKBUDDY_NODE_BIN` 未定义会中断、后面的 key 导出丢失导致 dsh 401）。当前「研究组」频道审批模式为 `off`，故该频道内免审批；默认 `require_approval=true` 的审批往返（`GET /api/approvals` → `POST /api/approvals/{id}` → 真实 dsh 执行）已在直连 smoke 真机验证。

---

## 8. 故障排查

| 现象 | 排查 |
|---|---|
| `docker compose up` 拉镜像失败（EOF/403） | 见 §1.4 用 `docker.1panel.live` 拉取并 tag |
| 前端打开显示「还没有可用的项目组」 | ① 种子 SQL 是否执行；② 是否用 dev 用户 UUID `11111111-…` 查频道（`curl 'localhost:8080/api/channels?user_id=11111111-1111-1111-1111-111111111111'`）；③ 看 im-core 是否连上 PG（日志 `PostgreSQL connected`） |
| 左下角一直「连接中…」/ WebSocket 未连接 | `/ws` 代理需走 vite → 8080；检查 im-core 是否在 8080 监听；浏览器 `ws://localhost:5173/ws?user_id=…` 是否能握手 |
| 发消息没有回复 | ① im-core 日志有无 `v3 route (…): @定向触发/群主兜底`；② Adapter Host 日志有无 `POST /adapters/{platform}/send`；③ 频道是否设了 `owner_id`、目标员工是否有 placement；④ Redis 没起会导致事件流没有但回复仍应能落库 |
| DeepSeek 报 401/超时 | `.env` 的 `DEEPSEEK_API_KEY`；local_dev 失败会退化成一个固定兜底回复（日志有 `local_dev generate failed`） |
| DeepSeek Harness（dsh）报 401 `api key … invalid` | 检查 Adapter Host 进程是否有 `DEEPSEEK_API_KEY`：LaunchAgent 走 `scripts/run-v3-daemon.sh`（source `~/.zshrc`）；`.env` 里是占位符，只在进程环境没有该变量时才会被 `load_dotenv` 采用 |
| `@ClaudeCode` 回复报错「claude CLI 未找到」 | 新机器要装 Claude Code CLI 并登录：`claude --version`；`claude` 交互登录一次 |
| OpenClaw 创建员工报 503 | 预期行为（未安装）；等装了 OpenClaw 并配好 `OPENCLAW_BASE_URL` 再测 |
| 端口被占 | 5173（前端）/ 8080（im-core）/ 50051（Adapter Host）/ 5432 / 6379；先停掉旧进程 |
| 想从头再来 | `docker compose -f deploy/docker-compose.dev.yml down -v` 后重跑 `bash scripts/run-v3.sh` |
