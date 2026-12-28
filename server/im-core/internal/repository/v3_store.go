package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/multi-agent-im/im-core/internal/domain"
)

// ───────────────────────────────────────────────────────────────────────────
// v3 仓储层（P1-1）：员工 / 安置 / 频道设置 / 归档
// 依赖 deploy/migrations/02-v3.sql 的扩展列与新表。
// 与既有代码一致：数据库不可用时返回 "database not available" 错误。
// ───────────────────────────────────────────────────────────────────────────

// DefaultOrganizationID 与 channel_handler / agent-runtime 的默认组织保持一致。
const DefaultOrganizationID = "2b711d7c-29b1-429c-b61d-e93ddaa46e41"

func (s *PostgresStore) available() bool {
	return s != nil && s.pool != nil
}

func errNoDB() error { return fmt.Errorf("database not available") }

// employeeSelect 查询员工名片 + 安置信息（LEFT JOIN placements）。
const employeeSelect = `
SELECT a.id::text, a.name, COALESCE(a.en_name, ''), COALESCE(a.handle, ''),
       COALESCE(a.aliases, '[]'::jsonb), COALESCE(a.role, ''), COALESCE(a.department, ''),
       COALESCE(a.platform, 'openclaw'), COALESCE(a.model, ''), COALESCE(a.soul, ''),
       COALESCE(a.avatar_emoji, ''), COALESCE(a.avatar_grad, ''),
       COALESCE(a.tags, '[]'::jsonb), COALESCE(a.role_docs, '[]'::jsonb),
       COALESCE(a.is_real_worker, FALSE), COALESCE(a.status, ''), COALESCE(a.active_since, 0),
       (p.id IS NOT NULL),
       COALESCE(p.id::text, ''), COALESCE(p.platform, ''), COALESCE(p.endpoint, ''), COALESCE(p.workspace, ''),
       COALESCE(p.channels, '[]'::jsonb), COALESCE(p.model_template_id::text, ''), COALESCE(p.credential_ref, ''),
       COALESCE(p.status, ''), COALESCE(p.config, '{}'::jsonb), COALESCE(p.provisioned_at, NOW())
FROM agents a
LEFT JOIN placements p ON p.agent_id = a.id`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanEmployee(row rowScanner) (domain.Employee, error) {
	var e domain.Employee
	var aliasesRaw, tagsRaw, docsRaw, pChannels, pConfig []byte
	var hasPlacement bool
	var pID, pPlatform, pEndpoint, pWorkspace, pModelTpl, pCredRef, pStatus string
	var pProvisionedAt time.Time

	err := row.Scan(
		&e.ID, &e.Name, &e.EnName, &e.Handle,
		&aliasesRaw, &e.Role, &e.Team,
		&e.Platform, &e.Model, &e.Soul,
		&e.AvatarEmoji, &e.AvatarGrad,
		&tagsRaw, &docsRaw,
		&e.IsRealWorker, &e.Status, &e.ActiveSince,
		&hasPlacement,
		&pID, &pPlatform, &pEndpoint, &pWorkspace,
		&pChannels, &pModelTpl, &pCredRef,
		&pStatus, &pConfig, &pProvisionedAt,
	)
	if err != nil {
		return e, err
	}
	_ = json.Unmarshal(aliasesRaw, &e.Aliases)
	_ = json.Unmarshal(tagsRaw, &e.Tags)
	_ = json.Unmarshal(docsRaw, &e.RoleDocs)
	if hasPlacement {
		var chs []string
		var cfg map[string]any
		_ = json.Unmarshal(pChannels, &chs)
		_ = json.Unmarshal(pConfig, &cfg)
		e.Placement = &domain.Placement{
			ID: pID, AgentID: e.ID, Platform: pPlatform, Endpoint: pEndpoint,
			Workspace: pWorkspace, Channels: chs, ModelTemplateID: pModelTpl,
			CredentialRef: pCredRef, Status: pStatus, Config: cfg, ProvisionedAt: pProvisionedAt,
		}
	}
	return e, nil
}

