package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/multi-agent-im/im-core/internal/domain"
)

func (s *PostgresStore) ListQuickPrompts(ctx context.Context) ([]domain.QuickPrompt, error) {
	if !s.available() {
		return nil, errNoDB()
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, title, content, sort, created_at, updated_at
		FROM quick_prompts ORDER BY sort ASC, created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("list quick prompts: %w", err)
	}
	defer rows.Close()
	out := []domain.QuickPrompt{}
	for rows.Next() {
		var q domain.QuickPrompt
		if err := rows.Scan(&q.ID, &q.Title, &q.Content, &q.Sort, &q.CreatedAt, &q.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan quick prompt: %w", err)
		}
		out = append(out, q)
	}
	return out, nil
}

func (s *PostgresStore) CreateQuickPrompt(ctx context.Context, q *domain.QuickPrompt) error {
	if !s.available() {
		return errNoDB()
	}
	return s.pool.QueryRow(ctx, `
		INSERT INTO quick_prompts (title, content, sort) VALUES ($1, $2, $3)
		RETURNING id::text, created_at, updated_at`,
		q.Title, q.Content, q.Sort).Scan(&q.ID, &q.CreatedAt, &q.UpdatedAt)
}

func (s *PostgresStore) DeleteQuickPrompt(ctx context.Context, id string) error {
	if !s.available() {
		return errNoDB()
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM quick_prompts WHERE id = $1::uuid`, id)
	if err != nil {
		return fmt.Errorf("delete quick prompt: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

var _ = errors.Is
