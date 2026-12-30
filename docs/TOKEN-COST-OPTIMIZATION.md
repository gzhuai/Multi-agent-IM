# Token 成本复盘与持续优化

> 日期：2026-12-31（首版）
> 适用：本机 Claude Code（开发）+ Deep Thinker 平台数字员工（运行）
> 目标：在不明显牺牲工作质量的前提下，把长上下文带来的 cache read / 输出 token 压下来，并持续跟踪。

## 1. 结论（2026-12-23 ~ 12-30 复盘）

- **主要消耗来自开发侧 Claude Code**：近一周约占总估算费用 78%；12-27 当天平台 OpenClaw 也达到 41%，是唯一接近开发侧的尖峰。
- 计费大头是 **cache read（上下文重读）**：不是单次输入大，而是「单次上下文很长 × 调用次数多」。12-27 Claude Code 单日 cache read 约 2.09 亿 tokens，单次平均上下文约 41.5 万；OpenClaw 三个长会话单日 1.37 亿 cache read、单次平均约 21 万（最高 38 万）。
- 平台侧费用集中在 **OpenClaw 长会话**（索菲娅 / 知识库检索员 / GAxiom）；Hermes、DSH 因按任务/短会话隔离，用量低一个数量级。

### 数据口径

- Claude Code：`~/.claude/projects/**/*.jsonl` 的 assistant `message.usage`，**按 `message.id` 去重**（同一回复会按 content block 重复落盘，不去重会翻 2–3 倍）。
- OpenClaw：`~/.openclaw/agents/*/sessions/*.jsonl`（不含 `.trajectory.jsonl`）的 `message.usage`。
- Hermes：`~/.hermes/profiles/*/state.db` 的 `sessions` 表（input/output/cache_read tokens）。
- DSH：`~/.dsh/sessions/`（用量可忽略，未计入下表）。
- 金额为估算：按 OpenClaw 配置记录的 DeepSeek-V4-flash 单价（输入 $0.14/M、缓存读 $0.028/M、输出 $0.28/M）；实际以 DeepSeek 控制台账单为准。

### 基线（估算）

| 日期 | 开发：上下文 tokens / 输出 / 估算 | 平台：上下文 / 输出 / 估算 | 开发占比 |
|---|---:|---:|---:|
| 12-24 | 103.7M / 295k / ~$3.02 | 0.2M / 0.1k / ~$0.02 | 99% |
| 12-25 | 29.9M / 81k / ~$0.86 | 0.2M / 5k / ~$0.03 | 97% |
| 12-26 | 60.1M / 96k / ~$1.72 | 1.0M / 23k / ~$0.04 | 98% |
| **12-27** | **210.1M / 510k / ~$6.11** | **142.3M / 506k / ~$4.33** | **59%** |
| 12-28 | 139.2M / 440k / ~$4.11 | 4.1M / 69k / ~$0.17 | 96% |
| 12-30 | 13.4M / 27k / ~$0.39 | ~0 | 100% |

### 根因

1. **Claude Code**：`~/.claude/settings.json` 的 `autoCompactWindow` 原为 900000（约 86.7 万才开始压缩），且模型名带 `[1M]` 时自动压缩默认被跳过（见 memory `claude-code-deepseek-context-config`）。结果主会话涨到 30–77 万 tokens、最高 101 万；长会话每次调用都要重读全部上下文。12-28 还叠加了 304 次子代理调用（占当天输出 60%）。
2. **OpenClaw**：默认有效上下文 1,000,000，三个 agent 的长会话连续跑约 11 小时，每次调用平均 ~21 万上下文；工具循环 + 督促/目标模式测试进一步放大调用次数（687 次/天）。
3. **Hermes / DSH**：短会话/按任务隔离，整体次要。

## 2. 已实施措施（2026-12-31）

### 2.1 Claude Code：降低自动压缩窗口

- 修改 `~/.claude/settings.json`：
  - `autoCompactWindow`: `900000 → 250000`
  - 约 21.7 万–23 万 tokens 触发自动压缩（窗口 250000 − reserve 20000 − 13000）。
