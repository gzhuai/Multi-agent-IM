-- v3.1: 项目组文档库 / 共享工作区（群公告文档真实内容）
CREATE TABLE IF NOT EXISTS documents (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    channel_id  UUID NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    name        VARCHAR(300) NOT NULL,
    content     TEXT NOT NULL DEFAULT '',
    size_bytes  INT NOT NULL DEFAULT 0,
    created_by  UUID,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_documents_channel ON documents(channel_id, updated_at DESC);

-- 演示项目组（绘本相册项目）的种子文档（若频道存在则补齐）
INSERT INTO documents (id, channel_id, name, content, size_bytes, created_by)
SELECT '50000000-0000-4000-8000-000000000001', id, '项目方案.md',
'# 绘本相册项目 · 项目方案

## 目标
为孩子制作一本可语音讲述的「绘本相册」，家长上传照片与文字，AI 自动生成故事与配图。

## 里程碑
1. 需求洞察与 PRD（产品经理）
2. 技术方案与架构评审（技术负责人）
3. 视觉规范与交互稿（设计）
4. 原型开发与内测（Claude Code / Codex 协同）
5. 营销文案与发布（市场）

## 协作约定
- 群主（辛西亚）负责拆解与督促，未 @ 的消息默认由群主响应。
- 每位员工在回复里 @ 下一位负责人，形成接力；最多 3 层防环。',
octet_length('# 绘本相册项目 · 项目方案'), '11111111-1111-1111-1111-111111111111'
FROM channels WHERE id = '20000000-0000-4000-8000-000000000001'
ON CONFLICT (id) DO NOTHING;

INSERT INTO documents (id, channel_id, name, content, size_bytes, created_by)
SELECT '50000000-0000-4000-8000-000000000002', id, 'PRD.md',
'# 绘本相册 · 产品需求文档（PRD）

## 核心用户
希望把家庭照片变成可讲述故事的年轻父母。

## 核心功能
- 上传照片 / 语音输入 → AI 生成故事文案
- 选择绘本风格（水彩 / 拼贴 / 卡通）
- 一键导出 PDF 电子绘本 + 分享链接

## 验收标准
- 3 分钟内完成一本 8 页绘本的首版生成
- 故事包含人物、场景、情绪三要素
- 支持二次编辑与重新生成',
octet_length('# 绘本相册 · 产品需求文档（PRD）'), '11111111-1111-1111-1111-111111111111'
FROM channels WHERE id = '20000000-0000-4000-8000-000000000001'
ON CONFLICT (id) DO NOTHING;

INSERT INTO documents (id, channel_id, name, content, size_bytes, created_by)
SELECT '50000000-0000-4000-8000-000000000003', id, '技术设计.md',
'# 绘本相册 · 技术设计

## 架构
- 前端：React + Vite
- 后端：Go API + PostgreSQL + 对象存储
- AI 能力：文本生成 DeepSeek / 图像生成外部服务

## 工作目录约定
- 代码：`projects/keepsake-album/`
- 设计稿：`docs/keepsake-album/design/`
- 产出归档：项目组归档（archive）目录

## 注意
- 所有高风险操作（执行 CLI / 改文件）需人类在 IM 内审批通过。',
octet_length('# 绘本相册 · 技术设计'), '11111111-1111-1111-1111-111111111111'
FROM channels WHERE id = '20000000-0000-4000-8000-000000000001'
ON CONFLICT (id) DO NOTHING;

-- 修正种子文档大小为实际内容字节数
UPDATE documents SET size_bytes = octet_length(content)
WHERE id IN ('50000000-0000-4000-8000-000000000001','50000000-0000-4000-8000-000000000002','50000000-0000-4000-8000-000000000003');
