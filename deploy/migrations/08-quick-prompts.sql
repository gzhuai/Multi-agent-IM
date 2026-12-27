-- v3.1: 常见指令（快捷 prompt 模板）
CREATE TABLE IF NOT EXISTS quick_prompts (
    id         UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    title      VARCHAR(160) NOT NULL,
    content    TEXT NOT NULL,
    sort       INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO quick_prompts (id, title, content, sort) VALUES
('60000000-0000-4000-8000-000000000001', '给问渠装技能/文档',
'请把以下技能或文档学习并安装到 @问渠 的 profile 中：

{{输入}}

安装/学习后请用 5 行以内复述：① 它解决什么问题 ② 何时触发/使用 ③ 关键步骤与输出格式 ④ 红线/不能做什么 ⑤ 如何验证生效。若与你现有规则冲突，先指出冲突，不要静默覆盖。', 1),
('60000000-0000-4000-8000-000000000002', '造一个数字员工/角色包',
'请按「数字员工造人法」为以下岗位生成完整角色包并装填到对应员工的 workspace（先给出方案，等我确认后再写入）：

{{输入}}

需要包含：SOUL / IDENTITY / USER / AGENTS / CAPABILITY / BOUNDARY / PLAYBOOK / ACCEPTANCE / TOOLS / PLATFORM-ADAPTER，以及验收用例；岗位员工不得继承郜老师私人画像。', 2),
('60000000-0000-4000-8000-000000000003', 'COO 派活',
'@索菲娅 请把以下目标拆成任务并分派给合适员工：

{{输入}}

输出任务清单（任务 / 负责人 / 验收标准 / 截止 / 依赖），在群里 @ 对应员工推进；需要郜老师拍板的事项单独列出。', 3),
('60000000-0000-4000-8000-000000000004', '方案独立评审',
'@评审官 请对以下文档/方案做独立评审：

{{输入}}

第一行必须是 `VERDICT: PASS` 或 `VERDICT: REVISE`；然后输出：## 一票结论、## 必改项（编号列表）、## 逐条评审 / 回答、## 证据不足却当结论的地方。只评审，不替作者重写全文。', 4),
('60000000-0000-4000-8000-000000000005', '深度调研（问渠）',
'@问渠 请做一次深度调研：

决策命题 O：{{输入}}

先确认决策命题与范围；按 OSCAR 做证据分级（A/B/C/单源/待确认）；输出汇报卡：一句话判断 + 改变判断的事实 + 最大不确定性 + 缺口清单 + 需要郜老师定的那一个决定。', 5),
('60000000-0000-4000-8000-000000000006', '找资料（知识库检索员）',
'@知识库检索员 请在 WorkBuddy spaces / Obsidian 知识库 / 平台文档中检索：

{{输入}}

给出：最相关的文件路径 + 修改时间 + 一句话摘要 + 原文片段；找不到说明搜过哪些范围/关键词；注意冲突版本与旧版。只读，不要改源文件。', 6),
('60000000-0000-4000-8000-000000000007', 'GAxiom 审稿/把关',
'@GAxiom 请按总口径/红线审核以下方案或结论：

{{输入}}

先给结论（可开工 / 先改再开工 / 不可行），再列必改项与依据；区分已确认口径、历史口径与推断；不要替郜老师拍板未确认事项。', 7),
('60000000-0000-4000-8000-000000000008', '数据分析（雅典娜）',
'@雅典娜 请基于以下问题/数据做分析：

{{输入}}

先确认业务问题与指标口径；结论前置（3 条内）+ 数据依据/口径/时间范围 + 洞察与建议 + 不确定性/缺数据 [待确认]；不编数据、不处理原始学生/家长 PII。', 8)
ON CONFLICT (id) DO NOTHING;

-- 顺便回填一次上下文用量估算（已有消息按字符数近似，保留原有更高值）
UPDATE channels c SET context_tokens = LEAST(
    COALESCE(c.context_limit, 200000),
    GREATEST(COALESCE(c.context_tokens, 0), COALESCE((
        SELECT SUM(char_length(COALESCE(m.content->>'body', '')))
        FROM messages m WHERE m.channel_id = c.id
    ), 0))
);
