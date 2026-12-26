-- ============================================================================
-- Deep Thinker v3.0 —— 演示种子数据（幂等，可重复执行）
-- 依赖：deploy/init-scripts/01-init-db.sql + deploy/migrations/02-v3.sql
--
--   * 开发用户固定 UUID：11111111-1111-1111-1111-111111111111（前端 v3 DEV 用户）
--   * 6 名 local_dev 员工 + 1 名 claude_code 真实工人
--   * 2 个项目组（群主：辛西亚）+ 群公告 + 初始消息
-- ============================================================================

-- 组织 + 开发用户
INSERT INTO organizations (id, name)
VALUES ('2b711d7c-29b1-429c-b61d-e93ddaa46e41', 'Default Org')
ON CONFLICT (id) DO NOTHING;

INSERT INTO users (id, organization_id, username, display_name, email, password_hash)
VALUES ('11111111-1111-1111-1111-111111111111', '2b711d7c-29b1-429c-b61d-e93ddaa46e41', 'dev', '你 · CEO', 'dev@example.com', '$2y$10$YqBXMddGtxh4Z.tM/8N2suWIUX.8voEV7G5/HnLx1i.6ZxYNym.Oq')
ON CONFLICT (id) DO NOTHING;

-- 已有库中 dev 用户仍是占位密码时补齐为真实 bcrypt（默认密码 dev123456）
UPDATE users SET password_hash = '$2y$10$YqBXMddGtxh4Z.tM/8N2suWIUX.8voEV7G5/HnLx1i.6ZxYNym.Oq'
WHERE id = '11111111-1111-1111-1111-111111111111' AND password_hash = 'dev-placeholder';

-- 员工（身份名片）
INSERT INTO agents (
    id, organization_id, name, display_name, en_name, handle, aliases, role, department, status,
    platform, model, soul, avatar_emoji, tags, role_docs, is_real_worker, connector_type
) VALUES
('10000000-0000-4000-8000-000000000001', '2b711d7c-29b1-429c-b61d-e93ddaa46e41', '辛西亚', '辛西亚', 'Cynthia', 'cynthia', '["辛西亚","cynthia"]',
 '项目经理 · 主 R', '项目管理', 'IDLE', 'local_dev', 'DeepSeek Chat', '铁腕但温柔的项目经理：先给结论，再给计划；喜欢把进度摆到台面上。', '🦞',
 '["项目协调","督促巡检","复盘"]', '["角色设定.md","项目管理SOP.md"]', FALSE, 'local_dev'),
('10000000-0000-4000-8000-000000000002', '2b711d7c-29b1-429c-b61d-e93ddaa46e41', '斯特拉', '斯特拉', 'Stella', 'stella', '["斯特拉","stella"]',
 '产品经理', '产品', 'IDLE', 'local_dev', 'Claude Sonnet 4.6', '克制、严谨的产品经理：先问为什么，再谈怎么做。', '🔮',
 '["需求洞察","PRD","用户研究"]', '["角色设定.md"]', FALSE, 'local_dev'),
('10000000-0000-4000-8000-000000000003', '2b711d7c-29b1-429c-b61d-e93ddaa46e41', '盖茨', '盖茨', 'Gates', 'gates', '["盖茨","gates"]',
 '技术负责人', '技术', 'IDLE', 'local_dev', 'DeepSeek Reasoner', '技术洁癖：先给方案，再给风险，最后才动手。', '🛠',
 '["技术方案","Claude Code 编排","评审"]', '["角色设定.md","工程规范.md"]', FALSE, 'local_dev'),
('10000000-0000-4000-8000-000000000004', '2b711d7c-29b1-429c-b61d-e93ddaa46e41', '萨默', '萨默', 'Summer', 'summer', '["萨默","summer"]',
 'UI/UX 设计师', '设计', 'IDLE', 'local_dev', 'Claude Sonnet 4.6', '细节控：先看参考再动手，输出必带规范与理由。', '🎨',
 '["视觉规范","交互","动效"]', '["角色设定.md","设计系统.md"]', FALSE, 'local_dev'),
