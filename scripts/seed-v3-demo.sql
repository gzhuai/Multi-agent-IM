-- ============================================================================
-- Deep Thinker v3.0 —— 演示种子数据（幂等，可重复执行）
-- 依赖：deploy/init-scripts/01-init-db.sql + deploy/migrations/02-v3.sql
--
--   * 开发用户固定 UUID：11111111-1111-1111-1111-111111111111（前端 v3 DEV 用户）
--   * 1 名 claude_code 真实工人（6 名 local_dev 演示员工已移除：只会聊天、没有真实工作能力）
--   * 2 个项目组（无群主，等待人类指定）+ 群公告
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
-- 说明：早期 6 名 local_dev 演示员工（辛西亚/斯特拉/盖茨/萨默/奥利维亚/艾米丽）只会聊天、
-- 没有真实工作能力和工作目录，已从种子中移除，避免每次重启被重新加回来。
INSERT INTO agents (
    id, organization_id, name, display_name, en_name, handle, aliases, role, department, status,
    platform, model, soul, avatar_emoji, tags, role_docs, is_real_worker, connector_type
) VALUES
('10000000-0000-4000-8000-000000000007', '2b711d7c-29b1-429c-b61d-e93ddaa46e41', 'Claude Code', 'Claude Code', 'Claude Code', 'claude', '["claude code","claudecode","claude","claude-code"]',
 '执行工人 · 真实 CLI', '技术', 'IDLE', 'claude_code', 'Claude Code CLI · 本机', '', '⚡',
 '["读写文件","Shell","Git"]', '["角色设定.md","工作目录约定.md"]', TRUE, 'claude_code')
ON CONFLICT (id) DO NOTHING;

-- 安置（placement）
INSERT INTO placements (id, agent_id, platform, endpoint, workspace, channels, status, config) VALUES
('30000000-0000-4000-8000-000000000007', '10000000-0000-4000-8000-000000000007', 'claude_code', 'cli://local/claude-code', NULL, '["内部 IM"]', 'active', '{}')
ON CONFLICT (agent_id) DO NOTHING;

-- 项目组
INSERT INTO channels (id, organization_id, name, type, is_agent_channel, created_by, owner_id, announcement, context_tokens, context_limit, nudge_enabled, nudge_interval, nudge_checks)
VALUES
('20000000-0000-4000-8000-000000000001', '2b711d7c-29b1-429c-b61d-e93ddaa46e41', '绘本相册项目', 'group', TRUE,
 '11111111-1111-1111-1111-111111111111', NULL,
 '{"title":"绘本相册项目 · 统一工作区","path":"docs/keepsake-album/README.md","docs":[{"name":"项目方案.md","size":"3.1 KB"},{"name":"PRD.md","size":"5.4 KB"},{"name":"技术设计.md","size":"4.0 KB"}]}'::jsonb,
 18400, 200000, FALSE, 300, 0),
('20000000-0000-4000-8000-000000000002', '2b711d7c-29b1-429c-b61d-e93ddaa46e41', '快速研发小组', 'group', TRUE,
 '11111111-1111-1111-1111-111111111111', NULL,
 '{"title":"快速研发小组 · 工作区","path":"docs/rd-squad/README.md","docs":[]}'::jsonb,
 0, 200000, FALSE, 300, 0)
ON CONFLICT (id) DO NOTHING;

-- 频道成员（只保留人类创建者与真实工人 Claude Code；演示员工已移除）
INSERT INTO channel_members (channel_id, member_id, member_type, role) VALUES
('20000000-0000-4000-8000-000000000001', '11111111-1111-1111-1111-111111111111', 'user', 'admin'),
('20000000-0000-4000-8000-000000000001', '10000000-0000-4000-8000-000000000007', 'agent', 'member'),
('20000000-0000-4000-8000-000000000002', '11111111-1111-1111-1111-111111111111', 'user', 'admin')
ON CONFLICT DO NOTHING;
