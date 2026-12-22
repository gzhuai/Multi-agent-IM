/* ==========================================================================
   Solo Brave · AI 原生 IM —— v3.1 独立可交互原型
   单文件应用逻辑（无构建步骤）：
     · 消息视图：@ 定向路由 / 未 @ 群主兜底 / Agent 互 @ 接力与防环 / 督促巡检 / 上下文三档 / 斜杠命令
     · 通讯录：员工名片 + 三步「新建员工 → 安置到外部平台」向导
     · 龙虾办公室：三区状态 + 实时动态 + 运维控制（重启网关 / 配置版本化 / 模板库 / 渠道）
     · 真实 Claude Code worker：POST /api/claude-code → 本机 claude CLI
   ========================================================================== */
(() => {
  'use strict';

  // ── Icons ───────────────────────────────────────────────────────────────
  const ICONS = {
    sparkles: '<path d="m12 3 1.9 5.1L19 10l-5.1 1.9L12 17l-1.9-5.1L5 10l5.1-1.9Z"/><path d="m19 15 .9 2.1L22 18l-2.1.9L19 21l-.9-2.1L16 18l2.1-.9Z"/>',
    chat: '<path d="M21 12a8.5 8.5 0 0 1-8.5 8.5c-1.5 0-3-.4-4.2-1.1L3 21l1.6-5.3A8.5 8.5 0 1 1 21 12Z"/>',
    users: '<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.87"/><path d="M16 3.13a4 4 0 0 1 0 7.75"/>',
    office: '<path d="M3 21h18"/><path d="M5 21V5a2 2 0 0 1 2-2h6a2 2 0 0 1 2 2v16"/><path d="M15 9h4a2 2 0 0 1 2 2v10"/><path d="M9 7h2M9 11h2M9 15h2"/>',
    search: '<circle cx="11" cy="11" r="7"/><path d="m21 21-4.3-4.3"/>',
    plus: '<path d="M12 5v14M5 12h14"/>',
    send: '<path d="M22 2 11 13"/><path d="M22 2 15 22l-4-9-9-4Z"/>',
    pin: '<path d="M12 17v5"/><path d="M9 10.8V4h6v6.8l2 2.2H7l2-2.2Z"/>',
    bell: '<path d="M18 8a6 6 0 0 0-12 0c0 7-3 9-3 9h18s-3-2-3-9"/><path d="M13.7 21a2 2 0 0 1-3.4 0"/>',
    compress: '<path d="M4 14h6v6"/><path d="M20 10h-6V4"/><path d="M14 10l7-7"/><path d="M3 21l7-7"/>',
    archive: '<rect x="3" y="4" width="18" height="5" rx="1"/><path d="M5 9v10a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V9"/><path d="M10 13h4"/>',
    reset: '<path d="M3 12a9 9 0 1 0 3-6.7L3 8"/><path d="M3 3v5h5"/>',
    at: '<circle cx="12" cy="12" r="4"/><path d="M16 8v5a3 3 0 0 0 6 0v-1a10 10 0 1 0-4 8"/>',
    slash: '<path d="M17 4 7 20"/>',
    file: '<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8Z"/><path d="M14 2v6h6"/>',
    check: '<path d="m5 12 5 5 9-11"/>',
    x: '<path d="M18 6 6 18M6 6l12 12"/>',
    chevron: '<path d="m9 6 6 6-6 6"/>',
    download: '<path d="M12 3v12"/><path d="m7 10 5 5 5-5"/><path d="M5 21h14"/>',
    edit: '<path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z"/>',
    cpu: '<rect x="7" y="7" width="10" height="10" rx="2"/><path d="M9 3v2m6-2v2M9 19v2m6-2v2M3 9h2m-2 6h2m14-6h2m-2 6h2"/>',
    share: '<circle cx="18" cy="5" r="3"/><circle cx="6" cy="12" r="3"/><circle cx="18" cy="19" r="3"/><path d="m8.6 13.5 6.8 4M15.4 6.5l-6.8 4"/>',
    zap: '<path d="M13 2 3 14h8l-1 8 10-12h-8Z"/>',
    book: '<path d="M4 19.5A2.5 2.5 0 0 1 6.5 17H20"/><path d="M6.5 2H20v20H6.5A2.5 2.5 0 0 1 4 19.5v-15A2.5 2.5 0 0 1 6.5 2Z"/>',
    layers: '<path d="m12 2 10 5-10 5L2 7Z"/><path d="m2 17 10 5 10-5"/><path d="m2 12 10 5 10-5"/>',
    clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
    panel: '<rect x="3" y="4" width="18" height="16" rx="3"/><path d="M15 4v16"/>',
    coffee: '<path d="M17 8h1a4 4 0 1 1 0 8h-1"/><path d="M3 8h14v9a4 4 0 0 1-4 4H7a4 4 0 0 1-4-4Z"/><path d="M6 2v2m4-2v2m4-2v2"/>',
    message: '<path d="M21 12a8.5 8.5 0 0 1-8.5 8.5c-1.5 0-3-.4-4.2-1.1L3 21l1.6-5.3A8.5 8.5 0 1 1 21 12Z"/><path d="M8.5 12h.01M12 12h.01M15.5 12h.01"/>',
    play: '<path d="m6 3 14 9-14 9Z"/>',
    star: '<path d="m12 2 3.1 6.3 6.9 1-5 4.9 1.2 6.8L12 17.8 5.8 21l1.2-6.8-5-4.9 6.9-1Z"/>',
    eye: '<path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12Z"/><circle cx="12" cy="12" r="3"/>',
  };
  const icon = (name, cls = '') =>
    `<svg class="${cls}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${ICONS[name] || ''}</svg>`;

  // ── Static metadata ─────────────────────────────────────────────────────
  const MAX_HOPS = 3;

  const PLATFORMS = {
    openclaw: { name: 'OpenClaw', emoji: '🦞', cls: 'openclaw', color: '#FF7A4A', grad: 'linear-gradient(135deg,#FF7A4A,#FFB03A)', desc: '管理型 / 通用型 AI 员工 · 身份与大脑住在 OpenClaw 实例' },
    hermes: { name: 'Hermes', emoji: '🔮', cls: 'hermes', color: '#8B5CF6', grad: 'linear-gradient(135deg,#7C3AED,#E040FB)', desc: '专家型 AI 员工 · 70+ 工具 / 多步规划' },
    claude_code: { name: 'Claude Code', emoji: '⚡', cls: 'claude_code', color: '#00C2A8', grad: 'linear-gradient(135deg,#00C896,#0EA5E9)', desc: '真实执行工人 · 本机 CLI，可读写文件 / Shell' },
  };

  const AVATARS = [
    { emoji: '🦞', bg: 'linear-gradient(135deg,#FF7A4A,#FFB03A)' },
    { emoji: '🔮', bg: 'linear-gradient(135deg,#7C3AED,#E040FB)' },
    { emoji: '🧠', bg: 'linear-gradient(135deg,#4F46E5,#7C3AED)' },
    { emoji: '🎨', bg: 'linear-gradient(135deg,#FF5F9E,#FF9A3D)' },
    { emoji: '📣', bg: 'linear-gradient(135deg,#FF9A3D,#FFC24B)' },
    { emoji: '🛠', bg: 'linear-gradient(135deg,#00C2A8,#0EA5E9)' },
    { emoji: '🧭', bg: 'linear-gradient(135deg,#0EA5E9,#6366F1)' },
    { emoji: '⚡', bg: 'linear-gradient(135deg,#00C896,#0EA5E9)' },
    { emoji: '🚀', bg: 'linear-gradient(135deg,#FF5F7E,#A855F7)' },
    { emoji: '💡', bg: 'linear-gradient(135deg,#FFC24B,#FF7A4A)' },
    { emoji: '🗂', bg: 'linear-gradient(135deg,#6366F1,#0EA5E9)' },
    { emoji: '🪄', bg: 'linear-gradient(135deg,#A855F7,#FF5F9E)' },
  ];

  const MODEL_TEMPLATES = [
    { id: 'tpl_deepseek', name: 'DeepSeek Chat', provider: 'DeepSeek', model: 'deepseek-chat', note: '低耗 · 日常对话 / 协调', grad: 'linear-gradient(135deg,#4F46E5,#0EA5E9)' },
    { id: 'tpl_deepseek_r', name: 'DeepSeek Reasoner', provider: 'DeepSeek', model: 'deepseek-reasoner', note: '深度推理 · 规划拆解', grad: 'linear-gradient(135deg,#2563EB,#7C3AED)' },
    { id: 'tpl_claude', name: 'Claude Sonnet 4.6', provider: 'Anthropic', model: 'claude-sonnet-4-6', note: '综合最强 · 产品 / 设计 / 开发', grad: 'linear-gradient(135deg,#FF7A4A,#FFB03A)' },
    { id: 'tpl_gpt', name: 'GPT-4o', provider: 'OpenAI', model: 'gpt-4o', note: '多模态 · 文案 / 营销', grad: 'linear-gradient(135deg,#10B981,#0EA5E9)' },
    { id: 'tpl_gemini', name: 'Gemini 2.5 Pro', provider: 'Google', model: 'gemini-2.5-pro', note: '长上下文 · 知识密集', grad: 'linear-gradient(135deg,#6366F1,#A855F7)' },
  ];

  const ALBUM_DOCS = [
    { name: '项目方案.md', size: '3.1 KB', content: '# 绘本相册项目 · 项目方案\n\n## 目标\n把四个睡前故事（小鲸鱼找妈妈 / 月亮邮差 / 云朵面包房 / 星星修理铺）做成可翻页的绘本网页相册，作为一个送给孩子的礼物。\n\n## 里程碑\n- M1 需求洞察与 PRD — 斯特拉\n- M2 视觉规范与交互 — 萨默\n- M3 技术方案 + Claude Code 并行开发 — 盖茨\n- M4 文案包装与验收 — 奥利维亚\n\n## 协作原则\n- 群主：辛西亚，唯一主 R，负责协调与督促\n- @ 谁谁响应；未 @ 时群主兜底\n- 项目文档统一放在群公告，作为共同上下文' },
    { name: 'PRD.md', size: '5.4 KB', content: '# PRD · 睡前绘本相册\n\n## 用户\n忙碌的爸爸 + 6 岁的六一 + 2 岁半的糖糖\n\n## 核心场景\n睡前 5 分钟，用爸爸的声音翻开一本会发光的绘本。\n\n## MVP 范围\n1. 语音 → 文字切片\n2. 切片 → 文生图提示词\n3. 生成 20 页绘本\n4. 可翻页网页相册（播放 / 暂停 / 翻页）\n\n## 已有风险\n- 两个年龄段的叙事节奏差异大 → 先做「睡前 5 分钟版」\n- 文生图接口可能限流 → 准备备用接口' },
    { name: '视觉规范.md', size: '2.2 KB', content: '# 视觉规范\n\n- 底色：奶油暖色 #FBF6EF\n- 插画：圆润手绘风，笔触柔和\n- 每页留白 ≥ 30%\n- 翻页：纸页拟物动效（300ms）\n- 高亮：暖黄色 #FFC24B' },
    { name: '技术设计.md', size: '4.0 KB', content: '# 技术设计\n\n- 部署：静态站点 + 图片懒加载\n- 图片生成：文生图接口（限流时切备用接口）\n- 并行开发：技术负责人用编排技能派生 3 个 Claude Code worker\n  - worker A：语音转文字 + 切片\n  - worker B：文生图 + 素材管理\n  - worker C：前端相册与翻页动效\n- 验收：盖茨统一评审 → 人类确认' },
  ];

  // ── Scripted replies for simulated external employees ───────────────────
  const SCRIPTS = {
    cynthia_sync: {
      text: '收到 ✅ 我来同步当前主线：需求已收敛、技术方案已定、开发在推进中。@盖茨 请继续推进技术方案与开发排期，有卡点直接说。',
      tool: { name: 'read_file', target: 'docs/keepsake-album/项目方案.md', dur: '0.4s' },
      relayTo: 'emp_gates',
      relayHint: '技术方案',
    },
    cynthia_default: { text: '收到，我来协调。相关同学我已经同步到了，有卡点随时拉我。' },
    gates_direct: {
      text: '技术方案已经定了：Node 静态站点 + 图片懒加载；文生图接口限流的问题已经切到备用接口。随时可以派 3 个 Claude Code worker 并行开发。',
    },
    gates_relay: {
      text: '技术方案已经定了：静态站点 + 图片懒加载；之前文生图接口限流，已切到备用接口。我这边用编排技能派生 3 个 Claude Code worker 并行切图与生成页面，最后统一评审。\n\n@奥利维亚 文案可以先准备起来。',
      tool: { name: 'write_file', target: 'docs/keepsake-album/技术设计.md', dur: '0.6s' },
      relayTo: 'emp_olivia',
      relayHint: '文案',
    },
    stella_risk: {
      text: '最大的风险是「两个年龄段混用」：6 岁和 2 岁半的叙事节奏差异很大。建议 MVP 先做「睡前 5 分钟版」，每个故事 8 页，分支留到 v2。',
      tool: { name: 'read_file', target: 'docs/keepsake-album/PRD.md', dur: '0.3s' },
    },
    stella_default: { text: '我拆了 3 个方向：情感陪伴 / 成长记录 / 亲子共创。建议 MVP 聚焦「睡前仪式感」：语音 → 文字切片 → 文生图 → 可翻页相册。' },
    stella_relay: { text: '收到，我来按 PRD 核对视觉规范，有出入直接反馈。' },
    olivia_direct: { text: '标题备选：① 想爸爸的时候，点开听听 ② 爸爸的声音住在绘本里 ③ 今晚的故事，由爸爸来讲。方向主打陪伴感。' },
    olivia_relay: {
      text: '文案方向先给到：「想爸爸的时候，点开听听」—— 主打陪伴感，8 条标题备选已出。\n\n@萨默 视觉这边麻烦你确认一下风格。',
      tool: { name: 'read_file', target: 'docs/keepsake-album/调研-文案方向.md', dur: '0.3s' },
      relayTo: 'emp_summer',
      relayHint: '视觉',
    },
    summer_direct: { text: '视觉规范：奶油暖色底 + 手绘插画风，留白 ≥ 30%，翻页用纸页拟物动效，配暖黄色高亮。' },
    summer_relay: {
      text: '视觉规范：奶油暖色底 + 手绘插画，每页留白 ≥ 30%，翻页用纸页拟物动效。\n\n@斯特拉 帮我核对一下与 PRD 是否一致。',
      tool: { name: 'write_file', target: 'docs/keepsake-album/视觉规范.md', dur: '0.5s' },
      relayTo: 'emp_stella',
      relayHint: 'PRD 核对',
    },
    emily_direct: { text: '今日待办已整理：① 绘本 1.0 发给家人预览 ② 确认第 4 个故事上传 ③ 今晚 8 点提醒你复盘。' },
  };

  const COMMANDS = [
    { cmd: '/帮助', desc: '查看可用命令' },
    { cmd: '/压缩上下文', desc: '压缩上下文，省 token 不丢消息' },
    { cmd: '/归档', desc: '归档为 markdown 并开启新 session' },
    { cmd: '/重置', desc: '清空当前 session' },
    { cmd: '/切换模型', desc: '查看模型配置模板库' },
    { cmd: '/切换技能', desc: '查看员工挂载的技能' },
    { cmd: '/统计用量', desc: '查看本会话 token 用量' },
  ];

  const ACTIVITY_POOL = {
    emp_cynthia: ['巡查项目进度…', '整理 会议纪要', '读取 项目方案.md'],
    emp_stella: ['读取 docs/keepsake-album/PRD.md', '梳理用户场景…', '检索 知识库…'],
    emp_gates: ['评审 worker 产出…', '读取 技术设计.md', '调用工具 运行测试…'],
    emp_summer: ['读取 视觉规范.md', '调整 翻页动效参数…', '生成 配色板…'],
    emp_olivia: ['整理 标题备选…', '读取 调研-文案方向.md', '润色 包装文案…'],
    emp_emily: ['整理 今日待办…', '读取 日程', '归档 会议纪要…'],
  };

  const STATUS_LABEL = { idle: '空闲', thinking: '思考中', working: '工作中', conversation: '对话中', offline: '离线' };

  // ── Live state ──────────────────────────────────────────────────────────
  let state = null;

  const $ = (sel, root = document) => root.querySelector(sel);
  const uid = (p = 'id') => `${p}_${Math.random().toString(36).slice(2, 8)}`;
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  const pad = (n) => String(n).padStart(2, '0');
  const nowTime = () => { const d = new Date(); return `${pad(d.getHours())}:${pad(d.getMinutes())}`; };
  const todayLabel = () => { const d = new Date(); return `今天 · ${d.getMonth() + 1} 月 ${d.getDate()} 日`; };
  const stampStr = () => { const d = new Date(); return `${d.getFullYear()}${pad(d.getMonth() + 1)}${pad(d.getDate())}_${pad(d.getHours())}${pad(d.getMinutes())}`; };
  const fmtTokens = (n = 0) => (n >= 1000 ? (n / 1000).toFixed(1) + 'k' : String(Math.round(n)));

  function esc(s = '') {
    return String(s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  }
  /** Escape, then highlight @mentions. */
  function rich(text = '') {
    return esc(text).replace(/@(?:Claude\s?Code|[\u4e00-\u9fa5A-Za-z0-9_]+)/gi, (m) => `<span class="mention">${m}</span>`);
  }

  function freshState() {
    const emp = (o) => ({
      status: 'idle', activity: '', busy: false, real: false, docs: [], tags: [], activeSince: 0,
      placement: { endpoint: '', workspace: '—', channels: ['内部 IM'], since: '2026-03-12' },
      ...o,
    });

    const employees = [
      emp({
        id: 'emp_cynthia', name: '辛西亚', en: 'Cynthia', handle: 'cynthia', aliases: ['辛西亚', 'cynthia'],
        role: '项目经理 · 主 R', team: '项目管理', platform: 'openclaw', model: 'DeepSeek Chat',
        avatar: AVATARS[0], tags: ['项目协调', '督促巡检', '复盘'],
        docs: ['角色设定.md', '项目管理SOP.md', '沟通风格.md'],
        placement: { endpoint: 'openclaw://local/agent-cynthia', workspace: '—', channels: ['内部 IM', '飞书'], since: '2026-03-12' },
        soul: '铁腕但温柔的项目经理：先给结论，再给计划；喜欢把进度摆到台面上。',
      }),
      emp({
        id: 'emp_stella', name: '斯特拉', en: 'Stella', handle: 'stella', aliases: ['斯特拉', 'stella'],
        role: '产品经理', team: '产品', platform: 'hermes', model: 'Claude Sonnet 4.6',
        avatar: AVATARS[1], tags: ['需求洞察', 'PRD', '用户研究'],
        docs: ['角色设定.md', '产品方法论.md', '用户访谈模板.md'],
        placement: { endpoint: 'hermes://local/agent-stella', workspace: '—', channels: ['内部 IM'], since: '2026-03-12' },
      }),
      emp({
        id: 'emp_gates', name: '盖茨', en: 'Gates', handle: 'gates', aliases: ['盖茨', 'gates'],
        role: '技术负责人', team: '技术', platform: 'openclaw', model: 'DeepSeek Reasoner',
        avatar: AVATARS[7], tags: ['技术方案', 'Claude Code 编排', '评审'],
        docs: ['角色设定.md', '工程规范.md', '编排技能.md'],
        placement: { endpoint: 'openclaw://local/agent-gates', workspace: '—', channels: ['内部 IM', '飞书'], since: '2026-03-12' },
      }),
      emp({
        id: 'emp_summer', name: '萨默', en: 'Summer', handle: 'summer', aliases: ['萨默', 'summer'],
        role: 'UI/UX 设计师', team: '设计', platform: 'hermes', model: 'Claude Sonnet 4.6',
        avatar: AVATARS[3], tags: ['视觉规范', '交互', '动效'],
        docs: ['角色设定.md', '设计系统.md'],
        placement: { endpoint: 'hermes://local/agent-summer', workspace: '—', channels: ['内部 IM'], since: '2026-03-12' },
      }),
      emp({
        id: 'emp_olivia', name: '奥利维亚', en: 'Olivia', handle: 'olivia', aliases: ['奥利维亚', 'olivia'],
        role: '营销文案', team: '市场', platform: 'openclaw', model: 'GPT-4o',
        avatar: AVATARS[4], tags: ['文案', '标题', '情感营销'],
        docs: ['角色设定.md', '品牌语气指南.md'],
        placement: { endpoint: 'openclaw://local/agent-olivia', workspace: '—', channels: ['内部 IM'], since: '2026-03-12' },
      }),
      emp({
        id: 'emp_emily', name: '艾米丽', en: 'Emily', handle: 'emily', aliases: ['艾米丽', 'emily'],
        role: 'CEO 助理', team: '总经办', platform: 'openclaw', model: 'DeepSeek Chat',
        avatar: AVATARS[10], tags: ['待办整理', '日程', '复盘'],
        docs: ['角色设定.md', 'CEO 工作偏好.md'],
        placement: { endpoint: 'openclaw://local/agent-emily', workspace: '—', channels: ['内部 IM', '飞书', '钉钉'], since: '2026-03-12' },
      }),
      emp({
        id: 'emp_claude', name: 'Claude Code', en: 'Claude Code', handle: 'claude', aliases: ['claude code', 'claudecode', 'claude', 'claude-code'],
        role: '执行工人 · 真实 CLI', team: '技术', platform: 'claude_code', model: 'claude CLI · 本机',
        avatar: AVATARS[7], tags: ['读写文件', 'Shell', 'Git'], real: true,
        docs: ['角色设定.md', '工作目录约定.md'],
        placement: { endpoint: 'cli://local/claude-code', workspace: 'demos/v31-prototype/workspace', channels: ['内部 IM'], since: '2026-12-22' },
      }),
    ];

    const gm = (id, fields) => ({
      id, type: 'group', unread: 0, tokens: 3000, limit: 200000, archives: [],
      nudge: { enabled: false, interval: 30, checks: 0, lastRun: 0 },
      ...fields,
    });

    const convos = {
      g_album: gm('g_album', {
        name: '绘本相册项目', icon: AVATARS[3], ownerId: 'emp_cynthia',
        members: ['emp_cynthia', 'emp_stella', 'emp_gates', 'emp_summer', 'emp_olivia', 'emp_claude'],
        announcement: { title: '绘本相册项目 · 统一工作区', path: 'docs/keepsake-album/README.md', docs: ALBUM_DOCS },
        tokens: 18400,
      }),
      g_rd: gm('g_rd', {
        name: '快速研发小组', icon: AVATARS[8], ownerId: 'emp_cynthia', unread: 2,
        members: ['emp_cynthia', 'emp_stella', 'emp_gates', 'emp_summer', 'emp_olivia', 'emp_claude'],
        announcement: { title: '快速研发小组 · 工作区', path: 'docs/rd-squad/README.md', docs: [ALBUM_DOCS[0], ALBUM_DOCS[3]] },
        tokens: 7200,
      }),
      g_report: gm('g_report', {
        name: '年度报告讨论组', icon: { emoji: '📊', bg: 'linear-gradient(135deg,#0EA5E9,#6366F1)' }, ownerId: 'emp_emily',
        members: ['emp_emily', 'emp_cynthia', 'emp_stella', 'emp_olivia'],
        announcement: { title: '年度报告 · 结构草案', path: 'docs/annual-report/outline.md', docs: [ALBUM_DOCS[0]] },
        tokens: 4200, nudge: { enabled: false, interval: 300, checks: 0, lastRun: 0 },
      }),
      dm_emp_cynthia: { id: 'dm_emp_cynthia', type: 'dm', name: '辛西亚', dmEmployeeId: 'emp_cynthia', unread: 0, tokens: 1200, limit: 60000, archives: [], nudge: { enabled: false, interval: 30, checks: 0, lastRun: 0 } },
      dm_emp_claude: { id: 'dm_emp_claude', type: 'dm', name: 'Claude Code', dmEmployeeId: 'emp_claude', unread: 1, tokens: 800, limit: 60000, archives: [], nudge: { enabled: false, interval: 30, checks: 0, lastRun: 0 } },
      dm_emp_gates: { id: 'dm_emp_gates', type: 'dm', name: '盖茨', dmEmployeeId: 'emp_gates', unread: 0, tokens: 400, limit: 60000, archives: [], nudge: { enabled: false, interval: 30, checks: 0, lastRun: 0 } },
    };

    const messages = {
      g_album: [
        { role: 'date', text: todayLabel() },
        { role: 'human', text: '早上好，今天推进「绘本相册」项目：把四个睡前故事做成可翻页的绘本网页。@辛西亚 你来牵头，先同步一下计划。', time: '09:12', chips: [{ type: 'route', text: '@定向触发：辛西亚（只唤醒被 @ 的 1 人）' }] },
        { role: 'agent', empId: 'emp_cynthia', time: '09:12', text: '收到 ✅ 项目方案已更新在群公告。\n\n阶段安排：\n1️⃣ 需求洞察与 PRD — @斯特拉\n2️⃣ 视觉与交互 — @萨默\n3️⃣ 技术方案 → 派 Claude Code 并行开发 — @盖茨\n4️⃣ 包装与文案 — @奥利维亚\n\n我盯着进度，卡住随时拉我。', blocks: [{ type: 'tool', name: 'read_file', target: 'docs/keepsake-album/项目方案.md', status: '0.4s' }] },
        { role: 'agent', empId: 'emp_stella', time: '09:15', text: '需求先收敛成 3 个方向：情感陪伴 / 成长记录 / 亲子共创。我建议 MVP 聚焦「睡前仪式感」：语音 → 文字切片 → 文生图 → 可翻页相册。', blocks: [{ type: 'tool', name: 'read_file', target: 'docs/keepsake-album/PRD.md', status: '0.3s' }] },
        { role: 'agent', empId: 'emp_gates', time: '09:18', text: '技术方案：静态站点 + 图片懒加载；用编排技能派生 3 个 Claude Code worker 并行切图与生成页面，最后我统一评审。', blocks: [{ type: 'tool', name: 'write_file', target: 'docs/keepsake-album/技术设计.md', status: '0.6s' }] },
        { role: 'agent', empId: 'emp_olivia', time: '09:21', text: '文案初稿 8 条已出，方向主打陪伴感。等萨默确认视觉方向后我继续细化。' },
        { role: 'system', text: '📌 群主 辛西亚 是唯一主 R：接收未 @ 的消息、协调、督促、可 @ 任何员工。可在右上角打开「督促巡检」。', time: '09:22' },
      ],
      g_rd: [
        { role: 'date', text: '昨天' },
        { role: 'human', text: '把「绘本相册」的想法做成 1.0，明天早上我要看到。', time: '22:10' },
        { role: 'agent', empId: 'emp_cynthia', time: '22:10', text: '收到，我来牵头。@盖茨 先出技术方案；@斯特拉 需求就按今天讨论的 PRD。' },
        { role: 'agent', empId: 'emp_gates', time: '22:12', text: '已派生 3 个 Claude Code worker，正在并行开发，完成后我统一评审。', blocks: [{ type: 'tool', name: 'claude_code --spawn', target: 'workers: 3', status: 'running' }] },
        { role: 'system', text: '⚡ Agent 互 @ 触发 · 深度 1/3（由 辛西亚 @ 触发 盖茨）', time: '22:12' },
      ],
      g_report: [
        { role: 'date', text: '周一' },
        { role: 'human', text: '年度报告先讨论一下结构。', time: '10:02' },
        { role: 'agent', empId: 'emp_emily', time: '10:03', text: '框架已列好：回顾 / 数据 / 组织 / 明年重点。细节我周一前补齐。', blocks: [{ type: 'tool', name: 'write_file', target: 'docs/annual-report/outline.md', status: '0.4s' }] },
      ],
      dm_emp_cynthia: [
        { role: 'date', text: todayLabel() },
        { role: 'agent', empId: 'emp_cynthia', time: '09:05', text: '早上好，今天的项目节奏我先按「上午方案、下午开发、晚上验收」来盯。有想调整的直接说。' },
      ],
      dm_emp_claude: [
        { role: 'date', text: todayLabel() },
        { role: 'agent', empId: 'emp_claude', time: '09:00', text: '我是 Claude Code，本机真实的 CLI 工人 🛠\n工作目录：demo-workspace（里面有 README.md 和 notes.md）。直接发任务给我，或在工作群里 @ClaudeCode。', real: true },
      ],
      dm_emp_gates: [
        { role: 'date', text: todayLabel() },
        { role: 'agent', empId: 'emp_gates', time: '09:10', text: '技术这边随时可以开工，3 个 Claude Code worker 已就绪。' },
      ],
    };

    return {
      view: 'chat',
      convoId: 'g_album',
      rightOpen: true,
      rightTab: 'announce',
      search: '',
      draft: '',
      popover: null,
      dirFilter: 'all',
      typing: [],
      seen: {},
      modal: null,
      confirm: null,
      wizard: null,
      profileId: null,
      config: {
        text: JSON.stringify({ gateway: { name: 'solo-brave', port: 18789, instances: 3 }, defaultModel: 'deepseek-chat', channels: { internal_im: true, feishu: true, dingtalk: false }, nudge: { enabled: true, interval: '5m' } }, null, 2),
        versions: [
          { v: 2, time: '今天 09:12', note: '开启督促巡检默认间隔' },
          { v: 1, time: '昨天 22:10', note: '初始配置' },
        ],
        error: '',
      },
      channels: { feishu: true, dingtalk: false },
      groupForm: null,
      feed: [
        { time: '09:22', text: '群主 辛西亚 更新了项目公告', tone: 'warn' },
        { time: '09:21', text: '奥利维亚 产出了 8 条标题备选', tone: 'ok' },
        { time: '09:18', text: '盖茨 提交了技术设计.md', tone: 'ok' },
        { time: '09:15', text: '斯特拉 读取了 PRD.md', tone: '' },
        { time: '09:12', text: '辛西亚 开始思考', tone: '' },
      ],
      health: null,
      employees,
      convos,
      messages,
    };
  }

  // ── Lookups & mutations ─────────────────────────────────────────────────
  const findEmp = (id) => state.employees.find((e) => e.id === id);
  const activeConvo = () => state.convos[state.convoId];
  const pushMsg = (convoId, msg) => {
    if (!state.messages[convoId]) state.messages[convoId] = [];
    state.messages[convoId].push({ id: uid('m'), time: nowTime(), ...msg });
  };
  const addFeed = (text, tone = '') => {
    state.feed.unshift({ time: nowTime(), text, tone });
    if (state.feed.length > 60) state.feed.length = 60;
    if (state.view === 'chat' && state.rightTab === 'feed') refreshRight();
    if (state.view === 'office') scheduleOfficeRefresh();
  };
  const totalUnread = () => Object.values(state.convos).reduce((n, c) => n + (c.unread || 0), 0);

  function platBadge(emp) {
    const p = PLATFORMS[emp.platform];
    if (!p) return '';
    return `<span class="platform-badge ${p.cls}">${p.emoji} ${p.name}</span>`;
  }
  function ownerBadge(convo, empId) {
    if (!convo || convo.type !== 'group' || convo.ownerId !== empId) return '';
    return '<span class="owner-badge">★ 群主 · 主 R</span>';
  }

  // ── Toast ───────────────────────────────────────────────────────────────
  function toast(text, ico = 'check') {
    const root = document.getElementById('toast-root');
    const el = document.createElement('div');
    el.className = 'toast';
    el.innerHTML = `<span class="t-ico">${icon(ico)}</span><span>${esc(text)}</span>`;
    root.appendChild(el);
    setTimeout(() => { el.classList.add('out'); setTimeout(() => el.remove(), 260); }, 2600);
  }

  // ── Router: @ mentions & chain ──────────────────────────────────────────
  function parseMentions(text) {
    const lower = (text || '').toLowerCase();
    const out = [];
    for (const emp of state.employees) {
      const aliases = emp.aliases || [emp.name];
      if (aliases.some((a) => lower.includes('@' + String(a).toLowerCase()))) out.push(emp.id);
    }
    return [...new Set(out)];
  }

  function pickScript(emp, text, ctx) {
    const isRelay = ctx.depth > 0;
    const t = (text || '').toLowerCase();
    switch (emp.id) {
      case 'emp_cynthia':
        if (/同步|进度|安排|计划|牵头|巡检/.test(text)) return SCRIPTS.cynthia_sync;
        return SCRIPTS.cynthia_default;
      case 'emp_gates':
        return isRelay ? SCRIPTS.gates_relay : SCRIPTS.gates_direct;
      case 'emp_stella':
        if (isRelay) return SCRIPTS.stella_relay;
        return /风险|需求|prd/.test(t) ? SCRIPTS.stella_risk : SCRIPTS.stella_default;
      case 'emp_olivia':
        return isRelay ? SCRIPTS.olivia_relay : SCRIPTS.olivia_direct;
      case 'emp_summer':
        return isRelay ? SCRIPTS.summer_relay : SCRIPTS.summer_direct;
      case 'emp_emily':
        return SCRIPTS.emily_direct;
      default: {
        const team = emp.team || '团队';
        return { text: `收到「${String(text).slice(0, 26)}」，我（${emp.role}）来处理：先对齐上下文，再给出可交付的结果。` };
      }
    }
  }

  // ── Typing indicator ────────────────────────────────────────────────────
  function setTyping(convoId, empId, opts = {}) {
    state.typing = state.typing.filter((t) => !(t.convoId === convoId && t.empId === empId));
    state.typing.push({ convoId, empId, label: opts.label || '正在思考…', mode: opts.mode || '', startedAt: Date.now() });
    renderTypingFor(convoId);
  }
  function clearTyping(convoId, empId) {
    state.typing = state.typing.filter((t) => !(t.convoId === convoId && t.empId === empId));
    renderTypingFor(convoId);
  }
  function typingHTML(convoId) {
    return state.typing.filter((t) => t.convoId === convoId).map((t) => {
      const emp = findEmp(t.empId);
      if (!emp) return '';
      const secs = t.mode === 'claude' ? Math.max(0, Math.round((Date.now() - t.startedAt) / 1000)) : null;
      return `<div class="msg-row agent"><div class="msg-avatar" style="background:${emp.avatar.bg}">${emp.avatar.emoji}</div>
        <div class="msg-body"><div class="msg-meta"><span class="m-name">${esc(emp.name)}</span><span class="m-role">${esc(emp.role)}</span></div>
        <div class="typing-bubble"><span class="typing-dots"><i></i><i></i><i></i></span>${esc(t.label)}${secs !== null ? ` · ${secs}s` : ''}</div></div></div>`;
    }).join('');
  }
  function renderTypingFor(convoId) {
    if (state.view !== 'chat' || state.convoId !== convoId) return;
    const zone = document.getElementById('typing-zone');
    if (zone) {
      zone.innerHTML = typingHTML(convoId);
      const box = document.getElementById('messages');
      if (box) box.scrollTop = box.scrollHeight;
    }
  }
  function afterRefresh() {
    if (state.view === 'office') scheduleOfficeRefresh();
    if (state.view === 'chat' && state.rightTab === 'members') refreshRight();
  }
  function maybeRefreshChat(convoId) {
    if (state.view === 'chat' && state.convoId === convoId) refreshChat();
    else { refreshSidebar(); if (state.view === 'chat') refreshRight(); }
  }

  // ── Agent responses ─────────────────────────────────────────────────────
  async function runChain(convoId, targets, depth, visited, text, fromEmpId) {
    const convo = state.convos[convoId];
    if (!convo) return;
    for (const empId of targets) {
      const emp = findEmp(empId);
      if (!emp) continue;
      if (depth > MAX_HOPS) {
        pushMsg(convoId, { role: 'system', alert: true, text: `⛔ 防环保护：接力深度已达上限 ${MAX_HOPS}/${MAX_HOPS}，未触发 ${emp.name}` });
        addFeed(`防环保护触发：未触发 ${emp.name}`, 'hot');
        maybeRefreshChat(convoId);
        continue;
      }
      if (visited.has(empId)) {
        pushMsg(convoId, { role: 'system', text: `⛔ 防环保护：${emp.name} 已在本轮接力中出现过，跳过重复触发` });
        maybeRefreshChat(convoId);
        continue;
      }
      visited.add(empId);
      if (emp.real) {
        await runClaudeWorker(convoId, emp, text);
      } else {
        await respondScripted(convoId, emp, text, depth, visited, fromEmpId);
      }
    }
  }

  async function respondScripted(convoId, emp, text, depth, visited, fromEmpId) {
    const convo = state.convos[convoId];
    if (!convo) return;
    emp.busy = true;
    emp.activeSince = Date.now();
    emp.status = 'thinking';
    emp.activity = '思考中…';
    setTyping(convoId, emp.id, { label: '正在思考…' });
    addFeed(`${emp.name} 收到消息，开始思考`, '');
    afterRefresh();
    await sleep(620 + Math.random() * 320);

    const script = pickScript(emp, text, { depth, fromEmpId });
    if (script.tool) {
      emp.status = 'working';
      emp.activity = `调用工具 ${script.tool.name}…`;
      setTyping(convoId, emp.id, { label: `调用工具 ${script.tool.name} → ${script.tool.target}` });
      await sleep(500);
    } else {
      setTyping(convoId, emp.id, { label: '正在组织回复…' });
      await sleep(380);
    }
    clearTyping(convoId, emp.id);

    const chips = [];
    if (depth > 0) {
      chips.push({ type: 'relay', text: `深度 ${depth}/${MAX_HOPS} · 由 ${fromEmpId ? findEmp(fromEmpId)?.name || '上游员工' : '群主'} @ 触发` });
    }
    pushMsg(convoId, {
      role: 'agent', empId: emp.id, text: script.text,
      blocks: script.tool ? [{ type: 'tool', name: script.tool.name, target: script.tool.target, status: script.tool.dur || '0.4s' }] : [],
      chips,
    });
    convo.tokens = (convo.tokens || 0) + 320;
    emp.status = 'conversation';
    emp.activity = '';
    emp.busy = false;
    addFeed(`${emp.name} 回复了消息`, 'ok');
    maybeRefreshChat(convoId);
    setTimeout(() => {
      if (!emp.busy && emp.status === 'conversation') { emp.status = 'idle'; afterRefresh(); }
    }, 8000);

    if (script.relayTo) {
      const next = findEmp(script.relayTo);
      if (!next) return;
      if (depth + 1 > MAX_HOPS) {
        await sleep(220);
        pushMsg(convoId, { role: 'system', alert: true, text: `⛔ 防环保护：接力深度已达上限 ${MAX_HOPS}/${MAX_HOPS}，未继续触发 ${next.name}` });
        addFeed(`防环保护触发：未触发 ${next.name}`, 'hot');
        maybeRefreshChat(convoId);
      } else if (visited.has(script.relayTo)) {
        pushMsg(convoId, { role: 'system', text: `⛔ 防环保护：${next.name} 已在本轮接力中出现过，跳过重复触发` });
        maybeRefreshChat(convoId);
      } else {
        await sleep(360);
        await runChain(convoId, [script.relayTo], depth + 1, visited, script.relayHint || text, emp.id);
      }
    }
  }

  async function runClaudeWorker(convoId, emp, prompt) {
    const convo = state.convos[convoId];
    if (!convo) return;
    emp.busy = true;
    emp.activeSince = Date.now();
    emp.status = 'working';
    emp.activity = '调用本地 claude CLI…';
    setTyping(convoId, emp.id, { label: '正在本地执行 claude CLI…', mode: 'claude' });
    addFeed('Claude Code 开始真实执行', '');
    afterRefresh();
    const timer = setInterval(() => { if (state.view === 'chat' && state.convoId === convoId) renderTypingFor(convoId); }, 1000);

    let result;
    try {
      const resp = await fetch('/api/claude-code', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ prompt }),
      });
      result = await resp.json();
    } catch (err) {
      result = { ok: false, error: '无法连接本地执行服务。请在 demos/v31-prototype 目录运行 `python server.py`，并通过 http://localhost:8137 打开本页。' };
    }
    clearInterval(timer);
    clearTyping(convoId, emp.id);
    emp.busy = false;
    emp.status = 'idle';
    emp.activity = '';

    if (result && result.ok) {
      const dur = ((result.duration_ms || 0) / 1000).toFixed(1);
      const cost = result.cost_usd ? `$${Number(result.cost_usd).toFixed(4)}` : '';
      pushMsg(convoId, {
        role: 'agent', empId: emp.id, real: true,
        text: result.text || '（空回复）',
        blocks: [{ type: 'tool', name: 'claude -p', target: `--output-format json · ${result.turns || 1} turns${cost ? ' · ' + cost : ''}`, status: `${dur}s` }],
      });
      convo.tokens = (convo.tokens || 0) + 260;
      addFeed(`Claude Code 完成真实执行（${dur}s${cost ? ' · ' + cost : ''}）`, 'ok');
    } else {
      pushMsg(convoId, { role: 'agent', empId: emp.id, real: true, text: `⚠️ 执行失败：${result?.error || '未知错误'}` });
      addFeed('Claude Code 执行失败', 'hot');
    }
    maybeRefreshChat(convoId);
    afterRefresh();
  }

  // ── Message flow from human ─────────────────────────────────────────────
  function sendToConversation(convo, text) {
    if (!convo) return;
    let targets = [];
    let routeText = '';
    if (convo.type === 'dm') {
      targets = [convo.dmEmployeeId];
      routeText = `私聊直连：${findEmp(targets[0])?.name || ''}`;
    } else {
      targets = parseMentions(text);
      if (targets.length) {
        routeText = `@定向触发：${targets.map((id) => findEmp(id)?.name || id).join('、')}（只唤醒被 @ 的员工）`;
      } else if (convo.ownerId) {
        targets = [convo.ownerId];
        routeText = `未 @ → 群主兜底：${findEmp(convo.ownerId)?.name || ''}`;
      } else {
        routeText = '未 @ 且群组没有群主 → 无人响应';
      }
    }
    pushMsg(convo.id, { role: 'human', text, time: nowTime(), chips: [{ type: 'route', text: routeText }] });
    convo.tokens = (convo.tokens || 0) + 60;
    maybeRefreshChat(convo.id);
    if (!targets.length) return;
    runChain(convo.id, targets, 0, new Set(), text, null);
  }

  function sendCurrentDraft() {
    const input = document.getElementById('composer-input');
    const text = ((input ? input.value : state.draft) || '').trim();
    if (input) { input.value = ''; autoGrow(input); }
    state.draft = '';
    state.popover = null;
    renderPopover();
    if (!text) return;
    const convo = activeConvo();
    if (!convo) return;
    if (text.startsWith('/')) { handleSlash(text, convo); return; }
    sendToConversation(convo, text);
  }

  function sendQuick(text) {
    const input = document.getElementById('composer-input');
    if (input) { input.value = ''; autoGrow(input); }
    state.draft = ''; state.popover = null; renderPopover();
    sendToConversation(activeConvo(), text);
  }

  // ── Nudge / 督促 ────────────────────────────────────────────────────────
  async function runNudge(convoId) {
    const convo = state.convos[convoId];
    if (!convo || convo.type !== 'group' || !convo.ownerId) return;
    const owner = findEmp(convo.ownerId);
    if (!owner || owner.busy) return;
    const n = ++convo.nudge.checks;
    convo.nudge.lastRun = Date.now();
    addFeed(`群主 ${owner.name} 执行督促巡检 #${n}`, 'warn');
    owner.busy = true;
    owner.activeSince = Date.now();
    owner.status = 'thinking';
    owner.activity = '督促巡检中…';
    setTyping(convoId, owner.id, { label: '群主督促巡检中…' });
    afterRefresh();
    await sleep(800);
    clearTyping(convoId, owner.id);

    const mod = n % 4;
    if (mod === 2) {
      pushMsg(convoId, {
        role: 'agent', empId: owner.id, text: '@盖茨 你已经 6 分钟没有新进展了，卡在哪了？',
        chips: [{ type: 'relay', text: '督促 · 唤醒卡住的员工' }],
      });
      owner.busy = false; owner.status = 'conversation';
      maybeRefreshChat(convoId);
      const gates = findEmp('emp_gates');
      if (gates) {
        gates.busy = true; gates.activeSince = Date.now(); gates.status = 'working'; gates.activity = '响应督促，恢复推进…';
        setTyping(convoId, gates.id, { label: '响应督促，恢复推进…' });
        afterRefresh();
        await sleep(1300);
        clearTyping(convoId, gates.id);
        pushMsg(convoId, { role: 'agent', empId: gates.id, text: '刚卡在文生图接口限流，已切到备用接口，正在继续推进。' });
        gates.busy = false; gates.status = 'conversation';
        addFeed('盖茨 响应督促，恢复推进', 'ok');
        maybeRefreshChat(convoId);
        setTimeout(() => { if (!gates.busy && gates.status === 'conversation') { gates.status = 'idle'; afterRefresh(); } }, 7000);
      }
    } else if (mod === 3) {
      pushMsg(convoId, {
        role: 'agent', empId: owner.id, text: '盖茨 仍未回报新进展，连续督促未恢复 —— 我已升级，提醒人类介入。',
        chips: [{ type: 'relay', text: '督促 · 连续无进展，升级' }],
      });
      pushMsg(convoId, { role: 'system', alert: true, text: '🔔 督促升级：连续督促未恢复，已提醒你（人类）介入' });
      addFeed('督促升级 → 提醒人类介入', 'hot');
      toast('督促升级：需要你介入', 'bell');
      owner.busy = false; owner.status = 'conversation';
      maybeRefreshChat(convoId);
    } else {
      pushMsg(convoId, {
        role: 'agent', empId: owner.id, text: '📋 督促巡检：各线进度正常，无需督促。',
        chips: [{ type: 'relay', text: '督促 · 例行巡检' }],
      });
      owner.busy = false; owner.status = 'conversation';
      addFeed('督促巡检完成：进度正常', 'ok');
      maybeRefreshChat(convoId);
    }
    afterRefresh();
    setTimeout(() => { if (!owner.busy && owner.status === 'conversation') { owner.status = 'idle'; afterRefresh(); } }, 7000);
  }

  function nudgeTick() {
    if (state.view !== 'chat') return;
    const convo = activeConvo();
    if (!convo || convo.type !== 'group' || !convo.nudge || !convo.nudge.enabled) return;
    if (Date.now() - (convo.nudge.lastRun || 0) >= convo.nudge.interval * 1000) runNudge(convo.id);
  }

  // ── Context ops ─────────────────────────────────────────────────────────
  function sysMsg(convo, text, alert = false) {
    pushMsg(convo.id, { role: 'system', text, alert });
    maybeRefreshChat(convo.id);
  }

  function buildMarkdown(convo, msgs) {
    const lines = [`# ${convo.name} · 会话归档`, '', `- 归档时间：${new Date().toLocaleString('zh-CN')}`, `- 归档前上下文：${fmtTokens(convo.tokens || 0)} tokens`, '', '---', ''];
    for (const m of msgs) {
      if (m.role === 'date' || !m.text) continue;
      if (m.role === 'human') lines.push(`**我（CEO）** · ${m.time || ''}`, '', m.text, '');
      else if (m.role === 'agent') {
        const emp = findEmp(m.empId);
        lines.push(`**${emp ? emp.name : '员工'}（${emp ? emp.role : ''}）** · ${m.time || ''}`, '', m.text, '');
      } else lines.push(`> ${m.text}`, '');
    }
    return lines.join('\n');
  }

  function doContextOp(op, convo = activeConvo()) {
    if (!convo) return;
    if (op === 'compress') {
      const before = convo.tokens || 0;
      const after = Math.max(900, Math.round(before * 0.5));
      convo.tokens = after;
      sysMsg(convo, `🗜 上下文已压缩：${fmtTokens(before)} → ${fmtTokens(after)} tokens（消息不丢，仅压缩摘要）`);
      addFeed(`${convo.name} 上下文已压缩 ${fmtTokens(before)} → ${fmtTokens(after)}`, 'ok');
      toast('上下文已压缩 · 省下一半 token', 'compress');
      refreshRight();
    } else if (op === 'archive') {
      const msgs = state.messages[convo.id] || [];
      const name = `${convo.name}_${stampStr()}.md`;
      const md = buildMarkdown(convo, msgs);
      convo.archives = convo.archives || [];
      convo.archives.unshift({ id: uid('arc'), name, time: nowTime(), tokens: convo.tokens || 0, md });
      const before = convo.tokens || 0;
      state.messages[convo.id] = [{ role: 'system', text: `📦 已归档为 markdown：${name}（归档前 ${fmtTokens(before)} tokens）\n当前 Session 已清空重置，归档可在右侧「公告 / 资料」中下载或预览。` }];
      convo.tokens = 0;
      state.seen[convo.id] = 0;
      if (convo.type === 'group') state.rightTab = 'announce';
      addFeed(`${convo.name} 已归档 → ${name}`, 'warn');
      toast(`已归档：${name}`, 'archive');
      refreshChat({ animate: false });
      refreshRight();
    } else if (op === 'reset') {
      openConfirm({
        title: '重置当前 Session？',
        desc: '当前对话的消息与上下文将被清空，从头开始（外部平台上的员工和他们的记忆不受影响）。',
        okText: '确认重置', danger: true,
        onOk: () => {
          const c = activeConvo();
          state.messages[c.id] = [{ role: 'system', text: '🔄 Session 已重置，上下文从零开始（新 session）。' }];
          c.tokens = 0;
          state.seen[c.id] = 0;
          addFeed(`${c.name} Session 已重置`, 'warn');
          toast('Session 已重置', 'reset');
          refreshChat({ animate: false });
          refreshRight();
        },
      });
    }
  }

  function handleSlash(text, convo) {
    const t = text.trim();
    if (t.startsWith('/帮助')) {
      sysMsg(convo, '可用命令：/压缩上下文 · /归档 · /重置 · /切换模型 · /切换技能 · /统计用量 · /帮助');
    } else if (t.startsWith('/压缩')) {
      doContextOp('compress', convo);
    } else if (t.startsWith('/归档')) {
      doContextOp('archive', convo);
    } else if (t.startsWith('/重置')) {
      doContextOp('reset', convo);
    } else if (t.startsWith('/切换模型')) {
      openModal({ type: 'models' });
    } else if (t.startsWith('/切换技能')) {
      sysMsg(convo, '技能由员工所属平台提供：辛西亚 → 项目协调 / 督促巡检 / 会议纪要；盖茨 → 技术方案 / Claude Code 编排；斯特拉 → 需求洞察 / PRD。');
    } else if (t.startsWith('/统计用量')) {
      sysMsg(convo, `上下文用量约 ${fmtTokens(convo.tokens)} / ${fmtTokens(convo.limit)} tokens；本会话督促巡检已执行 ${convo.nudge?.checks || 0} 次。`);
    } else {
      sysMsg(convo, '未知命令，输入 / 查看可用命令。');
    }
  }

  // ── Rendering: rail / sidebar ───────────────────────────────────────────
  function railHTML() {
    const items = [
      { view: 'chat', icon: 'chat', label: '消息' },
      { view: 'directory', icon: 'users', label: '通讯录' },
      { view: 'office', icon: 'office', label: '龙虾办公室' },
    ];
    return `<nav class="rail panel">
      <div class="brand-mark" title="Solo Brave · AI 原生 IM">${icon('sparkles')}</div>
      <div class="rail-nav">
        ${items.map((it) => `<button class="rail-btn ${state.view === it.view ? 'active' : ''}" data-action="nav" data-view="${it.view}">${icon(it.icon)}<span class="tip">${it.label}</span>${it.view === 'chat' && totalUnread() > 0 ? '<span class="badge-dot"></span>' : ''}</button>`).join('')}
      </div>
      <div class="rail-spacer"></div>
      <button class="rail-btn" data-action="tour-open">${icon('book')}<span class="tip">演示剧本</span></button>
      <button class="rail-btn" data-action="demo-reset">${icon('reset')}<span class="tip">重置 Demo</span></button>
      <div class="rail-avatar" title="你 · CEO">你</div>
    </nav>`;
  }

  function sidebarInnerHTML() {
    const q = (state.search || '').trim().toLowerCase();
    const all = Object.values(state.convos);
    const match = (c) => !q || c.name.toLowerCase().includes(q) ||
      (c.type === 'dm' && (findEmp(c.dmEmployeeId)?.role || '').toLowerCase().includes(q));
    const groups = all.filter((c) => c.type === 'group' && match(c));
    const dms = all.filter((c) => c.type === 'dm' && match(c));

    const item = (c) => {
      const msgs = state.messages[c.id] || [];
      const last = [...msgs].reverse().find((m) => m.role !== 'date' && m.text);
      let preview = '';
      if (last) {
        if (last.role === 'human') preview = '我：' + last.text;
        else if (last.role === 'agent') preview = `${findEmp(last.empId)?.name || ''}：${last.text}`;
        else preview = last.text;
      }
      preview = preview.replace(/\s+/g, ' ');
      const emp = c.type === 'dm' ? findEmp(c.dmEmployeeId) : null;
      const owner = c.type === 'group' ? findEmp(c.ownerId) : null;
      const avatar = c.type === 'dm' && emp ? emp.avatar : (c.icon || AVATARS[0]);
      const plat = emp ? PLATFORMS[emp.platform] : null;
      const active = state.view === 'chat' && state.convoId === c.id;
      return `<div class="chat-item ${active ? 'active' : ''}" data-action="select-convo" data-convo="${c.id}">
        <div class="ci-avatar" style="background:${avatar.bg}">${avatar.emoji}${plat ? `<span class="mini-platform" style="background:${plat.color}">${plat.emoji}</span>` : ''}</div>
        <div class="ci-body">
          <div class="ci-name">${esc(c.name)}${c.type === 'group' && owner ? `<span class="ci-owner-star" title="群主 · 主持">★</span>` : ''}${emp ? `<span class="role">${esc(emp.role)}</span>` : ''}</div>
          <div class="ci-preview">${esc(preview || '暂无消息').slice(0, 90)}</div>
        </div>
        <div class="ci-meta">
          <span class="ci-time">${last ? esc(last.time || '') : ''}</span>
          ${c.unread ? `<span class="ci-unread">${c.unread}</span>` : ''}
        </div>
      </div>`;
    };

    return `
      <div class="side-head">
        <div class="brand-kicker"><span class="dot"></span>AI 原生 IM · v3.1 原型</div>
        <div class="brand-title">Solo Brave</div>
        <div class="brand-sub">你的 AI 团队通讯录与总台</div>
      </div>
      <div class="searchbox">${icon('search')}<input id="sidebar-search" placeholder="搜索项目组或员工…" value="${esc(state.search || '')}" /></div>
      <div class="side-actions"><button class="btn-create-group" data-action="new-group">${icon('plus')} 新建项目组</button></div>
      <div class="side-scroll">
        <div class="side-section-title"><span>项目组</span><span>${groups.length}</span></div>
        ${groups.map(item).join('') || '<div class="side-panel-tip" style="padding:8px 10px">没有匹配的项目组</div>'}
        <div class="side-section-title" style="margin-top:8px"><span>私聊</span><span>${dms.length}</span></div>
        ${dms.map(item).join('') || '<div class="side-panel-tip" style="padding:8px 10px">没有匹配的私聊</div>'}
      </div>
      <div class="side-user">
        <div class="su-avatar">你</div>
        <div class="su-body"><div class="su-name">你 · CEO</div><div class="su-sub">管理者 · 人在环路中</div></div>
        <div class="su-actions"><button class="mini-icon-btn" data-action="tour-open" title="演示剧本">${icon('book')}</button></div>
      </div>`;
  }

  function refreshSidebar() {
    const el = document.getElementById('sidebar');
    if (el) el.innerHTML = sidebarInnerHTML();
  }

  // ── Rendering: chat main ────────────────────────────────────────────────
  function chatHeaderHTML(convo) {
    if (convo.type === 'dm') {
      const emp = findEmp(convo.dmEmployeeId);
      if (!emp) return '';
      return `<header class="chat-header">
        <div class="ch-left">
          <div class="g-avatar" style="background:${emp.avatar.bg}">${emp.avatar.emoji}</div>
          <div class="g-title-wrap">
            <div class="g-name-row"><span class="g-name">${esc(emp.name)}</span>${platBadge(emp)}${emp.real ? '<span class="real-badge">真实 CLI</span>' : ''}</div>
            <div class="g-meta"><span>${esc(emp.role)}</span><span class="sep">·</span><span>${esc(emp.model)}</span><span class="sep">·</span><span>${STATUS_LABEL[emp.status] || ''}</span></div>
          </div>
        </div>
        <div class="ch-right" id="ch-right">
          <div class="ctx-bar">
            <button class="ctx-btn" data-action="ctx-op" data-op="compress">${icon('compress')}压缩</button>
            <button class="ctx-btn" data-action="ctx-op" data-op="archive">${icon('archive')}归档</button>
            <button class="ctx-btn danger" data-action="ctx-op" data-op="reset">${icon('reset')}重置</button>
          </div>
          <button class="icon-btn" data-action="toggle-right" title="收起 / 展开右侧面板">${icon('panel')}</button>
        </div>
      </header>`;
    }
    const owner = findEmp(convo.ownerId);
    const nudge = convo.nudge || { enabled: false, interval: 30, checks: 0 };
    return `<header class="chat-header">
      <div class="ch-left">
        <div class="g-avatar" style="background:${(convo.icon || AVATARS[0]).bg}">${(convo.icon || AVATARS[0]).emoji}</div>
        <div class="g-title-wrap">
          <div class="g-name-row">
            <span class="g-name">${esc(convo.name)}</span>
            ${owner ? `<span class="owner-chip">★ 群主 · ${esc(owner.name)}</span>` : ''}
          </div>
          <div class="g-meta">
            <span>${convo.members.length} 位成员</span><span class="sep">·</span><span>临时项目组</span><span class="sep">·</span>
            <span>${nudge.enabled ? `督促巡检已开启（每 ${nudge.interval < 60 ? nudge.interval + ' 秒' : (nudge.interval / 60) + ' 分钟'}）` : '督促巡检未开启'}</span>
          </div>
        </div>
      </div>
      <div class="ch-right" id="ch-right">
        <div class="nudge-wrap" title="IM 侧定时器只唤醒群主检查进度，不给所有 Agent 设心跳">
          <span class="label">${icon('bell')}督促</span>
          <button class="switch ${nudge.enabled ? 'on' : ''}" data-action="toggle-nudge" aria-label="切换督促巡检"></button>
          <select class="nudge-interval" data-action="nudge-interval" title="巡检间隔（演示可调）">
            ${[30, 180, 300, 600, 1800].map((s) => `<option value="${s}" ${nudge.interval === s ? 'selected' : ''}>${s < 60 ? s + ' 秒 · 演示' : (s / 60) + ' 分钟'}</option>`).join('')}
          </select>
          <button class="ctx-btn" data-action="nudge-now" title="立即让群主巡检一次">${icon('zap')}立即督促</button>
        </div>
        <div class="ctx-bar">
          <button class="ctx-btn" data-action="ctx-op" data-op="compress">${icon('compress')}压缩</button>
          <button class="ctx-btn" data-action="ctx-op" data-op="archive">${icon('archive')}归档</button>
          <button class="ctx-btn danger" data-action="ctx-op" data-op="reset">${icon('reset')}重置</button>
        </div>
        <button class="icon-btn" data-action="toggle-right" title="收起 / 展开右侧面板">${icon('panel')}</button>
      </div>
    </header>`;
  }

  function announcementHTML(convo) {
    if (convo.type !== 'group' || !convo.announcement) return '';
    const a = convo.announcement;
    return `<div class="announcement-bar" data-action="open-announcement" title="点击查看群公告与项目文档">
      <span class="pin">${icon('pin')}</span>
      <span class="ann-label">群公告</span>
      <span class="ann-text">${esc(a.title)} — <code>${esc(a.path)}</code></span>
      <span class="ann-more">${a.docs.length} 份文档</span>
      <span class="chev">${icon('chevron')}</span>
    </div>`;
  }

  function chipsHTML(chips = []) {
    return chips.map((c) => {
      if (c.type === 'route') return `<div class="route-chip"><b>路由</b> · ${esc(c.text)}</div>`;
      if (c.type === 'relay') {
        const isNudge = String(c.text).startsWith('督促');
        return `<div class="relay-chip"><b>${isNudge ? '督促' : 'Agent 互 @'}</b> · ${esc(isNudge ? String(c.text).replace(/^督促\s*·\s*/, '') : c.text)}</div>`;
      }
      if (c.type === 'blocked') return `<div class="relay-chip blocked"><b>⛔ 防环保护</b> · ${esc(c.text)}</div>`;
      return '';
    }).join('');
  }

  function toolBlocksHTML(blocks = []) {
    return blocks.map((b) => {
      if (b.type !== 'tool') return '';
      const ico = b.name.includes('claude') ? 'cpu' : b.name.includes('write') ? 'edit' : 'file';
      return `<div class="tool-card"><span class="t-ico">${icon(ico)}</span><span class="t-name">${esc(b.name)}</span><span class="t-target">${esc(b.target)}</span><span class="t-status">${esc(b.status || '')}</span></div>`;
    }).join('');
  }

  function messageHTML(m, fresh, delayMs = 0) {
    const f = fresh ? 'fresh' : '';
    if (m.role === 'date') return `<div class="date-chip">${esc(m.text)}</div>`;
    if (m.role === 'system') {
      return `<div class="sys-chip ${m.alert ? 'alert' : ''} ${f}" ${fresh ? `style="animation-delay:${delayMs}ms"` : ''}>${esc(m.text)}</div>`;
    }
    if (m.role === 'human') {
      return `<div class="msg-row human ${f}" ${fresh ? `style="animation-delay:${delayMs}ms"` : ''}>
        <div class="msg-avatar" style="background:var(--grad-royal)">你</div>
        <div class="msg-body">
          <div class="msg-meta"><span>${esc(m.time || '')}</span><span>CEO</span><span class="m-name">你</span></div>
          <div class="bubble">${rich(m.text || '')}</div>
          ${chipsHTML(m.chips)}
        </div>
      </div>`;
    }
    // agent
    const emp = findEmp(m.empId) || { name: '员工', role: '', avatar: AVATARS[0], platform: 'openclaw' };
    const convo = activeConvo();
    return `<div class="msg-row agent ${f}" ${fresh ? `style="animation-delay:${delayMs}ms"` : ''}>
      <div class="msg-avatar" style="background:${emp.avatar.bg}" data-action="open-profile" data-emp="${emp.id}" title="查看 ${esc(emp.name)} 的身份名片">${emp.avatar.emoji}</div>
      <div class="msg-body">
        <div class="msg-meta">
          <span class="m-name">${esc(emp.name)}</span><span class="m-role">${esc(emp.role)}</span>
          ${platBadge(emp)}${ownerBadge(convo, emp.id)}${m.real ? '<span class="real-badge">真实 CLI</span>' : ''}
          <span>${esc(m.time || '')}</span>
        </div>
        <div class="bubble">${rich(m.text || '')}${toolBlocksHTML(m.blocks)}</div>
        ${chipsHTML(m.chips)}
      </div>
    </div>`;
  }

  function messagesHTML(convo, animateFrom = Infinity) {
    const msgs = state.messages[convo.id] || [];
    if (!msgs.length) return '<div class="empty-state">还没有消息。发一条试试，或点下方的快捷测试 👇</div>';
    let freshIdx = 0;
    return msgs.map((m, i) => {
      const fresh = i >= animateFrom;
      const delay = animateFrom === 0 ? Math.min(10, freshIdx++) * 28 : 0;
      return messageHTML(m, fresh, delay);
    }).join('');
  }

  function quickChipsFor(convo) {
    if (!convo) return [];
    if (convo.id === 'g_album') {
      return [
        { text: '大家同步一下当前进度', label: '不 @ → 试试群主兜底 + 接力', hot: true },
        { text: '@斯特拉 需求还有什么风险？', label: '@斯特拉 · 需求风险' },
        { text: '@盖茨 技术方案有结论了吗？', label: '@盖茨 · 技术方案' },
        { text: '@ClaudeCode 用一句话介绍你自己', label: '⚡ @ClaudeCode 真实执行', hot: true },
      ];
    }
    if (convo.type === 'dm' && convo.dmEmployeeId === 'emp_claude') {
      return [
        { text: '用一句话证明你是真实运行的 Claude Code', label: '⚡ 真实执行测试', hot: true },
        { text: '看一下当前工作目录里有什么文件', label: '让它读工作目录' },
      ];
    }
    if (convo.type === 'dm') {
      const emp = findEmp(convo.dmEmployeeId);
      if (emp?.id === 'emp_cynthia') return [{ text: '同步一下当前进度', label: '同步进度' }];
      return [{ text: '在吗？说一下你手头的进展', label: '问进展' }];
    }
    return [
      { text: '大家同步一下当前进度', label: '不 @ → 群主兜底', hot: true },
      { text: '@盖茨 说一下技术方案', label: '@盖茨' },
    ];
  }

  function composerHTML(convo) {
    const chips = quickChipsFor(convo);
    return `<div class="composer-wrap" id="composer-wrap">
      <div class="quick-chips">
        ${chips.map((c) => `<button class="chip-btn ${c.hot ? 'hot' : ''}" data-action="quick-chip" data-text="${esc(c.text)}">${esc(c.label)}</button>`).join('')}
      </div>
      <div class="composer">
        <textarea id="composer-input" class="composer-input" rows="1" placeholder="输入消息，@ 提及员工（@谁谁响应），/ 使用命令…">${esc(state.draft || '')}</textarea>
        <div class="composer-tools">
          <button class="tool-btn" data-action="insert-at" title="@ 提及员工">${icon('at')}</button>
          <button class="tool-btn" data-action="insert-slash" title="/ 命令">${icon('slash')}</button>
        </div>
        <button class="send-btn" data-action="send" title="发送（Enter）">${icon('send')}</button>
      </div>
      <div id="popover-slot"></div>
    </div>`;
  }

  function chatHTML(convo) {
    return `<section class="main panel" id="main-panel">
      <div id="chat-top">${chatHeaderHTML(convo)}${announcementHTML(convo)}</div>
      <div class="messages" id="messages">${messagesHTML(convo, 0)}<div id="typing-zone">${typingHTML(convo.id)}</div></div>
      ${composerHTML(convo)}
    </section>`;
  }

  function refreshChat(opts = {}) {
    const convo = activeConvo();
    if (!convo || state.view !== 'chat') return;
    const top = document.getElementById('chat-top');
    if (top) top.innerHTML = chatHeaderHTML(convo) + announcementHTML(convo);
    const box = document.getElementById('messages');
    if (box) {
      const seen = state.seen[convo.id];
      const from = opts.reset ? 0 : (seen === undefined ? 0 : (opts.animate === false ? Infinity : seen));
      box.innerHTML = messagesHTML(convo, from) + `<div id="typing-zone">${typingHTML(convo.id)}</div>`;
      state.seen[convo.id] = (state.messages[convo.id] || []).length;
      if (!opts.keepScroll) box.scrollTop = box.scrollHeight;
    }
    refreshSidebar();
    refreshRight();
  }

  // ── Rendering: right panel ──────────────────────────────────────────────
  function rightTabsFor(convo) {
    return convo.type === 'group'
      ? [{ k: 'announce', label: '公告' }, { k: 'members', label: '成员' }, { k: 'feed', label: '动态' }]
      : [{ k: 'announce', label: '资料' }, { k: 'feed', label: '动态' }];
  }

  function meterCardHTML(convo) {
    const pct = Math.min(100, Math.max(2, ((convo.tokens || 0) / (convo.limit || 200000)) * 100));
    const hint = (convo.tokens || 0) === 0
      ? '新 session · 上下文从零开始'
      : `占上限 ${(((convo.tokens || 0) / (convo.limit || 200000)) * 100).toFixed(1)}% · 可压缩 / 归档 / 重置`;
    return `<div class="card">
      <div class="card-title">${icon('zap')} 上下文用量</div>
      <div class="meter-wrap">
        <div class="meter-row"><span class="big">${fmtTokens(convo.tokens || 0)}</span><span class="of">/ ${fmtTokens(convo.limit || 200000)} tokens</span></div>
        <div class="meter-track"><div class="meter-fill" style="width:${pct}%"></div></div>
        <div class="meter-hint">${esc(hint)}</div>
      </div>
    </div>`;
  }

  function archivesCardHTML(convo) {
    if (!convo.archives || !convo.archives.length) return '';
    return `<div class="card">
      <div class="card-title">${icon('archive')} 归档 · 资产</div>
      ${convo.archives.map((a, i) => `<div class="doc-item" style="margin-top:6px">
        <span class="d-ico">${icon('archive')}</span>
        <span class="d-name" title="${esc(a.name)}">${esc(a.name)}</span>
        <button class="ctx-btn" data-action="archive-preview" data-idx="${i}" title="预览">${icon('eye')}</button>
        <button class="ctx-btn" data-action="archive-download" data-idx="${i}" title="下载 markdown">${icon('download')}</button>
      </div>`).join('')}
    </div>`;
  }

  function memberItemHTML(convo, emp) {
    const active = state.convoId && convo; // no-op ref
    return `<div class="member-item" data-action="open-profile" data-emp="${emp.id}" style="cursor:pointer">
      <div class="mi-avatar" style="background:${emp.avatar.bg}">${emp.avatar.emoji}</div>
      <div class="mi-body">
        <div class="mi-name">${esc(emp.name)}${convo.ownerId === emp.id ? '<span class="owner-badge">★ 群主</span>' : ''}</div>
        <div class="mi-role">${esc(emp.role)} · ${esc(emp.model)}</div>
      </div>
      <div class="mi-status"><span class="status-dot ${emp.status}"></span>${STATUS_LABEL[emp.status] || ''}</div>
    </div>`;
  }

  function rightInnerHTML(convo) {
    const tabs = rightTabsFor(convo);
    let tab = state.rightTab;
    if (!tabs.some((t) => t.k === tab)) tab = tabs[0].k;
    let body = '';

    if (tab === 'announce') {
      if (convo.type === 'group') {
        const a = convo.announcement;
        const owner = findEmp(convo.ownerId);
        body = `
          <div class="card">
            <div class="card-title">${icon('pin')} 群公告 · 共享工作区</div>
            <div class="ann-card-body">${esc(a.title)}<br/><span class="ann-path">${esc(a.path)}</span></div>
            <div class="doc-list">
              ${a.docs.map((d, i) => `<div class="doc-item" data-action="doc-open" data-idx="${i}"><span class="d-ico">${icon('file')}</span><span class="d-name">${esc(d.name)}</span><span class="d-size">${esc(d.size)}</span></div>`).join('')}
            </div>
          </div>
          ${meterCardHTML(convo)}
          ${archivesCardHTML(convo)}
          ${owner ? `<div class="card">
            <div class="card-title">${icon('star')} 群主 · 主 R</div>
            <div class="member-item" data-action="open-profile" data-emp="${owner.id}" style="cursor:pointer">
              <div class="mi-avatar" style="background:${owner.avatar.bg}">${owner.avatar.emoji}</div>
              <div class="mi-body"><div class="mi-name">${esc(owner.name)}</div><div class="mi-role">${esc(owner.role)}</div></div>
              <div class="mi-status"><span class="status-dot ${owner.status}"></span>${STATUS_LABEL[owner.status] || ''}</div>
            </div>
            <div class="meter-hint">接收未 @ 的消息并兜底；可 @ 任何员工；督促巡检只唤醒群主。</div>
          </div>` : ''}`;
      } else {
        const emp = findEmp(convo.dmEmployeeId);
        if (emp) {
          const pl = PLATFORMS[emp.platform];
          body = `
            <div class="card">
              <div class="card-title">${icon('users')} 联系人</div>
              <div class="member-item" data-action="open-profile" data-emp="${emp.id}" style="cursor:pointer">
                <div class="mi-avatar" style="background:${emp.avatar.bg}">${emp.avatar.emoji}</div>
                <div class="mi-body"><div class="mi-name">${esc(emp.name)} ${platBadge(emp)}</div><div class="mi-role">${esc(emp.role)}</div></div>
              </div>
              <div class="doc-list" style="margin-top:8px">
                <div class="info-cell"><div class="k">安置端点</div><div class="v mono">${esc(emp.placement.endpoint)}</div></div>
                <div class="info-cell"><div class="k">工作目录</div><div class="v mono">${esc(emp.placement.workspace)}</div></div>
                <div class="info-cell"><div class="k">模型</div><div class="v">${esc(emp.model)}</div></div>
              </div>
            </div>
            ${meterCardHTML(convo)}
            ${archivesCardHTML(convo)}
            <div class="card"><div class="card-title">${icon('layers')} 所属平台</div><div class="ann-card-body">${esc(pl.desc)}</div></div>`;
        }
      }
    } else if (tab === 'members') {
      const members = convo.members.map(findEmp).filter(Boolean);
      body = `<div class="card">
        <div class="card-title">${icon('users')} 项目组成员 · ${members.length}</div>
        ${members.map((emp) => memberItemHTML(convo, emp)).join('')}
      </div>
      <div class="side-panel-tip">点击成员查看身份名片 · @ 谁触发谁，未 @ 由群主兜底。</div>`;
    } else {
      body = `<div class="card">
        <div class="card-title">${icon('zap')} 实时动态</div>
        ${(state.feed || []).map((f) => `<div class="feed-item"><span class="ft">${esc(f.time)}</span><span class="fdot ${esc(f.tone || '')}"></span><span>${esc(f.text)}</span></div>`).join('')}
      </div>`;
    }

    return `<div class="right-tabs">
        ${tabs.map((t) => `<button class="tab ${tab === t.k ? 'active' : ''}" data-action="right-tab" data-tab="${t.k}">${t.label}</button>`).join('')}
      </div>
      <div class="right-body">${body}</div>`;
  }

  function refreshRight() {
    const inner = document.getElementById('right-inner');
    const convo = activeConvo();
    if (inner && convo) inner.innerHTML = rightInnerHTML(convo);
  }

  // ── Rendering: directory ────────────────────────────────────────────────
  function directoryInner() {
    const filters = [
      { k: 'all', label: '全部', n: state.employees.length },
      { k: 'openclaw', label: '🦞 OpenClaw', n: state.employees.filter((e) => e.platform === 'openclaw').length },
      { k: 'hermes', label: '🔮 Hermes', n: state.employees.filter((e) => e.platform === 'hermes').length },
      { k: 'claude_code', label: '⚡ 工人', n: state.employees.filter((e) => e.platform === 'claude_code').length },
    ];
    const list = state.employees.filter((e) => state.dirFilter === 'all' || e.platform === state.dirFilter);
    const cards = list.map((emp, i) => {
      const pl = PLATFORMS[emp.platform];
      return `<div class="emp-card" title="点击查看身份名片：安置端点 / 角色文档 / 灵魂设定" style="--card-accent:${emp.avatar.bg};animation-delay:${Math.min(i, 8) * 35}ms" data-action="open-profile" data-emp="${emp.id}">
        <div class="emp-card-top">
          <div class="emp-avatar" style="background:${emp.avatar.bg}">${emp.avatar.emoji}<span class="st-ring" style="background:${emp.status === 'idle' ? '#c9c5d8' : emp.status === 'thinking' ? '#f59e0b' : emp.status === 'working' ? '#10b981' : '#6d5cff'}"></span></div>
          <div style="min-width:0">
            <div class="emp-name">${esc(emp.name)} ${emp.real ? '<span class="real-badge">真实 CLI</span>' : ''}</div>
            <div class="emp-role">${esc(emp.role)} · ${esc(emp.team)}</div>
          </div>
        </div>
        <div class="emp-tags">${emp.tags.map((t, idx) => `<span class="tag ${idx === 1 ? 'coral' : idx === 2 ? 'teal' : ''}">${esc(t)}</span>`).join('')}${platBadge(emp)}</div>
        <div class="emp-card-foot">
          <span><span class="status-dot ${emp.status}"></span> ${STATUS_LABEL[emp.status] || ''}</span>
          <span class="emp-model">${esc(emp.model)}</span>
        </div>
      </div>`;
    }).join('');

    return `<section class="main panel scrollable" id="main-panel">
      <div class="view">
        <div class="view-head">
          <div>
            <div class="view-kicker">通讯录 · Directory</div>
            <h1 class="view-title">数字员工名录</h1>
            <div class="view-sub">身份名片在这里，大脑与记忆住在各自的平台。<b style="color:var(--violet)">点任意卡片或头像</b>可查看安置端点 / 角色文档 / 灵魂设定；点「新建员工」把它安置到 OpenClaw / Hermes / Claude Code。</div>
          </div>
          <div class="view-actions">
            <button class="btn btn-primary" data-action="open-wizard">${icon('plus')} 新建员工</button>
          </div>
        </div>
        <div class="filter-row">
          ${filters.map((f) => `<button class="filter-chip ${state.dirFilter === f.k ? 'active' : ''}" data-action="dir-filter" data-filter="${f.k}">${f.label} · ${f.n}</button>`).join('')}
        </div>
        <div class="dir-grid">${cards || '<div class="empty-state">这个平台还没有员工</div>'}</div>
      </div>
    </section>`;
  }

  // ── Rendering: office ───────────────────────────────────────────────────
  function officeCardHTML(emp, cls, activityOf, isTop) {
    const showRing = cls === 'working' || cls === 'chatting';
    const showWave = cls === 'working';
    return `<div class="emp-mini ${cls} status-${emp.status} ${isTop ? 'top-busy' : ''}" data-emp-mini="${emp.id}">
      <div class="emp-avatar-wrap">
        ${showRing ? '<span class="em-ring"></span>' : ''}
        <span class="em-avatar" style="background:${emp.avatar.bg}">${emp.avatar.emoji}</span>
      </div>
      <div class="em-body">
        <div class="em-name">${esc(emp.name)}${isTop ? '<span class="busy-flag">🔥 最忙</span>' : ''}<span class="em-role">${esc(emp.role)}</span></div>
        <div class="em-act">${esc(activityOf(emp))}</div>
      </div>
      ${showWave ? '<span class="em-wave"><i></i><i></i><i></i></span>' : ''}
    </div>`;
  }

  function officeZoneHTML(title, ico, desc, list, cls, activityOf) {
    const cards = list.map((emp, idx) => officeCardHTML(emp, cls, activityOf, cls === 'working' && idx === 0)).join('');
    return `<div class="zone ${cls}">
      <div class="zone-head">
        <div class="zone-title"><span class="zi">${icon(ico)}</span>${title} <span style="color:var(--muted);font-weight:600;font-size:11.5px">${list.length}</span></div>
        <div class="zone-desc">${desc}</div>
      </div>
      ${cards ? `<div class="zone-cards ${cls === 'working' ? 'big' : ''}">${cards}</div>` : '<div class="empty-hint">暂时没有人在这个区域</div>'}
    </div>`;
  }

  function idleDockHTML(idle) {
    return `<div class="idle-dock">
      <div class="idle-head">
        <div class="zone-title"><span class="zi">${icon('coffee')}</span>休闲区 <span class="idle-count">${idle.length} 位排队休息中</span></div>
        <div class="idle-tip">有人开始工作就会自动「升上去」置顶 · 越忙越靠前</div>
      </div>
      <div class="idle-queue">
        ${idle.map((emp) => `<div class="idle-chip" data-emp-mini="${emp.id}">
          <span class="ic-avatar" style="background:${emp.avatar.bg}">${emp.avatar.emoji}</span>
          <span class="ic-name">${esc(emp.name)}</span>
          <span class="ic-role">${esc(emp.role)}</span>
        </div>`).join('') || '<span class="empty-hint">大家都在忙 ✨</span>'}
      </div>
    </div>`;
  }

  function officeInner() {
    const emps = state.employees;
    // 谁刚开始忙 / 最忙 → 置顶到第一位
    const working = emps.filter((e) => e.status === 'working' || e.status === 'thinking')
      .sort((a, b) => (b.activeSince || 0) - (a.activeSince || 0));
    const chatting = emps.filter((e) => e.status === 'conversation')
      .sort((a, b) => (b.activeSince || 0) - (a.activeSince || 0));
    const idle = emps.filter((e) => e.status === 'idle' || e.status === 'offline');
    const online = emps.filter((e) => e.status !== 'offline').length;

    const stats = [
      { cls: 'working', label: '在线员工', value: online, sub: '全部安置就绪' },
      { cls: 'thinking', label: '工作中', value: working.length, sub: '后台执行：读文件 / 调工具 / 写文档' },
      { cls: 'chatting', label: '对话中', value: chatting.length, sub: '正在频道里回复你' },
      { cls: 'idle', label: '休息中', value: idle.length, sub: '在底部排队待命，随时可以被 @' },
    ];

    return `<div class="view office-view">
      <div class="view-head">
        <div>
          <div class="view-kicker">龙虾办公室 · Office</div>
          <h1 class="view-title">上帝视角</h1>
          <div class="view-sub">谁在思考、谁在读文件、谁在调工具 —— 一眼看清。刚开始忙的员工自动置顶到第一位，其他人下移；休闲的员工在底部排队等活。</div>
        </div>
        <div class="view-actions">
          <button class="btn btn-soft" data-action="ops-config">${icon('edit')} 编辑核心配置</button>
          <button class="btn btn-primary" data-action="ops-restart">${icon('reset')} 重启网关</button>
        </div>
      </div>

      <div class="office-stats">
        ${stats.map((s) => `<div class="stat-tile ${s.cls}">
          <div class="st-glow"></div>
          <div class="st-label">${esc(s.label)}</div>
          <div class="st-value">${s.value}</div>
          <div class="st-sub">${esc(s.sub)}</div>
        </div>`).join('')}
      </div>

      <div class="office-layout">
        <div class="office-zones">
          ${officeZoneHTML('办公区', 'office', '在后台认真干活：刚开始忙的置顶到第一位，越忙越靠前', working, 'working', (e) => e.activity || '处理任务中…')}
          ${officeZoneHTML('对话区', 'message', '正在频道 / 私聊里跟你对话', chatting, 'chatting', () => '正在回复消息')}
        </div>
        <div class="office-side">
          <div class="card feed-card" style="margin-top:0">
            <div class="card-title">${icon('zap')} 实时动态</div>
            <div class="feed-list">${(state.feed || []).map((f) => `<div class="feed-item"><span class="ft">${esc(f.time)}</span><span class="fdot ${esc(f.tone || '')}"></span><span>${esc(f.text)}</span></div>`).join('')}</div>
          </div>
          <div class="card">
            <div class="card-title">${icon('cpu')} 运维控制</div>
            <div class="ops-grid">
              <button class="ops-btn" data-action="ops-restart">${icon('reset')} 重启网关</button>
              <button class="ops-btn" data-action="ops-config">${icon('edit')} 核心配置</button>
              <button class="ops-btn" data-action="ops-models">${icon('layers')} 模型配置</button>
              <button class="ops-btn" data-action="ops-channels">${icon('share')} 渠道配置</button>
            </div>
            <div class="meter-hint" style="margin-top:9px">配置版本自动保存 + 格式校验；改错可回溯。</div>
          </div>
          <div class="card">
            <div class="card-title">${icon('clock')} 定时任务</div>
            <div class="cron-item"><span class="cron-time">每日 09:00</span>日报检查 · 群主 辛西亚</div>
            <div class="cron-item"><span class="cron-time">每日 20:00</span>项目归档提醒</div>
            <div class="cron-item"><span class="cron-time">每周一 10:00</span>周报汇总 · 艾米丽</div>
          </div>
        </div>
      </div>
    </div>
    ${idleDockHTML(idle)}`;
  }

  function officeHTML() {
    return `<section class="main panel office-main" id="main-panel"><div id="office-content">${officeInner()}</div></section>`;
  }

  let officeScheduled = false;
  function scheduleOfficeRefresh() {
    if (officeScheduled) return;
    officeScheduled = true;
    requestAnimationFrame(() => {
      officeScheduled = false;
      if (state.view === 'office') refreshOffice();
    });
  }

  function refreshOffice() {
    const el = document.getElementById('office-content');
    if (!el) return;
    // FLIP：记录旧位置 → 重渲染 → 动画到新位置（置顶 / 下移 / 从休闲区升上去的动效）
    const prev = new Map();
    el.querySelectorAll('[data-emp-mini]').forEach((n) => prev.set(n.dataset.empMini, n.getBoundingClientRect()));
    el.innerHTML = officeInner();
    el.querySelectorAll('[data-emp-mini]').forEach((n) => {
      const p = prev.get(n.dataset.empMini);
      if (!p) { n.classList.add('fresh'); return; }
      const now = n.getBoundingClientRect();
      const dx = p.left - now.left;
      const dy = p.top - now.top;
      if (Math.abs(dx) > 1 || Math.abs(dy) > 1) {
        n.style.transition = 'none';
        n.style.transform = `translate(${dx}px, ${dy}px)`;
        requestAnimationFrame(() => requestAnimationFrame(() => {
          n.style.transition = 'transform .55s cubic-bezier(.22,1,.36,1)';
          n.style.transform = '';
          setTimeout(() => { n.style.transition = ''; }, 620);
        }));
      }
    });
  }

  // ── Rendering: top-level ────────────────────────────────────────────────
  function render() {
    const app = document.getElementById('app');
    const convo = activeConvo();
    const isChat = state.view === 'chat';
    if (!isChat) state.rightOpen = false;
    const noRight = !(isChat && state.rightOpen);
    let mainHTML = '';
    if (isChat && convo) mainHTML = chatHTML(convo);
    else if (state.view === 'directory') mainHTML = directoryInner();
    else if (state.view === 'office') mainHTML = officeHTML();
    else mainHTML = chatHTML(convo);

    app.innerHTML = `<div class="app ${noRight ? 'no-right' : ''}">
      ${railHTML()}
      <aside class="sidebar panel" id="sidebar">${sidebarInnerHTML()}</aside>
      ${mainHTML}
      ${isChat && convo && state.rightOpen ? `<aside class="right panel" id="right"><div id="right-inner" style="display:flex;flex-direction:column;min-height:0;flex:1">${rightInnerHTML(convo)}</div></aside>` : ''}
    </div>`;

    if (isChat && convo) {
      state.seen[convo.id] = (state.messages[convo.id] || []).length;
      const box = document.getElementById('messages');
      if (box) box.scrollTop = box.scrollHeight;
      const input = document.getElementById('composer-input');
      if (input) { autoGrow(input); }
    }
  }

  // ── Composer helpers ────────────────────────────────────────────────────
  function autoGrow(el) {
    el.style.height = 'auto';
    el.style.height = Math.min(120, el.scrollHeight) + 'px';
  }

  function updatePopover(input) {
    const val = input.value;
    const caret = input.selectionStart ?? val.length;
    const before = val.slice(0, caret);
    let pop = null;
    const slashM = before.match(/^\/(\S*)$/);
    const mentionM = before.match(/(?:^|\s)@([^\s@]{0,14})$/);
    if (slashM) {
      const q = slashM[1].toLowerCase();
      pop = { kind: 'slash', items: COMMANDS.filter((c) => c.cmd.slice(1).toLowerCase().includes(q)) };
    } else if (mentionM) {
      const q = mentionM[1].toLowerCase();
      pop = {
        kind: 'mention',
        items: state.employees.filter((e) => !q || e.name.toLowerCase().includes(q) || e.en.toLowerCase().includes(q) || e.handle.includes(q)),
      };
    }
    state.popover = pop;
    renderPopover();
  }

  function renderPopover() {
    const slot = document.getElementById('popover-slot');
    if (!slot) return;
    const pop = state.popover;
    if (!pop || !pop.items.length) { slot.innerHTML = ''; return; }
    if (pop.kind === 'mention') {
      slot.innerHTML = `<div class="popover">
        <div class="pop-head">@ 提及员工 · 只唤醒被 @ 的人</div>
        ${pop.items.map((e) => `<div class="pop-item" data-action="pick-mention" data-emp="${e.id}">
          <span class="pa" style="background:${e.avatar.bg}">${e.avatar.emoji}</span>
          <span class="pn">${esc(e.name)}</span>
          <span class="pr">${esc(e.role)}</span>
        </div>`).join('')}
      </div>`;
    } else {
      slot.innerHTML = `<div class="popover">
        <div class="pop-head">/ 命令 · 上下文与 session</div>
        ${pop.items.map((c) => `<div class="pop-item" data-action="pick-slash" data-cmd="${esc(c.cmd)}">
          <span class="cmd">${esc(c.cmd)}</span><span class="cmd-desc">${esc(c.desc)}</span>
        </div>`).join('')}
      </div>`;
    }
  }

  function insertChar(ch) {
    const input = document.getElementById('composer-input');
    if (!input) return;
    const start = input.selectionStart ?? input.value.length;
    const end = input.selectionEnd ?? input.value.length;
    input.value = input.value.slice(0, start) + ch + input.value.slice(end);
    const pos = start + ch.length;
    input.focus();
    input.setSelectionRange(pos, pos);
    state.draft = input.value;
    autoGrow(input);
    updatePopover(input);
  }

  // ── Modals ──────────────────────────────────────────────────────────────
  function openModal(m) { state.modal = m; renderOverlay(); }
  function closeModal() {
    if (state.modal && state.modal.locked) return;
    state.modal = null; state.confirm = null; renderOverlay();
  }
  function openConfirm(c) { state.confirm = c; state.modal = { type: 'confirm' }; renderOverlay(); }

  function overlayWrap(inner, extraCls = '') {
    return `<div class="overlay"><div class="modal ${extraCls}" role="dialog" aria-modal="true">${inner}</div></div>`;
  }
  function modalHead(ico, title, sub, closable = true) {
    return `<div class="modal-head">
      <div class="mh-icon">${icon(ico)}</div>
      <div><div class="modal-title">${esc(title)}</div>${sub ? `<div class="modal-sub">${esc(sub)}</div>` : ''}</div>
      ${closable ? `<button class="modal-close" data-action="close-modal" aria-label="关闭">${icon('x')}</button>` : ''}
    </div>`;
  }

  // ── Wizard ──────────────────────────────────────────────────────────────
  function openWizard() {
    const target = state.view === 'chat' && activeConvo()?.type === 'group'
      ? state.convoId
      : (Object.values(state.convos).find((c) => c.type === 'group')?.id || null);
    state.wizard = {
      step: 1, phase: 'form', provStep: 0, targetConvoId: target,
      avatarIdx: 3, name: '', role: '', team: '设计团队', persona: '',
      platform: 'openclaw', modelTpl: 'tpl_deepseek', feishu: false, dingtalk: false,
      workspace: 'D:/projects/Multi-agent-IM/demos/v31-prototype/workspace', permission: 'acceptEdits', maxTurns: 15,
      docs: { role: true, sop: true, knowledge: false }, soul: '', created: null,
    };
    state.modal = { type: 'wizard' };
    renderOverlay();
  }

  function syncWizard() {
    const w = state.wizard;
    if (!w || w.phase !== 'form') return;
    const g = (id) => document.getElementById(id);
    if (g('wz-name')) w.name = g('wz-name').value;
    if (g('wz-role')) w.role = g('wz-role').value;
    if (g('wz-team')) w.team = g('wz-team').value;
    if (g('wz-persona')) w.persona = g('wz-persona').value;
    if (g('wz-model')) w.modelTpl = g('wz-model').value;
    if (g('wz-workspace')) w.workspace = g('wz-workspace').value;
    if (g('wz-perm')) w.permission = g('wz-perm').value;
    if (g('wz-turns')) w.maxTurns = Number(g('wz-turns').value) || 15;
    if (g('wz-soul')) w.soul = g('wz-soul').value;
    if (g('wz-feishu')) w.feishu = g('wz-feishu').checked;
    if (g('wz-dingtalk')) w.dingtalk = g('wz-dingtalk').checked;
    if (g('dc-role')) w.docs.role = g('dc-role').checked;
    if (g('dc-sop')) w.docs.sop = g('dc-sop').checked;
    if (g('dc-knowledge')) w.docs.knowledge = g('dc-knowledge').checked;
  }

  function wizardPlaceholder(w) {
    if (w.platform === 'claude_code') return 'cli://local/claude-code';
    const n = state.employees.length + 1;
    return `${w.platform}://local/agent-${String(100 + n * 7).slice(0, 3)}`;
  }

  function wizardFormHTML() {
    const w = state.wizard;
    const step = w.step;
    const stepsBar = `<div class="wizard-steps">
      ${[['填身份', 1], ['选安置', 2], ['角色配置', 3]].map(([label, n], i) =>
        `${i > 0 ? `<div class="w-line ${step > i ? 'done' : ''}"></div>` : ''}
         <div class="w-step ${step === n ? 'active' : step > n ? 'done' : ''}"><span class="w-dot">${step > n ? '✓' : n}</span>${label}</div>`).join('')}
    </div>`;

    let body = '';
    if (step === 1) {
      body = `
        <div class="field"><label>头像 <span class="hint">挑一个你心目中的员工形象</span></label>
          <div class="avatar-picker">
            ${AVATARS.map((a, i) => `<div class="avatar-opt ${w.avatarIdx === i ? 'sel' : ''}" style="--opt-bg:${a.bg}" data-action="wz-avatar" data-idx="${i}">${a.emoji}</div>`).join('')}
          </div>
        </div>
        <div class="row2">
          <div class="field"><label>昵称</label><input id="wz-name" class="input" placeholder="例如：莉莉" value="${esc(w.name)}" /></div>
          <div class="field"><label>岗位</label><input id="wz-role" class="input" placeholder="例如：视觉设计师" value="${esc(w.role)}" /></div>
        </div>
        <div class="row2">
          <div class="field"><label>职能 / 团队</label>
            <select id="wz-team" class="select">
              ${['设计团队', '产品', '技术', '市场', '项目管理', '总经办'].map((t) => `<option ${w.team === t ? 'selected' : ''}>${t}</option>`).join('')}
            </select>
          </div>
          <div class="field"><label>人格一句话 <span class="hint">会写进角色设定</span></label>
            <input id="wz-persona" class="input" placeholder="严谨、直接、先给结论" value="${esc(w.persona)}" />
          </div>
        </div>
        <div class="side-panel-tip" style="margin-top:10px">把 AI 真正当人：名字、头像、岗位、职能、临时项目组 —— 仪式感和责任感一下就上来了。</div>`;
    } else if (step === 2) {
      const isClaude = w.platform === 'claude_code';
      body = `
        <div class="field"><label>安置到哪个平台？ <span class="hint">身份在平台，大脑住在外部</span></label>
          <div class="platform-cards">
            ${Object.entries(PLATFORMS).map(([k, p]) => `<div class="platform-card ${w.platform === k ? 'sel' : ''}" style="--pc:${p.color};--pc-bg:${p.grad}" data-action="wz-platform" data-platform="${k}">
              <span class="pc-check">✓</span>
              <div class="pc-ico">${p.emoji}</div>
              <div class="pc-name">${p.name}</div>
              <div class="pc-desc">${esc(p.desc)}</div>
            </div>`).join('')}
          </div>
        </div>
        ${isClaude ? `
          <div class="field"><label>工作目录 <span class="hint">Claude Code 将在这里真实执行</span></label>
            <input id="wz-workspace" class="input" value="${esc(w.workspace)}" /></div>
          <div class="row2">
            <div class="field"><label>权限模式</label>
              <select id="wz-perm" class="select">
                ${[['acceptEdits', 'acceptEdits · 自动接受编辑'], ['plan', 'plan · 只规划'], ['bypassPermissions', 'bypassPermissions · 全自动']].map(([v, l]) => `<option value="${v}" ${w.permission === v ? 'selected' : ''}>${l}</option>`).join('')}
              </select></div>
            <div class="field"><label>Max turns</label><input id="wz-turns" class="input" type="number" min="1" max="50" value="${w.maxTurns}" /></div>
          </div>` : `
          <div class="field"><label>模型模板 <span class="hint">从配置模板库选一个，安置时下发到外部平台</span></label>
            <select id="wz-model" class="select">
              ${MODEL_TEMPLATES.map((t) => `<option value="${t.id}" ${w.modelTpl === t.id ? 'selected' : ''}>${t.name} · ${t.provider} — ${t.note}</option>`).join('')}
            </select>
          </div>
          <div class="field"><label>同时挂接的渠道 <span class="hint">一个员工可同时挂多个渠道，配置由本平台统一下发</span></label>
            <div class="doc-checks">
              <label class="doc-check"><input type="checkbox" checked disabled /><span class="dc-name">内部 IM</span><span class="dc-desc">本平台 · 自动关联</span></label>
              <label class="doc-check"><input id="wz-feishu" type="checkbox" ${w.feishu ? 'checked' : ''} /><span class="dc-name">飞书</span><span class="dc-desc">可选 · 外部渠道共存</span></label>
              <label class="doc-check"><input id="wz-dingtalk" type="checkbox" ${w.dingtalk ? 'checked' : ''} /><span class="dc-name">钉钉</span><span class="dc-desc">可选 · 外部渠道共存</span></label>
            </div>
          </div>`}
        <div class="side-panel-tip" style="margin-top:10px">安置端点（预览）：<code>${esc(wizardPlaceholder(w))}</code></div>`;
    } else {
      const isClaude = w.platform === 'claude_code';
      const tpl = MODEL_TEMPLATES.find((t) => t.id === w.modelTpl) || MODEL_TEMPLATES[0];
      body = `
        <div class="field"><label>安装角色配置文档 <span class="hint">初始设定决定员工水平——视频里说"只有两三个技能，其他全是初始设定"</span></label>
          <div class="doc-checks">
            <label class="doc-check"><input id="dc-role" type="checkbox" ${w.docs.role ? 'checked' : ''} /><span class="dc-ico">${icon('file')}</span><span class="dc-name">角色设定.md</span><span class="dc-desc">身份 / 职责 / 工作方式</span></label>
            <label class="doc-check"><input id="dc-sop" type="checkbox" ${w.docs.sop ? 'checked' : ''} /><span class="dc-ico">${icon('file')}</span><span class="dc-name">工作方式与 SOP.md</span><span class="dc-desc">业内最佳实践 / 流程</span></label>
            <label class="doc-check"><input id="dc-knowledge" type="checkbox" ${w.docs.knowledge ? 'checked' : ''} /><span class="dc-ico">${icon('file')}</span><span class="dc-name">领域知识库.md</span><span class="dc-desc">可选 · 领域知识</span></label>
          </div>
        </div>
        <div class="field"><label>灵魂设定 <span class="hint">选填；不填用上面的「人格一句话」</span></label>
          <textarea id="wz-soul" class="textarea" placeholder="例如：极度关注细节的视觉设计师，喜欢先看参考再动手，输出必带规范与理由。">${esc(w.soul || w.persona || '')}</textarea>
        </div>
        <div class="card" style="margin-top:12px">
          <div class="card-title">${icon('layers')} 安置摘要</div>
          <div class="info-grid" style="margin-top:0">
            <div class="info-cell"><div class="k">员工</div><div class="v">${esc(w.name || '新员工')} · ${esc(w.role || '专员')}</div></div>
            <div class="info-cell"><div class="k">安置平台</div><div class="v">${PLATFORMS[w.platform].emoji} ${PLATFORMS[w.platform].name}</div></div>
            <div class="info-cell"><div class="k">模型</div><div class="v">${esc(isClaude ? 'Claude Code CLI · 本机' : tpl.name)}</div></div>
            <div class="info-cell"><div class="k">安置端点</div><div class="v mono">${esc(wizardPlaceholder(w))}</div></div>
          </div>
        </div>`;
    }

    const foot = `<div class="modal-foot">
      <div class="grow">${step === 1 ? '第 1 步 / 共 3 步 · 全程点选，不碰命令行' : step === 2 ? '第 2 步 / 共 3 步 · 安置到外部平台' : '第 3 步 / 共 3 步 · 角色配置与灵魂设定'}</div>
      ${step > 1 ? `<button class="btn btn-soft" data-action="wz-prev">上一步</button>` : ''}
      ${step < 3
        ? `<button class="btn btn-primary" data-action="wz-next">下一步 →</button>`
        : `<button class="btn btn-primary" data-action="wz-create">${icon('sparkles')} 创建并安置</button>`}
    </div>`;

    return overlayWrap(`${modalHead('plus', '新建数字员工', '创建身份 → 安置到 OpenClaw / Hermes / Claude Code', true)}${stepsBar}<div class="modal-body">${body}</div>${foot}`);
  }

  function wizardProvisionHTML() {
    const w = state.wizard;
    const name = (w.name || '').trim() || '新员工';
    const role = (w.role || '').trim() || '专员';
    const docsCount = (w.docs.role ? 1 : 0) + (w.docs.sop ? 1 : 0) + (w.docs.knowledge ? 1 : 0);
    const pl = PLATFORMS[w.platform];
    const convo = state.convos[w.targetConvoId] || Object.values(state.convos).find((c) => c.type === 'group');
    const steps = [
      { label: '创建数字员工身份', meta: `${name} · ${role}` },
      { label: '生成角色配置文档', meta: `${docsCount} 份文档` },
      { label: `连接 ${pl.name} 实例`, meta: wizardPlaceholder(w) },
      { label: '绑定 IM 通道', meta: '自动关联 · 内部 IM' },
      { label: '安置完成 · 已加入项目组', meta: convo ? convo.name : 'ok' },
    ];
    const list = steps.map((s, i) => {
      const cls = i < w.provStep ? 'done' : i === w.provStep ? 'active' : '';
      const ico = i < w.provStep ? '✓' : i === w.provStep ? '<span class="spin"></span>' : String(i + 1);
      return `<div class="prov-step ${cls}"><span class="ps-ico">${ico}</span><span>${esc(s.label)}</span><span class="ps-meta">${esc(s.meta)}</span></div>`;
    }).join('');
    return overlayWrap(`${modalHead('sparkles', `正在把 ${name} 安置到 ${pl.name}…`, '少碰配置：只剩这几步自动完成', false)}
      <div class="modal-body"><div class="prov-list">${list}</div>
      <div class="side-panel-tip" style="margin-top:12px">在 ${pl.name} 侧写入人格与角色文档、模型配置，并绑定回连通道 —— 全程无需碰命令行。</div></div>`);
  }

  function wizardDoneHTML() {
    const w = state.wizard;
    const emp = findEmp(w.created);
    if (!emp) return '';
    const pl = PLATFORMS[emp.platform];
    const tags = ['✉️', '✦', '●', '▲', '♥', '★', '◆', '✧'];
    const colors = ['#2F6BFF', '#6D5CFF', '#B85CFF', '#22D3EE', '#00C2A8', '#E0489A'];
    const confetti = Array.from({ length: 16 }, (_, i) => {
      const dx = (Math.random() * 2 - 1) * 170;
      const dy = (Math.random() * 2 - 1) * 120 + 20;
      const rot = Math.random() * 360;
      return `<span class="confetti" style="--dx:${dx.toFixed(0)}px;--dy:${dy.toFixed(0)}px;--rot:${rot.toFixed(0)}deg;background:${colors[i % colors.length]};animation-delay:${(i % 5) * 60}ms">${Math.random() > 0.5 ? '' : ''}</span>`;
    }).join('');

    return overlayWrap(`${modalHead('sparkles', '安置完成', '从身份到外部实例，一条线打通', false)}
      <div class="modal-body">
        <div class="success-screen">
          ${confetti}
          <div class="success-orb" style="background:${emp.avatar.bg}">${emp.avatar.emoji}</div>
          <div class="success-title">${esc(emp.name)} 已入职 🎉</div>
          <div class="success-sub">已安置到 ${pl.name} · ${esc(emp.role)}<br/>已加入「${esc((state.convos[w.targetConvoId] || {}).name || '项目组')}」，在频道里 @它 试试。</div>
          <div class="info-grid">
            <div class="info-cell"><div class="k">安置端点</div><div class="v mono">${esc(emp.placement.endpoint)}</div></div>
            <div class="info-cell"><div class="k">模型</div><div class="v">${esc(emp.model)}</div></div>
            <div class="info-cell"><div class="k">角色文档</div><div class="v">${esc(emp.docs.join(' / ') || '—')}</div></div>
            <div class="info-cell"><div class="k">渠道</div><div class="v">${esc((emp.placement.channels || []).join(' · '))}</div></div>
          </div>
        </div>
      </div>
      <div class="modal-foot">
        <div class="grow">下一步：去项目组里 @${esc(emp.name)} 派个活。</div>
        <button class="btn btn-soft" data-action="wizard-again">${icon('plus')} 再建一个</button>
        <button class="btn btn-soft" data-action="wizard-profile">${icon('users')} 查看名片</button>
        <button class="btn btn-primary" data-action="wizard-enter">${icon('chat')} 进入项目组</button>
      </div>`);
  }

  function wizardHTML() {
    const w = state.wizard;
    if (!w) return '';
    if (w.phase === 'provision') return wizardProvisionHTML();
    if (w.phase === 'done') return wizardDoneHTML();
    return wizardFormHTML();
  }

  function buildEmployeeFromWizard(w) {
    const av = AVATARS[w.avatarIdx] || AVATARS[0];
    const tpl = MODEL_TEMPLATES.find((t) => t.id === w.modelTpl) || MODEL_TEMPLATES[0];
    const id = 'emp_' + Math.random().toString(36).slice(2, 7);
    const name = (w.name || '').trim() || '新员工';
    const role = (w.role || '').trim() || '专员';
    const docs = [];
    if (w.docs.role) docs.push('角色设定.md');
    if (w.docs.sop) docs.push('工作方式与SOP.md');
    if (w.docs.knowledge) docs.push('领域知识库.md');
    const isClaude = w.platform === 'claude_code';
    const channels = ['内部 IM', ...(w.feishu ? ['飞书'] : []), ...(w.dingtalk ? ['钉钉'] : [])];
    return {
      id, name, en: name, handle: id, aliases: [name, id],
      role, team: w.team, platform: w.platform,
      model: isClaude ? 'Claude Code CLI · 本机' : tpl.name,
      avatar: av, status: 'idle', activity: '', busy: false, real: isClaude,
      tags: [w.team, role].filter(Boolean).slice(0, 2), docs,
      soul: w.soul || w.persona || '',
      placement: {
        endpoint: wizardPlaceholder(w), workspace: isClaude ? w.workspace : '—', channels,
        since: new Date().toISOString().slice(0, 10),
        permission: isClaude ? w.permission : '', maxTurns: isClaude ? w.maxTurns : '',
      },
    };
  }

  async function wizardCreate() {
    syncWizard();
    const w = state.wizard;
    if (!w || w.phase !== 'form') return;
    const emp = buildEmployeeFromWizard(w);
    state.employees.unshift(emp);
    w.created = emp.id;
    w.phase = 'provision';
    w.provStep = 0;
    state.modal = { type: 'wizard', locked: true };
    renderOverlay();
    const total = 5;
    for (let i = 1; i <= total; i++) {
      await sleep(i === total ? 560 : 480);
      w.provStep = i;
      renderOverlay();
    }
    await onEmployeeHired(emp);
    w.phase = 'done';
    renderOverlay();
  }

  async function onEmployeeHired(emp) {
    const w = state.wizard;
    const convo = (w && state.convos[w.targetConvoId]) || Object.values(state.convos).find((c) => c.type === 'group');
    if (convo) {
      if (!convo.members.includes(emp.id)) convo.members.push(emp.id);
      let plat = PLATFORMS[emp.platform];
      pushMsg(convo.id, { role: 'system', text: `🎉 ${emp.name}（${emp.role}）已入职并安置到 ${plat.name}，已加入「${convo.name}」` });
      addFeed(`新员工 ${emp.name} 完成安置 → ${plat.name}`, 'ok');
      state.seen[convo.id] = 0;
      maybeRefreshChat(convo.id);
      setTimeout(() => {
        pushMsg(convo.id, {
          role: 'agent', empId: emp.id,
          text: emp.real
            ? `大家好，我是${emp.name}，本机真实的 Claude Code CLI 工人，工作目录 ${emp.placement.workspace}。@我 就能真实执行任务。`
            : `大家好，我是${emp.name}，${emp.role}。我的大脑在 ${plat.name} 实例上，随时可以 @我 领任务。`,
        });
        maybeRefreshChat(convo.id);
        refreshSidebar();
      }, 620);
    }
    toast(`${emp.name} 已入职 · 安置到 ${PLATFORMS[emp.platform].name}`, 'sparkles');
  }

  // ── Profile modal ───────────────────────────────────────────────────────
  function profileHTML(emp) {
    const pl = PLATFORMS[emp.platform];
    const convo = activeConvo();
    const docs = emp.docs || [];
    return overlayWrap(`
      ${modalHead('users', '身份名片', '身份在平台，大脑与记忆住在外部', true)}
      <div class="modal-body">
        <div class="profile-cover" style="--cover-bg:${emp.avatar.bg}"></div>
        <div class="profile-head">
          <div class="profile-avatar" style="--cover-bg:${emp.avatar.bg}">${emp.avatar.emoji}</div>
          <div class="profile-name-wrap">
            <div class="profile-name">${esc(emp.name)} ${platBadge(emp)} ${emp.real ? '<span class="real-badge">真实 CLI</span>' : ''}</div>
            <div class="profile-role">${esc(emp.role)} · ${esc(emp.team)}</div>
          </div>
        </div>
        <div class="emp-tags" style="margin-top:10px">${(emp.tags || []).map((t) => `<span class="tag">${esc(t)}</span>`).join('')}</div>
        <div class="info-grid">
          <div class="info-cell"><div class="k">安置平台</div><div class="v">${pl.emoji} ${pl.name}</div></div>
          <div class="info-cell"><div class="k">模型</div><div class="v">${esc(emp.model)}</div></div>
          <div class="info-cell"><div class="k">安置端点</div><div class="v mono">${esc(emp.placement.endpoint)}</div></div>
          <div class="info-cell"><div class="k">工作目录</div><div class="v mono">${esc(emp.placement.workspace || '—')}</div></div>
          <div class="info-cell"><div class="k">已挂渠道</div><div class="v">${esc((emp.placement.channels || ['内部 IM']).join(' · '))}</div></div>
          <div class="info-cell"><div class="k">状态</div><div class="v"><span class="status-dot ${emp.status}"></span> ${STATUS_LABEL[emp.status] || '空闲'}</div></div>
        </div>
        ${emp.soul ? `<div class="field"><label>灵魂设定</label><div class="card" style="margin-top:0"><div class="ann-card-body">${esc(emp.soul)}</div></div></div>` : ''}
        <div class="field"><label>角色配置文档 <span class="hint">安置时写入外部平台</span></label>
          <div class="doc-checks">${docs.length ? docs.map((d) => `<div class="doc-check"><span class="dc-ico">${icon('file')}</span><span class="dc-name">${esc(d)}</span><span class="dc-desc">已注入</span></div>`).join('') : '<div class="side-panel-tip">暂无角色文档</div>'}</div>
        </div>
      </div>
      <div class="modal-foot">
        <div class="grow">${convo && convo.ownerId === emp.id ? '★ 当前项目组群主（主 R）' : '已安置 · 可重新安置或下线'}</div>
        <button class="btn btn-danger-soft" data-action="profile-remove" data-emp="${emp.id}">下线</button>
        <button class="btn btn-soft" data-action="profile-redeploy" data-emp="${emp.id}">重新安置</button>
        <button class="btn btn-primary" data-action="profile-msg" data-emp="${emp.id}">${icon('chat')} 发消息</button>
      </div>`, 'narrow');
  }

  function startRedeploy(empId) {
    const emp = findEmp(empId);
    if (!emp) return;
    const m = { type: 'redeploy', empId, step: 0 };
    state.modal = m;
    renderOverlay();
    const steps = ['断开原外部实例连接', '重新配置外部实例与人格', '同步角色配置文档', '完成 · 已重新安置'];
    let i = 0;
    const tick = () => {
      if (!state.modal || state.modal.type !== 'redeploy' || state.modal.empId !== empId) return;
      i += 1;
      m.step = i;
      renderOverlay();
      if (i < steps.length) setTimeout(tick, 560);
      else setTimeout(() => {
        if (state.modal && state.modal.type === 'redeploy') { state.modal = { type: 'profile', empId }; renderOverlay(); }
        addFeed(`${emp.name} 已重新安置到 ${PLATFORMS[emp.platform].name}`, 'warn');
        toast(`${emp.name} 已重新安置`, 'sparkles');
      }, 650);
    };
    setTimeout(tick, 500);
  }

  function redeployHTML(m) {
    const emp = findEmp(m.empId);
    if (!emp) return '';
    const steps = ['断开原外部实例连接', '重新配置外部实例与人格', '同步角色配置文档', '完成 · 已重新安置'];
    const list = steps.map((s, i) => {
      const cls = i + 1 < m.step ? 'done' : i + 1 === m.step ? 'active' : '';
      const ico = i + 1 < m.step ? '✓' : i + 1 === m.step ? '<span class="spin"></span>' : String(i + 1);
      return `<div class="prov-step ${cls}"><span class="ps-ico">${ico}</span><span>${esc(s)}</span><span class="ps-meta">${esc(emp.placement.endpoint)}</span></div>`;
    }).join('');
    return overlayWrap(`${modalHead('sparkles', `重新安置 ${emp.name}`, `目标平台：${PLATFORMS[emp.platform].name}`, false)}
      <div class="modal-body"><div class="prov-list">${list}</div></div>`);
  }

  // ── Docs / archive modals ───────────────────────────────────────────────
  function docsModalHTML() {
    const convo = activeConvo();
    if (!convo || convo.type !== 'group') return '';
    const a = convo.announcement;
    return overlayWrap(`${modalHead('pin', '群公告 · 共享工作区', a.title, true)}
      <div class="modal-body">
        <div class="side-panel-tip" style="padding:0 2px 8px">所有 Agent 的共同上下文与共同事实来源。消息组装时会自动带上群公告引用。</div>
        <span class="ann-path">${esc(a.path)}</span>
        <div class="doc-list" style="margin-top:12px">
          ${a.docs.map((d, i) => `<div class="doc-item" data-action="doc-open" data-idx="${i}"><span class="d-ico">${icon('file')}</span><span class="d-name">${esc(d.name)}</span><span class="d-size">${esc(d.size)}</span></div>`).join('')}
        </div>
      </div>
      <div class="modal-foot"><div class="grow">文档在外部平台的共享工作区里，本平台只保存引用。</div>
      <button class="btn btn-soft" data-action="close-modal">关闭</button></div>`, 'narrow');
  }

  function docModalHTML(m) {
    const convo = activeConvo();
    const doc = convo?.announcement?.docs?.[m.idx];
    if (!doc) return '';
    return overlayWrap(`${modalHead('file', doc.name, `群公告 · ${convo.announcement.path}`, true)}
      <div class="modal-body"><div class="markdown-preview">${esc(doc.content)}</div></div>
      <div class="modal-foot"><div class="grow">只读预览 · 实际编辑在外部平台的共享工作区</div>
      <button class="btn btn-soft" data-action="doc-back">← 返回公告</button>
      <button class="btn btn-primary" data-action="close-modal">关闭</button></div>`, 'narrow');
  }

  function archiveModalHTML(m) {
    const convo = activeConvo();
    const arc = convo?.archives?.[m.idx];
    if (!arc) return '';
    return overlayWrap(`${modalHead('archive', arc.name, `归档于 ${arc.time} · 归档前 ${fmtTokens(arc.tokens)} tokens`, true)}
      <div class="modal-body"><div class="markdown-preview">${esc(arc.md)}</div></div>
      <div class="modal-foot"><div class="grow">归档 = 资产：可下载、可复盘、可二次对话。</div>
      <button class="btn btn-soft" data-action="archive-download" data-idx="${m.idx}">${icon('download')} 下载 md</button>
      <button class="btn btn-primary" data-action="close-modal">关闭</button></div>`, 'narrow');
  }

  function downloadArchive(idx) {
    const convo = activeConvo();
    const arc = convo?.archives?.[idx];
    if (!arc) return;
    const blob = new Blob([arc.md], { type: 'text/markdown;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url; a.download = arc.name;
    document.body.appendChild(a); a.click(); a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1500);
    toast(`已下载 ${arc.name}`, 'download');
  }

  // ── Other modals: tour / confirm / config / models / channels / restart / group ──
  function tourHTML() {
    const items = [
      ['通讯录 · 员工名片', '点左侧「通讯录」：员工卡片带平台徽章（OpenClaw 🦞 / Hermes 🔮 / Claude Code ⚡），点卡片看身份名片与安置信息。'],
      ['新建员工 → 安置', '通讯录右上角「新建员工」：三步向导，选头像 / 岗位 / 平台 / 模型模板 → 「创建并安置」，全程不碰命令行。'],
      ['群主与路由', '项目组里群主唯一：@ 谁谁响应；不发 @ 时群主兜底。试试消息框上方的快捷条「不 @ → 试试群主兜底 + 接力」。'],
      ['Agent 互 @ 接力 + 防环', '群主回复里 @ 了盖茨 → 盖茨 @ 奥利维亚 → 奥利维亚 @ 萨默 → 萨默 @ 斯特拉 时到达深度 3/3 上限被拦下。'],
      ['督促 / 巡检', '打开右上角「督促」开关（30 秒演示）或点「立即督促」：第 1 次正常、第 2 次抓到卡住的员工并拽回、第 3 次升级提醒人类。'],
      ['上下文三档', '右上角「压缩 / 归档 / 重置」：右侧 token 用量条实时变化；归档会生成 markdown，可在右侧「公告」预览 / 下载。'],
      ['斜杠命令', '在输入框里输入 / 或点 / 按钮：/帮助 /统计用量 /切换模型 /切换技能…'],
      ['龙虾办公室', '左侧「龙虾办公室」：三区（办公 / 对话 / 休闲）+ 实时动态 + 重启网关 + 编辑核心配置（带版本与格式校验）。'],
      ['真实 Claude Code', '在频道里 @ClaudeCode 或在私聊里发任务：会真实调用本机 claude CLI（需通过 `python server.py` 启动，访问 http://localhost:8137）。'],
    ];
    return overlayWrap(`${modalHead('book', '演示剧本', '按这 9 步走一遍，就能看完 v3.1 的全部关键交互', true)}
      <div class="modal-body"><div class="tour-list">
        ${items.map(([t, d], i) => `<div class="tour-item"><span class="tour-num">${i + 1}</span><div class="tour-body"><div class="t-t">${esc(t)}</div><div class="t-d">${esc(d)}</div></div></div>`).join('')}
      </div></div>
      <div class="modal-foot"><div class="grow">提示：右上角「重置 Demo」可随时回到初始状态。</div>
      <button class="btn btn-primary" data-action="close-modal">开始体验</button></div>`, 'narrow');
  }

  function confirmHTML() {
    const c = state.confirm || {};
    return overlayWrap(`${modalHead('reset', c.title || '确认操作', '', true)}
      <div class="modal-body"><div class="ann-card-body">${esc(c.desc || '')}</div></div>
      <div class="modal-foot"><div class="grow"></div>
        <button class="btn btn-soft" data-action="confirm-cancel">取消</button>
        <button class="btn ${c.danger ? 'btn-danger-soft' : 'btn-primary'}" data-action="confirm-ok">${esc(c.okText || '确认')}</button>
      </div>`, 'narrow');
  }

  function configHTML() {
    const cfg = state.config;
    return overlayWrap(`${modalHead('edit', '核心配置', '自动版本 + 格式校验 · 改错可回溯', true)}
      <div class="modal-body">
        <textarea id="config-text" class="textarea" style="min-height:220px;font-family:var(--font-mono);font-size:12px;line-height:1.6" spellcheck="false">${esc(cfg.text)}</textarea>
        <div class="config-error ${cfg.error ? 'show' : ''}" id="config-error">✗ 格式错误：${esc(cfg.error || '')}</div>
        <div class="row2" style="margin-top:10px">
          <button class="btn btn-soft" data-action="config-format">${icon('sparkles')} 格式化校验</button>
          <button class="btn btn-primary" data-action="config-save">${icon('check')} 保存新版本</button>
        </div>
        <div class="card-title" style="margin-top:14px">${icon('clock')} 版本历史</div>
        <div class="version-list">
          ${cfg.versions.map((v) => `<div class="version-item"><span class="v-tag">v${v.v}</span><span>${esc(v.note)}</span><span class="v-time">${esc(v.time)}</span></div>`).join('')}
        </div>
      </div>`, 'narrow');
  }

  function modelsHTML() {
    return overlayWrap(`${modalHead('layers', '模型配置模板库', '平台只存配置模板，不下场推理；安置时下发给外部平台', true)}
      <div class="modal-body">
        <div class="doc-list" style="margin-top:0">
          ${MODEL_TEMPLATES.map((t) => {
            const used = state.employees.filter((e) => e.model === t.name).length;
            return `<div class="doc-item" style="cursor:default">
              <span class="ci-avatar" style="width:32px;height:32px;border-radius:11px;background:${t.grad};font-size:13px">${icon('cpu')}</span>
              <div style="flex:1;min-width:0"><div style="font-weight:800;font-size:12.5px">${esc(t.name)} <span style="font-weight:500;color:var(--muted);font-size:11px">· ${esc(t.provider)}</span></div><div style="font-size:11px;color:var(--muted)">${esc(t.note)}</div></div>
              <span class="d-size">${used ? `${used} 人在用` : '未使用'}</span>
            </div>`;
          }).join('')}
        </div>
        <div class="side-panel-tip" style="margin-top:10px">「从我过去配过的模型里直接选一个」—— 新增员工向导的第 2 步就从这里取值。</div>
      </div>
      <div class="modal-foot"><div class="grow"></div><button class="btn btn-primary" data-action="close-modal">关闭</button></div>`, 'narrow');
  }

  function channelsHTML() {
    const ch = state.channels;
    return overlayWrap(`${modalHead('share', '渠道配置', '一个员工可同时挂多个渠道，配置由本平台统一下发', true)}
      <div class="modal-body">
        <div class="doc-checks">
          <label class="doc-check"><input type="checkbox" checked disabled /><span class="dc-name">内部 IM</span><span class="dc-desc">内置 · 始终开启</span></label>
          <label class="doc-check" data-action="channel-toggle" data-channel="feishu"><input type="checkbox" ${ch.feishu ? 'checked' : ''} /><span class="dc-name">飞书</span><span class="dc-desc">外部渠道共存 · 已配置</span></label>
          <label class="doc-check" data-action="channel-toggle" data-channel="dingtalk"><input type="checkbox" ${ch.dingtalk ? 'checked' : ''} /><span class="dc-name">钉钉</span><span class="dc-desc">外部渠道共存 · 未配置</span></label>
        </div>
        <div class="side-panel-tip" style="margin-top:10px">保存后由平台统一下发到各外部实例；员工在飞书 / 钉钉里也能继续被 @。</div>
      </div>
      <div class="modal-foot"><div class="grow"></div>
        <button class="btn btn-soft" data-action="close-modal">取消</button>
        <button class="btn btn-primary" data-action="channels-save">保存并下发</button>
      </div>`, 'narrow');
  }

  function restartHTML() {
    const m = state.modal;
    return overlayWrap(`${modalHead('reset', '重启 OpenClaw 网关', '不用进后台终端，直接在办公室点一下', false)}
      <div class="modal-body">
        <div class="prov-list">
          <div class="prov-step ${m.done ? 'done' : 'active'}"><span class="ps-ico">${m.done ? '✓' : '<span class="spin"></span>'}</span><span>停止 3 个实例的网关进程</span></div>
          <div class="prov-step ${m.done ? 'done' : ''}"><span class="ps-ico">${m.done ? '✓' : '2'}</span><span>重新加载核心配置（已校验）</span></div>
          <div class="prov-step ${m.done ? 'done' : ''}"><span class="ps-ico">${m.done ? '✓' : '3'}</span><span>恢复 IM 回连通道</span></div>
        </div>
      </div>`);
  }

  function groupCreateHTML() {
    const f = state.groupForm;
    return overlayWrap(`${modalHead('plus', '新建项目组', '临时项目组 = AI 的会议室 · 必须有且只有一个群主', true)}
      <div class="modal-body">
        <div class="field"><label>项目组名称</label><input id="g-name" class="input" placeholder="例如：年度报告讨论组" value="${esc(f.name)}" /></div>
        <div class="field"><label>群主 / 主 R <span class="hint">唯一负责人：接收未 @ 消息、协调、督促</span></label>
          <select id="g-owner" class="select">
            ${state.employees.filter((e) => !e.real).map((e) => `<option value="${e.id}" ${f.ownerId === e.id ? 'selected' : ''}>${esc(e.name)} · ${esc(e.role)}</option>`).join('')}
          </select>
        </div>
        <div class="field"><label>成员</label>
          <div class="doc-checks">
            ${state.employees.map((e) => `<label class="doc-check"><input type="checkbox" class="g-member" value="${e.id}" ${f.members.includes(e.id) ? 'checked' : ''} /><span class="dc-name">${e.avatar.emoji} ${esc(e.name)}</span><span class="dc-desc">${esc(e.role)}</span></label>`).join('')}
          </div>
        </div>
        <div class="field"><label>群公告（共享工作区）</label><input id="g-ann" class="input" placeholder="docs/<项目>/README.md" value="${esc(f.announcement)}" /></div>
      </div>
      <div class="modal-foot"><div class="grow"></div>
        <button class="btn btn-soft" data-action="close-modal">取消</button>
        <button class="btn btn-primary" data-action="group-submit">${icon('plus')} 创建项目组</button>
      </div>`, 'narrow');
  }

  function openGroupCreate() {
    state.groupForm = { name: '', ownerId: 'emp_cynthia', members: ['emp_cynthia', 'emp_stella', 'emp_gates'], announcement: '' };
    state.modal = { type: 'group' };
    renderOverlay();
  }

  function createGroupFromForm() {
    const f = state.groupForm;
    f.name = (document.getElementById('g-name')?.value || '').trim();
    f.ownerId = document.getElementById('g-owner')?.value || 'emp_cynthia';
    f.announcement = (document.getElementById('g-ann')?.value || '').trim();
    f.members = [...document.querySelectorAll('.g-member:checked')].map((el) => el.value);
    if (!f.members.includes(f.ownerId)) f.members.push(f.ownerId);
    const name = f.name || '新项目组';
    const id = 'g_' + Math.random().toString(36).slice(2, 7);
    const owner = findEmp(f.ownerId);
    state.convos[id] = {
      id, type: 'group', name, icon: AVATARS[Math.floor(Math.random() * AVATARS.length)], ownerId: f.ownerId,
      members: f.members, unread: 0, tokens: 0, limit: 200000, archives: [],
      nudge: { enabled: false, interval: 30, checks: 0, lastRun: 0 },
      announcement: { title: `${name} · 统一工作区`, path: f.announcement || `docs/${id}/README.md`, docs: [] },
    };
    state.messages[id] = [
      { role: 'date', text: todayLabel() },
      { role: 'system', text: `📣 项目组已创建 · 群主 / 主 R：${owner ? owner.name : '未指定'}（未 @ 的消息由群主兜底）` },
    ];
    state.convoId = id; state.view = 'chat'; state.rightTab = 'announce';
    state.modal = null;
    renderOverlay();
    render();
    toast(`项目组「${name}」已创建`, 'sparkles');
  }

  // ── Overlay renderer ────────────────────────────────────────────────────
  function renderOverlay() {
    const root = document.getElementById('overlay-root');
    if (!root) return;
    const m = state.modal;
    if (!m) { root.innerHTML = ''; state._overlayRef = null; state._overlayKey = ''; return; }
    let html = '';
    switch (m.type) {
      case 'wizard': html = wizardHTML(); break;
      case 'profile': { const emp = findEmp(m.empId); html = emp ? profileHTML(emp) : ''; break; }
      case 'docs': html = docsModalHTML(); break;
      case 'doc': html = docModalHTML(m); break;
      case 'archive': html = archiveModalHTML(m); break;
      case 'tour': html = tourHTML(); break;
      case 'confirm': html = confirmHTML(); break;
      case 'config': html = configHTML(); break;
      case 'models': html = modelsHTML(); break;
      case 'channels': html = channelsHTML(); break;
      case 'restart': html = restartHTML(); break;
      case 'group': html = groupCreateHTML(); break;
      case 'redeploy': html = redeployHTML(m); break;
    }
    // Same modal object + same logical phase → re-render without replaying the enter animation
    const key = m.type === 'wizard' ? `wizard:${state.wizard?.phase}` : m.type === 'redeploy' ? 'redeploy' : m.type;
    const same = state._overlayRef === m && state._overlayKey === key;
    root.innerHTML = html;
    if (same) {
      const ov = root.querySelector('.overlay');
      if (ov) ov.classList.add('static');
    }
    state._overlayRef = m;
    state._overlayKey = key;
    if (m.type === 'wizard' && state.wizard?.phase === 'form') {
      // keep focus on the first field when moving between wizard steps
      const first = root.querySelector('.modal-body input.input');
      if (first && document.activeElement === document.body) first.focus({ preventScroll: true });
    }
  }

  // ── Actions ─────────────────────────────────────────────────────────────
  function onClick(e) {
    // backdrop click closes (only non-locked modals)
    if (e.target.classList && e.target.classList.contains('overlay')) {
      const m = state.modal;
      if (m && !m.locked && m.type !== 'confirm') closeModal();
      return;
    }
    const el = e.target.closest('[data-action]');
    if (!el) return;
    const action = el.dataset.action;

    switch (action) {
      case 'nav': {
        state.view = el.dataset.view;
        if (state.view === 'chat') state.rightOpen = true;
        render();
        if (state.view === 'chat') { const convo = activeConvo(); if (convo) state.seen[convo.id] = (state.messages[convo.id] || []).length; }
        break;
      }
      case 'select-convo': {
        const id = el.dataset.convo;
        state.convoId = id; state.view = 'chat';
        state.rightOpen = true; state.rightTab = 'announce';
        state.draft = ''; state.popover = null;
        if (state.convos[id]) state.convos[id].unread = 0;
        render();
        break;
      }
      case 'new-group': openGroupCreate(); break;
      case 'group-submit': createGroupFromForm(); break;
      case 'open-wizard': openWizard(); break;
      case 'close-modal': closeModal(); break;

      // wizard
      case 'wz-avatar': syncWizard(); state.wizard.avatarIdx = Number(el.dataset.idx); renderOverlay(); break;
      case 'wz-platform': syncWizard(); state.wizard.platform = el.dataset.platform; renderOverlay(); break;
      case 'wz-next': syncWizard(); state.wizard.step = Math.min(3, state.wizard.step + 1); renderOverlay(); break;
      case 'wz-prev': syncWizard(); state.wizard.step = Math.max(1, state.wizard.step - 1); renderOverlay(); break;
      case 'wz-create': wizardCreate(); break;
      case 'wizard-again': openWizard(); break;
      case 'wizard-profile': {
        const createdId = state.wizard?.created;
        if (!createdId) break;
        state.wizard = null;
        state.view = 'directory';
        state.rightOpen = false;
        state.modal = { type: 'profile', empId: createdId };
        render();
        renderOverlay();
        break;
      }
      case 'wizard-enter': {
        const target = state.wizard?.targetConvoId;
        state.modal = null; renderOverlay();
        state.view = 'chat';
        if (target && state.convos[target]) { state.convoId = target; state.rightOpen = true; state.seen[target] = 0; }
        render();
        break;
      }

      // chat header
      case 'toggle-right': {
        syncDraftFromDOM();
        state.rightOpen = !state.rightOpen;
        render();
        break;
      }
      case 'right-tab': state.rightTab = el.dataset.tab; refreshRight(); break;
      case 'toggle-nudge': {
        const convo = activeConvo();
        if (!convo || convo.type !== 'group') break;
        convo.nudge.enabled = !convo.nudge.enabled;
        convo.nudge.lastRun = Date.now();
        const owner = findEmp(convo.ownerId);
        if (convo.nudge.enabled) {
          const label = convo.nudge.interval < 60 ? `${convo.nudge.interval} 秒` : `${convo.nudge.interval / 60} 分钟`;
          toast(`督促巡检已开启 · 群主 ${owner?.name || ''} 每 ${label} 检查一次`, 'bell');
          addFeed(`群主 ${owner?.name || ''} 开启督促巡检（间隔 ${label}）`, 'warn');
        } else {
          toast('督促巡检已关闭', 'bell');
          addFeed('督促巡检已关闭', 'warn');
        }
        refreshChat();
        break;
      }
      case 'nudge-now': runNudge(state.convoId); break;
      case 'ctx-op': doContextOp(el.dataset.op); break;

      // composer
      case 'send': sendCurrentDraft(); break;
      case 'quick-chip': sendQuick(el.dataset.text); break;
      case 'insert-at': insertChar('@'); break;
      case 'insert-slash': insertChar('/'); break;
      case 'pick-mention': {
        const emp = findEmp(el.dataset.emp);
        const input = document.getElementById('composer-input');
        if (!emp || !input) break;
        const caret = input.selectionStart ?? input.value.length;
        const before = input.value.slice(0, caret);
        const at = before.lastIndexOf('@');
        input.value = (at >= 0 ? before.slice(0, at) : before) + '@' + emp.name + ' ' + input.value.slice(caret);
        const pos = (at >= 0 ? at : before.length) + emp.name.length + 2;
        input.focus(); input.setSelectionRange(pos, pos);
        state.draft = input.value; autoGrow(input);
        state.popover = null; renderPopover();
        break;
      }
      case 'pick-slash': {
        const input = document.getElementById('composer-input');
        if (input) { input.value = ''; autoGrow(input); }
        state.draft = ''; state.popover = null; renderPopover();
        handleSlash(el.dataset.cmd, activeConvo());
        break;
      }

      // directory
      case 'dir-filter': state.dirFilter = el.dataset.filter; render(); break;
      case 'open-profile': state.modal = { type: 'profile', empId: el.dataset.emp }; renderOverlay(); break;
      case 'profile-msg': {
        const empId = el.dataset.emp;
        const emp = findEmp(empId);
        if (!emp) break;
        const dmId = ensureDM(empId);
        state.modal = null; renderOverlay();
        state.view = 'chat'; state.convoId = dmId; state.rightOpen = true; state.rightTab = 'announce';
        state.convos[dmId].unread = 0;
        state.draft = '';
        render();
        break;
      }
      case 'profile-redeploy': startRedeploy(el.dataset.emp); break;
      case 'profile-remove': {
        const empId = el.dataset.emp;
        const emp = findEmp(empId);
        if (!emp) break;
        openConfirm({
          title: `下线 ${emp.name}？`,
          desc: `将断开它与 ${PLATFORMS[emp.platform].name} 实例的连接，并从所有项目组移除。外部平台上的数据不会删除。`,
          okText: '确认下线', danger: true,
          onOk: () => {
            state.employees = state.employees.filter((x) => x.id !== empId);
            for (const c of Object.values(state.convos)) {
              if (c.members) c.members = c.members.filter((id) => id !== empId);
            }
            addFeed(`${emp.name} 已下线`, 'hot');
            toast(`${emp.name} 已下线`, 'x');
            state.modal = null; renderOverlay(); render(); refreshSidebar();
          },
        });
        break;
      }

      // docs & archives
      case 'open-announcement': state.modal = { type: 'docs' }; renderOverlay(); break;
      case 'doc-open': state.modal = { type: 'doc', idx: Number(el.dataset.idx) }; renderOverlay(); break;
      case 'doc-back': state.modal = { type: 'docs' }; renderOverlay(); break;
      case 'archive-preview': state.modal = { type: 'archive', idx: Number(el.dataset.idx) }; renderOverlay(); break;
      case 'archive-download': downloadArchive(Number(el.dataset.idx)); break;

      // office ops
      case 'ops-restart': startRestart(); break;
      case 'ops-config': state.config.error = ''; state.modal = { type: 'config' }; renderOverlay(); break;
      case 'ops-models': openModal({ type: 'models' }); break;
      case 'ops-channels': openModal({ type: 'channels' }); break;
      case 'config-format': {
        const ta = document.getElementById('config-text');
        const text = ta ? ta.value : state.config.text;
        try { state.config.text = JSON.stringify(JSON.parse(text), null, 2); state.config.error = ''; state.modal = { type: 'config' }; renderOverlay(); toast('格式校验通过 · 已格式化', 'check'); }
        catch (err) { state.config.error = err.message; state.config.text = text; state.modal = { type: 'config' }; renderOverlay(); }
        break;
      }
      case 'config-save': {
        const ta = document.getElementById('config-text');
        const text = ta ? ta.value : state.config.text;
        try {
          JSON.parse(text);
          state.config.text = text; state.config.error = '';
          const nextV = (state.config.versions[0]?.v || 0) + 1;
          state.config.versions.unshift({ v: nextV, time: '刚刚', note: '手动保存（格式校验通过）' });
          addFeed(`核心配置已保存 → v${nextV}`, 'ok');
          toast(`配置已保存 · v${nextV}`, 'check');
          state.modal = { type: 'config' }; renderOverlay();
        } catch (err) {
          state.config.error = err.message; state.config.text = text;
          state.modal = { type: 'config' }; renderOverlay();
        }
        break;
      }
      case 'channel-toggle': {
        const ch = el.dataset.channel;
        if (ch) { state.channels[ch] = !state.channels[ch]; renderOverlay(); }
        break;
      }
      case 'channels-save': {
        state.modal = null; renderOverlay();
        addFeed('渠道配置已下发到外部实例', 'ok');
        toast('渠道配置已下发', 'share');
        afterRefresh();
        break;
      }

      case 'tour-open': openModal({ type: 'tour' }); break;
      case 'demo-reset': {
        const view = state.view;
        state = freshState();
        state.view = 'chat';
        state.modal = null; state.confirm = null;
        renderOverlay();
        render();
        toast('演示已重置', 'reset');
        break;
      }
      case 'confirm-ok': {
        const cb = state.confirm?.onOk;
        state.modal = null; state.confirm = null; renderOverlay();
        if (typeof cb === 'function') cb();
        break;
      }
      case 'confirm-cancel': state.modal = null; state.confirm = null; renderOverlay(); break;
      default: break;
    }
  }

  function startRestart() {
    const m = { type: 'restart', done: false };
    state.modal = m;
    renderOverlay();
    setTimeout(() => {
      if (!state.modal || state.modal.type !== 'restart') return;
      m.done = true; renderOverlay();
      setTimeout(() => {
        if (!state.modal || state.modal.type !== 'restart') return;
        state.modal = null; renderOverlay();
        toast('OpenClaw 网关已重启 · 3 个实例在线', 'reset');
        addFeed('网关已重启 · 3 个实例在线', 'ok');
        afterRefresh();
      }, 750);
    }, 1300);
  }

  function ensureDM(empId) {
    const id = 'dm_' + empId;
    if (!state.convos[id]) {
      const emp = findEmp(empId);
      state.convos[id] = {
        id, type: 'dm', name: emp ? emp.name : '员工', dmEmployeeId: empId,
        unread: 0, tokens: 0, limit: 60000, archives: [],
        nudge: { enabled: false, interval: 30, checks: 0, lastRun: 0 },
      };
      state.messages[id] = [
        { role: 'date', text: todayLabel() },
        { role: 'agent', empId, text: emp?.real ? '我是本机真实的 Claude Code CLI 工人，在 demo-workspace 里真实执行任务。直接发任务给我即可。' : `你好，我是${emp?.name || ''}（${emp?.role || ''}）。有任务直接发给我。` },
      ];
    }
    return id;
  }

  // ── Input / keyboard handlers ───────────────────────────────────────────
  function syncDraftFromDOM() {
    const input = document.getElementById('composer-input');
    if (input) state.draft = input.value;
  }

  function onInput(e) {
    const t = e.target;
    if (!t) return;
    if (t.id === 'composer-input') {
      state.draft = t.value;
      autoGrow(t);
      updatePopover(t);
    } else if (t.id === 'sidebar-search') {
      state.search = t.value;
      refreshSidebar();
      const el = document.getElementById('sidebar-search');
      if (el) { el.focus(); const v = el.value; el.setSelectionRange(v.length, v.length); }
    } else if (t.id === 'config-text') {
      state.config.text = t.value;
    }
  }

  function onKeydown(e) {
    const t = e.target;
    if (t && t.id === 'composer-input' && e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
      e.preventDefault();
      sendCurrentDraft();
      return;
    }
    if (e.key === 'Escape') {
      if (state.popover) { state.popover = null; renderPopover(); return; }
      if (state.modal && !state.modal.locked) closeModal();
    }
  }

  function onChange(e) {
    const t = e.target;
    if (!t) return;
    if (t.matches && t.matches('[data-action="nudge-interval"]')) {
      const convo = activeConvo();
      if (!convo || convo.type !== 'group') return;
      convo.nudge.interval = Number(t.value) || 30;
      convo.nudge.lastRun = Date.now();
      const label = convo.nudge.interval < 60 ? `${convo.nudge.interval} 秒` : `${convo.nudge.interval / 60} 分钟`;
      toast(convo.nudge.enabled ? `督促间隔已改为 ${label}` : `督促间隔设为 ${label}（开启后生效）`, 'bell');
      addFeed(`督促巡检间隔改为 ${label}`, 'warn');
      refreshChat();
    }
  }

  // ── Ambient activity simulation ─────────────────────────────────────────
  function startActivitySim() {
    const kick = (emp) => {
      const pool = ACTIVITY_POOL[emp.id] || ['处理任务中…'];
      emp.activeSince = Date.now();
      emp.status = 'thinking';
      emp.activity = pool[0];
      addFeed(`${emp.name} 开始思考，升到办公区第一位`, '');
      afterRefresh();
      setTimeout(() => {
        if (emp.busy || emp.status !== 'thinking') return;
        emp.status = 'working';
        emp.activity = pool[1] || pool[0];
        addFeed(`${emp.name} ${emp.activity}`, 'ok');
        afterRefresh();
      }, 1600 + Math.random() * 900);
      emp._simEnd = Date.now() + 6200 + Math.random() * 3600;
    };
    // 开场让办公室先热闹起来（两位员工已经在干活）
    setTimeout(() => {
      if (!state) return;
      const pool = state.employees.filter((e) => !e.real && !e.busy && e.status === 'idle' && e.id !== 'emp_cynthia').slice(0, 2);
      pool.forEach((e) => kick(e));
    }, 350);
    setInterval(() => {
      if (!state) return;
      const now = Date.now();
      // 到点的人回到休闲区排队
      state.employees.forEach((e) => {
        if (e._simEnd && now >= e._simEnd && !e.busy && (e.status === 'working' || e.status === 'thinking')) {
          e._simEnd = 0; e.status = 'idle'; e.activity = '';
          addFeed(`${e.name} 回到休闲区排队`, '');
          afterRefresh();
        }
      });
      const workingNow = state.employees.filter((e) => e.status === 'working' || e.status === 'thinking').length;
      if (workingNow >= 4) { if (state.view === 'office') scheduleOfficeRefresh(); return; }
      const candidates = state.employees.filter((e) => !e.real && !e.busy && e.status === 'idle');
      const n = Math.min(candidates.length, workingNow < 2 ? 2 : 1);
      const picked = [];
      for (let i = 0; i < n; i++) {
        const idx = Math.floor(Math.random() * candidates.length);
        if (candidates[idx]) picked.push(candidates.splice(idx, 1)[0]);
      }
      picked.forEach((e) => kick(e));
      if (state.view === 'office') scheduleOfficeRefresh();
      if (state.view === 'chat' && state.rightTab === 'members') refreshRight();
    }, 3400);
  }

  function checkServer() {
    fetch('/api/health').then((r) => r.json()).then((d) => { state.health = d; }).catch(() => { state.health = { ok: false, claude: false }; });
  }

  // ── Boot ────────────────────────────────────────────────────────────────
  function init() {
    state = freshState();
    document.addEventListener('click', onClick);
    document.addEventListener('input', onInput);
    document.addEventListener('keydown', onKeydown);
    document.addEventListener('change', onChange);
    render();
    startActivitySim();
    setInterval(nudgeTick, 1000);
    checkServer();
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
  else init();
})();
