package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/multi-agent-im/im-core/internal/domain"
)

// ───────────────────────────────────────────────────────────────────────────
// v3 仓储层（P1-3 / P1-6）：督促巡检扫描 / 配置模板库 / 核心配置
// ───────────────────────────────────────────────────────────────────────────

// ListDueNudges 返回当前到期需要督促巡检的项目组（nudge_enabled 且到了间隔）。
func (s *PostgresStore) ListDueNudges(ctx context.Context, now time.Time) ([]domain.NudgeTarget, error) {
	if !s.available() {
		return nil, errNoDB()
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, owner_id::text, COALESCE(nudge_interval, 30), COALESCE(nudge_checks, 0)
		FROM channels
		WHERE nudge_enabled = TRUE
		  AND owner_id IS NOT NULL
		  AND (nudge_last_run IS NULL
		       OR nudge_last_run <= $1::timestamptz - (COALESCE(nudge_interval, 30) * interval '1 second'))`,
		now)
	if err != nil {
		return nil, fmt.Errorf("list due nudges: %w", err)
	}
	defer rows.Close()
	out := make([]domain.NudgeTarget, 0)
	for rows.Next() {
		var t domain.NudgeTarget
		if err := rows.Scan(&t.ChannelID, &t.OwnerID, &t.IntervalSeconds, &t.Checks); err != nil {
			return nil, fmt.Errorf("scan nudge target: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RecordNudgeRun 记录一次督促巡检：刷新 nudge_last_run，nudge_checks + 1；返回新的 checks。
func (s *PostgresStore) RecordNudgeRun(ctx context.Context, channelID string, at time.Time) (int, error) {
	if !s.available() {
		return 0, errNoDB()
	}
	var checks int
	err := s.pool.QueryRow(ctx, `
		UPDATE channels
		SET nudge_last_run = $2, nudge_checks = COALESCE(nudge_checks, 0) + 1
		WHERE id = $1::uuid
		RETURNING COALESCE(nudge_checks, 0)`,
		channelID, at).Scan(&checks)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrChannelSettingNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("record nudge run: %w", err)
	}
	return checks, nil
}

// ErrChannelSettingNotFound 表示频道不存在。
var ErrChannelSettingNotFound = errors.New("channel not found")

// ListConfigTemplates 列出配置模板（kind 为空返回全部；支持 model / channel）。
func (s *PostgresStore) ListConfigTemplates(ctx context.Context, kind string) ([]domain.ConfigTemplate, error) {
	if !s.available() {
		return nil, errNoDB()
	}
	query := `SELECT id::text, kind, name, COALESCE(provider, ''), COALESCE(model, ''), COALESCE(note, ''),
	                 COALESCE(config, '{}'::jsonb), created_at FROM config_templates`
	args := []any{}
	if kind != "" {
		query += ` WHERE kind = $1`
		args = append(args, kind)
	}
	query += ` ORDER BY kind ASC, created_at ASC, name ASC`

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list config templates: %w", err)
	}
	defer rows.Close()
	out := make([]domain.ConfigTemplate, 0)
	for rows.Next() {
		var t domain.ConfigTemplate
		var cfgRaw []byte
		if err := rows.Scan(&t.ID, &t.Kind, &t.Name, &t.Provider, &t.Model, &t.Note, &cfgRaw, &t.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan config template: %w", err)
		}
		_ = json.Unmarshal(cfgRaw, &t.Config)
		out = append(out, t)
	}
	return out, rows.Err()
}

// GetCoreConfig 读取核心配置；无记录时返回 (nil, nil)。
func (s *PostgresStore) GetCoreConfig(ctx context.Context) (*domain.CoreConfig, error) {
	if !s.available() {
		return nil, errNoDB()
	}
	var cfg domain.CoreConfig
	var bodyRaw []byte
	err := s.pool.QueryRow(ctx, `
		SELECT body, version, updated_at FROM core_config WHERE id = 1`).
		Scan(&bodyRaw, &cfg.Version, &cfg.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get core config: %w", err)
	}
	cfg.Body = map[string]any{}
	_ = json.Unmarshal(bodyRaw, &cfg.Body)
	return &cfg, nil
}

// SaveCoreConfig 保存核心配置：版本 +1（首次为 v1）并写入版本历史，返回新配置。
func (s *PostgresStore) SaveCoreConfig(ctx context.Context, body []byte, note string) (*domain.CoreConfig, error) {
	if !s.available() {
		return nil, errNoDB()
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	cfg := &domain.CoreConfig{}
	var bodyRaw []byte
	err = tx.QueryRow(ctx, `
		INSERT INTO core_config (id, body, version, updated_at)
		VALUES (1, $1::jsonb, 1, NOW())
		ON CONFLICT (id) DO UPDATE
		SET body = EXCLUDED.body, version = core_config.version + 1, updated_at = NOW()
		RETURNING body, version, updated_at`, string(body)).
		Scan(&bodyRaw, &cfg.Version, &cfg.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("upsert core config: %w", err)
	}
	cfg.Body = map[string]any{}
	_ = json.Unmarshal(bodyRaw, &cfg.Body)

	if _, err := tx.Exec(ctx, `
		INSERT INTO core_config_versions (version, body, note, created_at)
		VALUES ($1, $2::jsonb, $3, NOW())`, cfg.Version, string(body), note); err != nil {
		return nil, fmt.Errorf("insert core config version: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit core config: %w", err)
	}
	return cfg, nil
}

// ListCoreConfigVersions 按版本倒序列出历史版本。
func (s *PostgresStore) ListCoreConfigVersions(ctx context.Context, limit int) ([]domain.CoreConfigVersion, error) {
	if !s.available() {
		return nil, errNoDB()
	}
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		SELECT version, body, COALESCE(note, ''), created_at
		FROM core_config_versions ORDER BY version DESC LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("list core config versions: %w", err)
	}
	defer rows.Close()
	out := make([]domain.CoreConfigVersion, 0)
	for rows.Next() {
		var v domain.CoreConfigVersion
		var bodyRaw []byte
		if err := rows.Scan(&v.Version, &bodyRaw, &v.Note, &v.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan core config version: %w", err)
		}
		v.Body = map[string]any{}
		_ = json.Unmarshal(bodyRaw, &v.Body)
		out = append(out, v)
	}
	return out, rows.Err()
}