func marshalJSONB(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

// uuidOrEmpty 仅当 s 是合法 UUID 形态时返回它，否则返回空串（交给 SQL NULLIF 处理）。
func uuidOrEmpty(s string) string {
	if len(s) == 36 && s[8] == '-' && s[13] == '-' && s[18] == '-' && s[23] == '-' {
		return s
	}
	return ""
}

// ── 员工 ─────────────────────────────────────────────────────────────────────

// ListEmployees 返回全部员工（含安置信息），按创建时间排序。
func (s *PostgresStore) ListEmployees(ctx context.Context) ([]domain.Employee, error) {
	if !s.available() {
		return nil, errNoDB()
	}
	rows, err := s.pool.Query(ctx, employeeSelect+` ORDER BY a.created_at ASC, a.name ASC`)
	if err != nil {
		return nil, fmt.Errorf("list employees: %w", err)
	}
	defer rows.Close()
	employees := make([]domain.Employee, 0)
	for rows.Next() {
		e, err := scanEmployee(rows)
		if err != nil {
			return nil, fmt.Errorf("scan employee: %w", err)
		}
		employees = append(employees, e)
	}
	return employees, rows.Err()
}

// GetEmployee 按 ID 返回员工；不存在返回 (nil, nil)。
func (s *PostgresStore) GetEmployee(ctx context.Context, id string) (*domain.Employee, error) {
	if !s.available() {
		return nil, errNoDB()
	}
	row := s.pool.QueryRow(ctx, employeeSelect+` WHERE a.id = $1::uuid`, id)
	e, err := scanEmployee(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get employee: %w", err)
	}
	return &e, nil
}

// CreateEmployee 在一个事务里写入 agents + placements（并确保默认组织存在）。
func (s *PostgresStore) CreateEmployee(ctx context.Context, e *domain.Employee) error {
	if !s.available() {
		return errNoDB()
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	// 默认组织不存在时补一条，避免 agents.organization_id 外键失败
	if _, err := tx.Exec(ctx,
		`INSERT INTO organizations (id, name) VALUES ($1::uuid, 'Default Org') ON CONFLICT (id) DO NOTHING`,
		DefaultOrganizationID,
	); err != nil {
		return fmt.Errorf("ensure org: %w", err)
	}

	status := e.Status
	if status == "" {
		status = "IDLE"
	}
	displayName := e.Name
	_, err = tx.Exec(ctx, `
		INSERT INTO agents (
			id, organization_id, name, display_name, en_name, handle, aliases,
			role, department, status, platform, model, soul, avatar_emoji, avatar_grad,
			tags, role_docs, is_real_worker, active_since, connector_type, connector_config
		) VALUES (
			$1::uuid, $2::uuid, $3, $4, $5, $6, $7::jsonb,
			$8, $9, $10, $11, $12, $13, $14, $15,
			$16::jsonb, $17::jsonb, $18, $19, $20, '{}'::jsonb
		)`,
		e.ID, DefaultOrganizationID, e.Name, displayName, e.EnName, e.Handle, marshalJSONB(e.Aliases),
		e.Role, e.Team, status, e.Platform, e.Model, e.Soul, e.AvatarEmoji, e.AvatarGrad,
		marshalJSONB(e.Tags), marshalJSONB(e.RoleDocs), e.IsRealWorker, e.ActiveSince, e.Platform,
	)
	if err != nil {
		return fmt.Errorf("insert agent: %w", err)
	}

	if p := e.Placement; p != nil {
		pStatus := p.Status
		if pStatus == "" {
			pStatus = domain.PlacementActive
		}
		provisionedAt := p.ProvisionedAt
		if provisionedAt.IsZero() {
			provisionedAt = time.Now()
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO placements (
				id, agent_id, platform, endpoint, workspace, channels,
				model_template_id, credential_ref, status, config, provisioned_at
			) VALUES (
				$1::uuid, $2::uuid, $3, $4, $5, $6::jsonb,
				NULLIF($7, '')::uuid, $8, $9, $10::jsonb, $11
			)`,
			p.ID, e.ID, p.Platform, p.Endpoint, p.Workspace, marshalJSONB(p.Channels),
			uuidOrEmpty(p.ModelTemplateID), p.CredentialRef, pStatus, marshalJSONB(p.Config), provisionedAt,
		); err != nil {
			return fmt.Errorf("insert placement: %w", err)
		}
	}
	return tx.Commit(ctx)
}

// UpdateEmployee 更新员工名片基础字段（不含安置）。
func (s *PostgresStore) UpdateEmployee(ctx context.Context, e *domain.Employee) error {
	if !s.available() {
		return errNoDB()
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE agents SET
			name = $2, en_name = $3, handle = $4, aliases = $5::jsonb,
			role = $6, department = $7, model = $8, soul = $9,
			avatar_emoji = $10, avatar_grad = $11, tags = $12::jsonb, role_docs = $13::jsonb,
			updated_at = NOW()
		WHERE id = $1::uuid`,
		e.ID, e.Name, e.EnName, e.Handle, marshalJSONB(e.Aliases),
		e.Role, e.Team, e.Model, e.Soul,
		e.AvatarEmoji, e.AvatarGrad, marshalJSONB(e.Tags), marshalJSONB(e.RoleDocs),
	)
	if err != nil {
		return fmt.Errorf("update employee: %w", err)
	}
	return nil
}

// UpdateAgentStatus 持久化员工实时状态（由事件桥根据 agent_event 更新）。
func (s *PostgresStore) UpdateAgentStatus(ctx context.Context, agentID, status string) error {
	if !s.available() {
		return errNoDB()
	}
	_, err := s.pool.Exec(ctx,
		`UPDATE agents SET status = $2, updated_at = NOW() WHERE id = $1::uuid`,
		agentID, status)
	if err != nil {
		return fmt.Errorf("update agent status: %w", err)
	}
	return nil
}

// UpdatePlacement 持久化 provision 返回的最新安置信息（端点 / 工作区 / 渠道 / 配置）。
func (s *PostgresStore) UpdatePlacement(ctx context.Context, agentID string, p *domain.Placement) error {
	if !s.available() {
		return errNoDB()
	}
	if p == nil {
		return nil
	}
	status := p.Status
	if status == "" {
		status = domain.PlacementActive
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE placements SET endpoint = $2, workspace = $3, channels = $4::jsonb,
			config = $5::jsonb, status = $6
		WHERE agent_id = $1::uuid`,
		agentID, p.Endpoint, p.Workspace, marshalJSONB(p.Channels), marshalJSONB(p.Config), status,
	)
	if err != nil {
		return fmt.Errorf("update placement: %w", err)
	}
	return nil
}

// TouchPlacement 重新安置：将安置状态置回 active 并刷新 provisioned_at。
func (s *PostgresStore) TouchPlacement(ctx context.Context, agentID string, at time.Time) error {
	if !s.available() {
		return errNoDB()
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE placements SET status = $2, provisioned_at = $3 WHERE agent_id = $1::uuid`,
		agentID, domain.PlacementActive, at)
	if err != nil {
		return fmt.Errorf("touch placement: %w", err)
	}
	return nil
}

// OfflineEmployee 下线：安置置 offline，员工状态置 OFFLINE。
func (s *PostgresStore) OfflineEmployee(ctx context.Context, agentID string) error {
	if !s.available() {
		return errNoDB()
	}
	if _, err := s.pool.Exec(ctx,
		`UPDATE placements SET status = $2 WHERE agent_id = $1::uuid`,
		agentID, domain.PlacementOffline); err != nil {
		return fmt.Errorf("offline placement: %w", err)
	}
	if _, err := s.pool.Exec(ctx,
		`UPDATE agents SET status = 'OFFLINE', updated_at = NOW() WHERE id = $1::uuid`,
		agentID); err != nil {
		return fmt.Errorf("offline agent: %w", err)
	}
	return nil
}

// ── 频道路由信息（v3 调度接线用） ───────────────────────────────────────────

// GetChannelRoutingInfo 读取频道的路由信息（类型 / 群主 / 员工成员列表）；频道不存在返回 (nil, nil)。
func (s *PostgresStore) GetChannelRoutingInfo(ctx context.Context, channelID string) (*domain.ChannelRoutingInfo, error) {
	if !s.available() {
		return nil, errNoDB()
	}
	row := s.pool.QueryRow(ctx, `
		SELECT c.id::text, c.type, COALESCE(c.owner_id::text, ''),
		       COALESCE(array_agg(cm.member_id::text) FILTER (WHERE cm.member_type = 'agent'), '{}')
		FROM channels c
		LEFT JOIN channel_members cm ON cm.channel_id = c.id
		WHERE c.id = $1::uuid
		GROUP BY c.id`, channelID)
	var info domain.ChannelRoutingInfo
	err := row.Scan(&info.ID, &info.Type, &info.OwnerID, &info.MemberEmployeeIDs)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get channel routing info: %w", err)
	}
	if info.MemberEmployeeIDs == nil {
		info.MemberEmployeeIDs = []string{}
	}
	return &info, nil
}

// ── 频道设置（群主 / 公告 / 督促 / 上下文） ─────────────────────────────────

// GetChannelSettings 读取频道 v3 设置；频道不存在返回 (nil, nil)。
func (s *PostgresStore) GetChannelSettings(ctx context.Context, channelID string) (*domain.ConversationSettings, error) {
	if !s.available() {
		return nil, errNoDB()
	}
	row := s.pool.QueryRow(ctx, `
		SELECT COALESCE(owner_id::text, ''), COALESCE(announcement, '{}'::jsonb),
		       COALESCE(context_tokens, 0), COALESCE(context_limit, 200000),
		       COALESCE(nudge_enabled, FALSE), COALESCE(nudge_interval, 30),
		       COALESCE(nudge_checks, 0), nudge_last_run, COALESCE(approval_mode, 'always')
		FROM channels WHERE id = $1::uuid`, channelID)

	var st domain.ConversationSettings
	var annRaw []byte
	var lastRun sql.NullTime
	err := row.Scan(&st.OwnerID, &annRaw, &st.ContextTokens, &st.ContextLimit,
		&st.NudgeEnabled, &st.NudgeInterval, &st.NudgeChecks, &lastRun, &st.ApprovalMode)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get channel settings: %w", err)
	}
	_ = json.Unmarshal(annRaw, &st.Announcement)
	if lastRun.Valid {
		t := lastRun.Time
		st.NudgeLastRun = &t
	}
	return &st, nil
}

// UpdateChannelSettings 写回频道 v3 设置。
func (s *PostgresStore) UpdateChannelSettings(ctx context.Context, channelID string, st *domain.ConversationSettings) error {
	if !s.available() {
		return errNoDB()
	}
	var lastRun any
	if st.NudgeLastRun != nil {
		lastRun = *st.NudgeLastRun
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE channels SET
			owner_id = NULLIF($2, '')::uuid,
			announcement = $3::jsonb,
			context_tokens = $4,
			context_limit = $5,
			nudge_enabled = $6,
			nudge_interval = $7,
			nudge_checks = $8,
			nudge_last_run = $9,
			approval_mode = $10
		WHERE id = $1::uuid`,
		channelID, st.OwnerID, marshalJSONB(st.Announcement),
		st.ContextTokens, st.ContextLimit, st.NudgeEnabled, st.NudgeInterval, st.NudgeChecks, lastRun,
		st.ApprovalMode,
	)
	if err != nil {
		return fmt.Errorf("update channel settings: %w", err)
	}
	return nil
}

// AutoStopNudge 在群主输出【结项汇报】等收口信号时自动关闭该频道的督促巡检（目标模式收口）。
// 返回是否真的从开启变成了关闭。
func (s *PostgresStore) AutoStopNudge(ctx context.Context, channelID string) (bool, error) {
	if !s.available() {
		return false, errNoDB()
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE channels SET nudge_enabled = FALSE, nudge_last_run = NULL
		WHERE id = $1::uuid AND nudge_enabled = TRUE`, channelID)
	if err != nil {
		return false, fmt.Errorf("auto stop nudge: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// GetChannelName 返回频道名；不存在返回 ("", nil)。
func (s *PostgresStore) GetChannelName(ctx context.Context, channelID string) (string, error) {
	if !s.available() {
		return "", errNoDB()
	}
	var name string
	err := s.pool.QueryRow(ctx, `SELECT name FROM channels WHERE id = $1::uuid`, channelID).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get channel name: %w", err)
	}
	return name, nil
}

// ── 消息（归档用） ───────────────────────────────────────────────────────────

// ListChannelMessages 按时间正序返回频道消息（带发送者显示名，用于归档 markdown）。
func (s *PostgresStore) ListChannelMessages(ctx context.Context, channelID string, limit int) ([]domain.Message, error) {
	if !s.available() {
		return nil, errNoDB()
	}
	if limit <= 0 {
		limit = 2000
	}
	rows, err := s.pool.Query(ctx, `
		SELECT m.id::text, m.channel_id::text, m.sender_id::text, m.sender_type,
		       COALESCE(a.name, u.display_name, u.username, '') AS sender_name,
		       COALESCE(m.content->>'body', '') AS body,
		       m.reply_to::text, m.created_at
		FROM messages m
		LEFT JOIN agents a ON m.sender_type = 'agent' AND a.id = m.sender_id
		LEFT JOIN users u ON m.sender_type = 'human' AND u.id = m.sender_id
		WHERE m.channel_id = $1::uuid
		ORDER BY m.created_at ASC
		LIMIT $2`, channelID, limit)
	if err != nil {
		return nil, fmt.Errorf("list channel messages: %w", err)
	}
	defer rows.Close()

	msgs := make([]domain.Message, 0)
	for rows.Next() {
		var m domain.Message
		var replyTo sql.NullString
		if err := rows.Scan(&m.ID, &m.ChannelID, &m.SenderID, &m.SenderType,
			&m.SenderName, &m.Content, &replyTo, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan message: %w", err)
		}
		if replyTo.Valid {
			r := replyTo.String
			m.ReplyTo = &r
		}
		msgs = append(msgs, m)
	}
	return msgs, rows.Err()
}

// DeleteChannelMessages 清空频道消息（归档 / 重置上下文用）。
func (s *PostgresStore) DeleteChannelMessages(ctx context.Context, channelID string) error {
	if !s.available() {
		return errNoDB()
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM messages WHERE channel_id = $1::uuid`, channelID)
	if err != nil {
		return fmt.Errorf("delete channel messages: %w", err)
	}
	return nil
}

// ── 归档 ─────────────────────────────────────────────────────────────────────

// CreateArchive 写入一条归档。
func (s *PostgresStore) CreateArchive(ctx context.Context, a *domain.Archive) error {
	if !s.available() {
		return errNoDB()
	}
	at := a.CreatedAt
	if at.IsZero() {
		at = time.Now()
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO archives (id, channel_id, name, markdown, tokens, created_at)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6)`,
		a.ID, a.ChannelID, a.Name, a.Markdown, a.Tokens, at)
	if err != nil {
		return fmt.Errorf("create archive: %w", err)
	}
	return nil
}

// ListArchives 列出频道的归档（不返回 markdown 正文，按时间倒序）。
func (s *PostgresStore) ListArchives(ctx context.Context, channelID string) ([]domain.Archive, error) {
	if !s.available() {
		return nil, errNoDB()
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, channel_id::text, name, tokens, created_at
		FROM archives WHERE channel_id = $1::uuid
		ORDER BY created_at DESC`, channelID)
	if err != nil {
		return nil, fmt.Errorf("list archives: %w", err)
	}
	defer rows.Close()
	out := make([]domain.Archive, 0)
	for rows.Next() {
		var a domain.Archive
		if err := rows.Scan(&a.ID, &a.ChannelID, &a.Name, &a.Tokens, &a.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan archive: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetArchive 取单条归档（含 markdown）；不存在返回 (nil, nil)。
func (s *PostgresStore) GetArchive(ctx context.Context, id string) (*domain.Archive, error) {
	if !s.available() {
		return nil, errNoDB()
	}
	var a domain.Archive
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, channel_id::text, name, markdown, tokens, created_at
		FROM archives WHERE id = $1::uuid`, id).
		Scan(&a.ID, &a.ChannelID, &a.Name, &a.Markdown, &a.Tokens, &a.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get archive: %w", err)
	}
	return &a, nil
}