('10000000-0000-4000-8000-000000000005', '2b711d7c-29b1-429c-b61d-e93ddaa46e41', '奥利维亚', '奥利维亚', 'Olivia', 'olivia', '["奥利维亚","olivia"]',
 '营销文案', '市场', 'IDLE', 'local_dev', 'DeepSeek Chat', '擅长情感营销的文案：一句话先打动人，再讲清楚。', '📣',
 '["文案","标题","情感营销"]', '["角色设定.md"]', FALSE, 'local_dev'),
('10000000-0000-4000-8000-000000000006', '2b711d7c-29b1-429c-b61d-e93ddaa46e41', '艾米丽', '艾米丽', 'Emily', 'emily', '["艾米丽","emily"]',
 'CEO 助理', '总经办', 'IDLE', 'local_dev', 'DeepSeek Chat', '条理清晰的 CEO 助理：待办、日程、复盘一把抓。', '🗂',
 '["待办整理","日程","复盘"]', '["角色设定.md"]', FALSE, 'local_dev'),
('10000000-0000-4000-8000-000000000007', '2b711d7c-29b1-429c-b61d-e93ddaa46e41', 'Claude Code', 'Claude Code', 'Claude Code', 'claude', '["claude code","claudecode","claude","claude-code"]',
 '执行工人 · 真实 CLI', '技术', 'IDLE', 'claude_code', 'Claude Code CLI · 本机', '', '⚡',
 '["读写文件","Shell","Git"]', '["角色设定.md","工作目录约定.md"]', TRUE, 'claude_code')
ON CONFLICT (id) DO NOTHING;

-- 安置（placement）
INSERT INTO placements (id, agent_id, platform, endpoint, workspace, channels, status, config) VALUES
('30000000-0000-4000-8000-000000000001', '10000000-0000-4000-8000-000000000001', 'local_dev', 'localdev://employees/10000000-0000-4000-8000-000000000001', NULL, '["内部 IM","飞书"]', 'active', '{}'),
('30000000-0000-4000-8000-000000000002', '10000000-0000-4000-8000-000000000002', 'local_dev', 'localdev://employees/10000000-0000-4000-8000-000000000002', NULL, '["内部 IM"]', 'active', '{}'),
('30000000-0000-4000-8000-000000000003', '10000000-0000-4000-8000-000000000003', 'local_dev', 'localdev://employees/10000000-0000-4000-8000-000000000003', NULL, '["内部 IM"]', 'active', '{}'),
('30000000-0000-4000-8000-000000000004', '10000000-0000-4000-8000-000000000004', 'local_dev', 'localdev://employees/10000000-0000-4000-8000-000000000004', NULL, '["内部 IM"]', 'active', '{}'),
('30000000-0000-4000-8000-000000000005', '10000000-0000-4000-8000-000000000005', 'local_dev', 'localdev://employees/10000000-0000-4000-8000-000000000005', NULL, '["内部 IM"]', 'active', '{}'),
('30000000-0000-4000-8000-000000000006', '10000000-0000-4000-8000-000000000006', 'local_dev', 'localdev://employees/10000000-0000-4000-8000-000000000006', NULL, '["内部 IM"]', 'active', '{}'),
('30000000-0000-4000-8000-000000000007', '10000000-0000-4000-8000-000000000007', 'claude_code', 'cli://local/claude-code', NULL, '["内部 IM"]', 'active', '{}')
ON CONFLICT (agent_id) DO NOTHING;

-- 项目组
INSERT INTO channels (id, organization_id, name, type, is_agent_channel, created_by, owner_id, announcement, context_tokens, context_limit, nudge_enabled, nudge_interval, nudge_checks)
VALUES
('20000000-0000-4000-8000-000000000001', '2b711d7c-29b1-429c-b61d-e93ddaa46e41', '绘本相册项目', 'group', TRUE,
 '11111111-1111-1111-1111-111111111111', '10000000-0000-4000-8000-000000000001',
 '{"title":"绘本相册项目 · 统一工作区","path":"docs/keepsake-album/README.md","docs":[{"name":"项目方案.md","size":"3.1 KB"},{"name":"PRD.md","size":"5.4 KB"},{"name":"技术设计.md","size":"4.0 KB"}]}'::jsonb,
 18400, 200000, FALSE, 300, 0),
