-- ============================================================================
-- Multi-agent-IM v3.0 迁移：AI 版飞书 —— 员工名录 / 安置 / 项目组群主 / 督促 / 归档 / 配置模板
-- 依据：docs/POSITIONING-V3.md (v3.1) + docs/V3-WORK-ORDER.md
-- 幂等：可重复执行
-- ============================================================================

-- 1) 员工扩展（agents 原表已含 name/role/department/status/identity/persona/connector_*）
ALTER TABLE agents ADD COLUMN IF NOT EXISTS platform       VARCHAR(30) DEFAULT 'openclaw';  -- openclaw | hermes | claude_code | local_dev
ALTER TABLE agents ADD COLUMN IF NOT EXISTS model          VARCHAR(120) DEFAULT '';          -- 模型模板名（展示用；平台不下场推理）
ALTER TABLE agents ADD COLUMN IF NOT EXISTS en_name        VARCHAR(100);
ALTER TABLE agents ADD COLUMN IF NOT EXISTS handle         VARCHAR(100);
ALTER TABLE agents ADD COLUMN IF NOT EXISTS aliases        JSONB DEFAULT '[]';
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
    endpoint           VARCHAR(500) NOT NULL,          -- localdev://employees/<id> / openclaw://local/agent-x / cli://local/claude-code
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

-- 4) 消息扩展（路由标签 / 工具卡 / 真实 CLI 元数据 / 接力信息）—— messages 为分区表，需对父表及分区生效
ALTER TABLE messages ADD COLUMN IF NOT EXISTS meta JSONB DEFAULT '{}';

-- 4b) 原 init 脚本只建了 2024-06 分区：补一个 DEFAULT 分区，保证任意时间的消息都能写入
CREATE TABLE IF NOT EXISTS messages_default PARTITION OF messages DEFAULT;

-- 5) 归档（资产雏形）
CREATE TABLE IF NOT EXISTS archives (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    channel_id  UUID NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    name        VARCHAR(300) NOT NULL,
    markdown    TEXT NOT NULL,
    tokens      INT DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_archives_channel ON archives(channel_id, created_at DESC);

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

-- 7) 核心配置（JSON + 版本历史）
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

-- 8) 基础种子模板（可重复执行）
INSERT INTO config_templates (kind, name, provider, model, note)
SELECT 'model', 'DeepSeek Chat', 'DeepSeek', 'deepseek-chat', '低耗 · 日常对话 / 协调'
WHERE NOT EXISTS (SELECT 1 FROM config_templates WHERE kind = 'model' AND name = 'DeepSeek Chat');
INSERT INTO config_templates (kind, name, provider, model, note)
SELECT 'model', 'DeepSeek Reasoner', 'DeepSeek', 'deepseek-reasoner', '深度推理 · 规划拆解'
WHERE NOT EXISTS (SELECT 1 FROM config_templates WHERE kind = 'model' AND name = 'DeepSeek Reasoner');
INSERT INTO config_templates (kind, name, provider, model, note)
SELECT 'model', 'Claude Sonnet 4.6', 'Anthropic', 'claude-sonnet-4-6', '综合最强 · 产品 / 设计 / 开发'
WHERE NOT EXISTS (SELECT 1 FROM config_templates WHERE kind = 'model' AND name = 'Claude Sonnet 4.6');
INSERT INTO config_templates (kind, name, provider, model, note)
SELECT 'model', 'GPT-4o', 'OpenAI', 'gpt-4o', '多模态 · 文案 / 营销'
WHERE NOT EXISTS (SELECT 1 FROM config_templates WHERE kind = 'model' AND name = 'GPT-4o');
INSERT INTO config_templates (kind, name, provider, model, note)
SELECT 'model', 'Gemini 2.5 Pro', 'Google', 'gemini-2.5-pro', '长上下文 · 知识密集'
WHERE NOT EXISTS (SELECT 1 FROM config_templates WHERE kind = 'model' AND name = 'Gemini 2.5 Pro');

INSERT INTO config_templates (kind, name, provider, model, note)
SELECT 'channel', '内部 IM', 'builtin', NULL, '内置 · 始终开启'
WHERE NOT EXISTS (SELECT 1 FROM config_templates WHERE kind = 'channel' AND name = '内部 IM');
INSERT INTO config_templates (kind, name, provider, model, note)
SELECT 'channel', '飞书', 'feishu', NULL, '外部渠道共存'
WHERE NOT EXISTS (SELECT 1 FROM config_templates WHERE kind = 'channel' AND name = '飞书');
INSERT INTO config_templates (kind, name, provider, model, note)
SELECT 'channel', '钉钉', 'dingtalk', NULL, '外部渠道共存'
WHERE NOT EXISTS (SELECT 1 FROM config_templates WHERE kind = 'channel' AND name = '钉钉');
