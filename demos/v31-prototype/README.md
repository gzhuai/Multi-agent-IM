# Deep Thinker · AI 原生 IM —— v3.1 独立可交互原型

这是 [POSITIONING-V3.md](../../docs/POSITIONING-V3.md)（v3.1）的**可交互原型**：一个"AI 版飞书"的关键交互演示。

- 不依赖现有仓库的 `im-core` / `agent-runtime` / 前端代码，纯静态页面 + 一个 Python 小服务
- 数据全部在内存里（刷新 / 点「重置 Demo」即回到初始状态）
- 外部员工（OpenClaw 🦞 / Hermes 🔮）是**脚本化模拟**；Claude Code ⚡ 是**真实调用本机 `claude` CLI**

## 启动

```bash
cd demos/v31-prototype
python server.py            # 默认 http://localhost:8137
# 也可以：python server.py --port 9000
```

打开 **http://localhost:8137**（建议桌面浏览器全屏，宽度 ≥ 1280px）。

- 需要 Python 3.10+（只用标准库）
- 真实 Claude Code 员工需要本机 `claude` CLI 可用（`claude --version`）；没装也能演示其余全部功能
- 一定要通过 `python server.py` 访问，不要直接双击 `index.html`（真实 Claude Code 调用依赖 `/api/claude-code`）

## 演示剧本（点击左下角 📖 或左侧栏底部按钮可随时查看）

| # | 场景 | 怎么玩 | 能看到什么 |
|---|---|---|---|
| 1 | 通讯录 · 员工名片 | 左侧 `通讯录` → 点任意卡片 | 带平台徽章的员工名片（OpenClaw / Hermes / 工人）、安置端点、角色配置文档、灵魂设定；支持重新安置 / 下线 / 发消息 |
| 2 | 新建员工 + 安置 | 通讯录右上角 `新建员工` → 三步向导 → `创建并安置` | 选头像 / 昵称 / 岗位 / 职能 → 选平台（OpenClaw / Hermes / Claude Code）与模型模板 → 角色文档 + 灵魂设定 → 安置动画 → 成功页 + 自动加入项目组并打招呼 |
| 3 | 群主与路由 | 消息页顶部快捷条 `不 @ → 试试群主兜底 + 接力`，或在输入框里 @ 某人 / 不 @ 直接发 | 发消息上方的「路由」标签：`@定向触发` 或 `未 @ → 群主兜底`；只有被 @ 的（或群主）响应 |
| 4 | Agent 互 @ 接力 + 防环 | 同上（`不 @ → 试试群主兜底 + 接力`） | 辛西亚 → 盖茨 → 奥利维亚 → 萨默 逐层接力，`Agent 互 @ · 深度 1/3、2/3、3/3`，第 4 层被 `⛔ 防环保护` 拦下 |
| 5 | 督促 / 巡检 | 右上角打开 `督促` 开关（30 秒演示间隔），或连续点 `立即督促` | 第 1 次：群主巡检正常；第 2 次：抓到卡住的盖茨并把他拽回来；第 3 次：连续无进展 → `🔔 督促升级` 提醒人类介入。只有群主有心跳 |
| 6 | 上下文三档 | 右上角 `压缩` / `归档` / `重置` | 右侧「上下文用量」token 条实时变化（18.4k → 压缩 → 归档/重置）；归档生成 markdown，可在右侧 `公告` 卡里预览 / 下载 |
| 7 | 斜杠命令 | 输入框输入 `/` 或点 `@` / `/` 按钮、点击 @ 提及列表 | 候选列表：`/帮助` `/压缩上下文` `/归档` `/重置` `/切换模型` `/切换技能` `/统计用量`；@ 提及列表带平台徽章 |
| 8 | 龙虾办公室 | 左侧 `龙虾办公室` | 三区（办公区 / 对话区 / 休闲区）+ 实时动态 + 环境模拟活动；`重启网关`、`核心配置`（版本历史 + 格式校验）、`模型配置`、`渠道配置`、定时任务 |
| 9 | 真实 Claude Code | 在「绘本相册项目」点 `⚡ @ClaudeCode 真实执行`，或进 `Claude Code` 私聊发任务 | 服务端真实调用本机 `claude -p`（在 `workspace/` 里执行），频道里回出真实结果，附 `真实 CLI` 徽章 + `claude -p · turns · cost · 耗时` |

## 模拟 vs 真实

| 项 | 说明 |
|---|---|
| OpenClaw / Hermes 员工回复 | ✅ 脚本化（按角色与关键词匹配；接力 / 督促有固定剧本），**不调用真实外部平台**（本机未安装 OpenClaw / Hermes 服务） |
| 安置（provisioning）流程 | ✅ 界面 + 动画模拟；`openclaw://local/agent-xxx` 端点为演示假数据 |
| 员工状态 / 动态 | ✅ 内置环境模拟（空闲员工会随机"思考 / 读文件 / 调工具"）；消息触发的状态变化是真实联动 |
| Claude Code 员工 | ✅ **真实**：`POST /api/claude-code` → 本机 `claude -p - --output-format json --max-turns 4 --permission-mode acceptEdits`，工作目录 `workspace/` |
| 数据存储 | 仅内存（JS state），无数据库、无持久化 |

## 文件结构

```
demos/v31-prototype/
├── index.html      页面壳 + favicon
├── styles.css      设计系统（极光渐变背景 / 玻璃面板 / 鲜亮渐变 CTA / 衬线标题）
├── app.js          全部交互逻辑（路由 / 群主 / 督促 / 上下文 / 通讯录 / 向导 / 办公室 / 弹窗）
├── server.py       静态站点 + /api/health + /api/claude-code（调本机 claude CLI）
├── workspace/      Claude Code 的真实工作目录（README.md / notes.md）
└── README.md
```

## HTTP 接口（server.py）

- `GET /api/health` → `{ok, claude: bool, workspace}`
- `POST /api/claude-code` `{ "prompt": "..." }` → `{ok, text, duration_ms, cost_usd, turns}` 或 `{ok:false, error}`