('20000000-0000-4000-8000-000000000002', '2b711d7c-29b1-429c-b61d-e93ddaa46e41', '快速研发小组', 'group', TRUE,
 '11111111-1111-1111-1111-111111111111', '10000000-0000-4000-8000-000000000001',
 '{"title":"快速研发小组 · 工作区","path":"docs/rd-squad/README.md","docs":[]}'::jsonb,
 0, 200000, FALSE, 300, 0)
ON CONFLICT (id) DO NOTHING;

-- 频道成员
INSERT INTO channel_members (channel_id, member_id, member_type, role) VALUES
('20000000-0000-4000-8000-000000000001', '11111111-1111-1111-1111-111111111111', 'user', 'admin'),
('20000000-0000-4000-8000-000000000001', '10000000-0000-4000-8000-000000000001', 'agent', 'owner'),
('20000000-0000-4000-8000-000000000001', '10000000-0000-4000-8000-000000000002', 'agent', 'member'),
('20000000-0000-4000-8000-000000000001', '10000000-0000-4000-8000-000000000003', 'agent', 'member'),
('20000000-0000-4000-8000-000000000001', '10000000-0000-4000-8000-000000000004', 'agent', 'member'),
('20000000-0000-4000-8000-000000000001', '10000000-0000-4000-8000-000000000005', 'agent', 'member'),
('20000000-0000-4000-8000-000000000001', '10000000-0000-4000-8000-000000000007', 'agent', 'member'),
('20000000-0000-4000-8000-000000000002', '11111111-1111-1111-1111-111111111111', 'user', 'admin'),
('20000000-0000-4000-8000-000000000002', '10000000-0000-4000-8000-000000000001', 'agent', 'owner'),
('20000000-0000-4000-8000-000000000002', '10000000-0000-4000-8000-000000000002', 'agent', 'member'),
('20000000-0000-4000-8000-000000000002', '10000000-0000-4000-8000-000000000003', 'agent', 'member')
ON CONFLICT DO NOTHING;

-- 初始消息（固定时间戳，可重复执行）
INSERT INTO messages (id, channel_id, sender_id, sender_type, content, meta, created_at) VALUES
('40000000-0000-4000-8000-000000000001', '20000000-0000-4000-8000-000000000001', '11111111-1111-1111-1111-111111111111', 'human',
 '{"type":"text","body":"早上好，@辛西亚 你来牵头同步一下计划。"}'::jsonb,
 '{"chips":[{"type":"route","text":"@定向触发：辛西亚（只唤醒被 @ 的员工）"}]}'::jsonb,
 '2026-12-22 09:12:00+08'),
('40000000-0000-4000-8000-000000000002', '20000000-0000-4000-8000-000000000001', '10000000-0000-4000-8000-000000000001', 'agent',
 '{"type":"text","body":"收到 ✅ 项目方案已更新在群公告。@盖茨 请继续推进技术方案。"}'::jsonb,
 '{"chips":[{"type":"relay","text":"深度 1/3 · 由 辛西亚 @ 触发"}]}'::jsonb,
 '2026-12-22 09:13:00+08'),
('40000000-0000-4000-8000-000000000003', '20000000-0000-4000-8000-000000000001', '00000000-0000-4000-8000-000000000000', 'system',
 '{"type":"text","body":"📌 群主 辛西亚 是唯一主 R：接收未 @ 的消息、协调、督促、可 @ 任何员工。"}'::jsonb,
 '{}'::jsonb,
 '2026-12-22 09:14:00+08')
ON CONFLICT (id, created_at) DO NOTHING;
