package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/multi-agent-im/im-core/internal/domain"
)

// ── 项目组文档库（v3.1）：documents 表 ───────────────────────────────────────

// ListChannelDocuments 列出某频道的文档（含内容，按更新时间倒序）。
func (s *PostgresStore) ListChannelDocuments(ctx context.Context, channelID string) ([]domain.ChannelDocument, error) {
	if !s.available() {
		return nil, errNoDB()
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, channel_id::text, name, content, size_bytes,
		       COALESCE(created_by::text, ''), created_at, updated_at
		FROM documents WHERE channel_id = $1::uuid
		ORDER BY updated_at DESC, created_at DESC`, channelID)
	if err != nil {
		return nil, fmt.Errorf("list channel documents: %w", err)
	}
	defer rows.Close()
	out := []domain.ChannelDocument{}
	for rows.Next() {
		var d domain.ChannelDocument
		if err := rows.Scan(&d.ID, &d.ChannelID, &d.Name, &d.Content, &d.SizeBytes,
			&d.CreatedBy, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan document: %w", err)
		}
		out = append(out, d)
	}
	return out, nil
}

// GetDocument 读取单份文档；不存在返回 (nil, nil)。
func (s *PostgresStore) GetDocument(ctx context.Context, id string) (*domain.ChannelDocument, error) {
	if !s.available() {
		return nil, errNoDB()
	}
	var d domain.ChannelDocument
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, channel_id::text, name, content, size_bytes,
		       COALESCE(created_by::text, ''), created_at, updated_at
		FROM documents WHERE id = $1::uuid`, id).Scan(
		&d.ID, &d.ChannelID, &d.Name, &d.Content, &d.SizeBytes,
		&d.CreatedBy, &d.CreatedAt, &d.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get document: %w", err)
	}
	return &d, nil
}

// CreateDocument 新建文档（ID / 时间由 DB 生成）。
func (s *PostgresStore) CreateDocument(ctx context.Context, doc *domain.ChannelDocument) error {
	if !s.available() {
		return errNoDB()
	}
	return s.pool.QueryRow(ctx, `
		INSERT INTO documents (channel_id, name, content, size_bytes, created_by)
		VALUES ($1::uuid, $2, $3, $4, NULLIF($5, '')::uuid)
		RETURNING id::text, created_at, updated_at`,
		doc.ChannelID, doc.Name, doc.Content, doc.SizeBytes, doc.CreatedBy,
	).Scan(&doc.ID, &doc.CreatedAt, &doc.UpdatedAt)
}

// UpdateDocument 全量更新文档（name/content/size/updated_at）。
func (s *PostgresStore) UpdateDocument(ctx context.Context, doc *domain.ChannelDocument) error {
	if !s.available() {
		return errNoDB()
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE documents SET name = $2, content = $3, size_bytes = $4, updated_at = $5
		WHERE id = $1::uuid`,
		doc.ID, doc.Name, doc.Content, doc.SizeBytes, doc.UpdatedAt)
	if err != nil {
		return fmt.Errorf("update document: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

// DeleteDocument 删除文档。
func (s *PostgresStore) DeleteDocument(ctx context.Context, id string) error {
	if !s.available() {
		return errNoDB()
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM documents WHERE id = $1::uuid`, id)
	if err != nil {
		return fmt.Errorf("delete document: %w", err)
	}
	return nil
}