- 影响范围：对**新建 Claude Code 会话**生效；当前已开的会话需重启或手动 `/compact`。
- 验证：`python3 -c "import json,os;print(json.load(open(os.path.expanduser('~/.claude/settings.json')))['autoCompactWindow'])"` 应为 `250000`。
- 调整建议：若发现长任务压缩过频导致丢细节，可上调到 `300000`；机械开发任务可再低到 `200000`。

### 2.2 OpenClaw：限制有效上下文

- 修改 `~/.openclaw/openclaw.json`：
  - `agents.defaults.contextTokens = 100000`（原有效上下文 1,000,000）
  - 按默认 reserve（约 20k）约 **8 万上下文触发自动压缩**；工具结果截断上限随有效窗口收敛。
- 生效：`openclaw config set agents.defaults.contextTokens 100000 --strict-json` 提示无需重启 gateway（热加载），`openclaw config validate` 通过。
- 验证：`openclaw config get agents.defaults.contextTokens` 应为 `100000`。
- 调整建议：若 agent 长任务效果变差，可上调到 `150000`；想更省可降到 `80000`（注意 reserve 20k 的底线）。
- 可选维护命令（压缩指定会话）：
  - `openclaw sessions compact "agent:<agentId>:main"`
  - 仅截断最近 N 行（不调用 LLM）：`openclaw sessions compact "agent:<agentId>:main" --max-lines 200`

## 3. 持续优化清单

### 使用习惯（立即可做，收益最大）

- [ ] **按任务开新 Claude Code 会话**，不要一个会话连续用几天/百万上下文；交接靠 `CLAUDE.md`、memory、`docs/V3-WORK-ORDER.md` 进度与 SDD 账本。
- [ ] 贴入大段日志/文件前先截断或存文件让 AI 按需读；长任务中途主动 `/compact`。
- [ ] 子代理少而精：一任务一实现 + 一次评审（+ 最多一次限定复审）；避免无谓重复派活。机械任务优先考虑低 reasoning/effort。
- [ ] 平台督促（nudge）只给正在跑目标模式的频道开；完成后依赖【结项汇报】自动停督促，测试频道及时关。
- [ ] 长任务优先派给 Hermes/DSH（短会话、按任务隔离）；OpenClaw 留给需要长记忆的 COO/知识库角色。
- [ ] 清理 OpenClaw 不用的技能/插件，降低每次调用的 system prompt 基础开销。

### 阈值调参（观察 2–3 天后微调）

- [ ] 观察 Claude Code 平均单次上下文（目标 < 15 万）、是否频繁压缩影响效果。
- [ ] 观察 OpenClaw 单次上下文（目标 < 8 万）与任务完成质量；必要时在 80k–150k 之间调 `contextTokens`。
- [ ] 观察子代理调用占比与输出 tokens；必要时减少评审/复审轮次或收窄 brief。

### 监控与复算

- [ ] 每周复盘一次：用第 1 节口径重算 Claude Code / OpenClaw / Hermes 的日用量，填入下方记录表；对照 DeepSeek 账单校准估算单价。
- [ ] 异常排查：单日 cache read 明显上升时，先看是不是又开了超长 Claude Code 会话，或 OpenClaw 某 agent 会话上下文回升。

### 复盘记录

| 日期 | 变更/事件 | Claude 平均上下文 | OpenClaw 平均上下文 | 日估算成本 | 备注 |
|---|---|---:|---:|---:|---|
| 2026-12-27 | 基线高峰 | 41.5 万 | 21.1 万 | ~$10.44（开发 $6.11 + 平台 $4.33） | 三 OpenClaw 长会话 + 长开发会话 |
| 2026-12-31 | 实施压缩阈值调整 | 待观察 | 待观察 | 待观察 | Claude 250000 / OpenClaw contextTokens 100000 |

## 4. 关联文档

- `docs/V3-WORK-ORDER.md` — 工程进度与待办
- `docs/HANDOVER.md` — 运行/排障交接
- Claude Code 配置记忆：`~/.claude/projects/-Users-gzhuai/memory/claude-code-deepseek-context-config.md`
