package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/multi-agent-im/im-core/internal/domain"
)

// ── 评审工作流（v3.1）：document_versions / review_workflows / document_reviews ──

func (s *PostgresStore) NextDocumentVersion(ctx context.Context, documentID string) (int, error) {
	if !s.available() {
		return 0, errNoDB()
	}
	var v int
	if err := s.pool.QueryRow(ctx,
		`SELECT COALESCE(MAX(version), 0) + 1 FROM document_versions WHERE document_id = $1::uuid`,
		documentID).Scan(&v); err != nil {
		return 0, fmt.Errorf("next document version: %w", err)
	}
	return v, nil
}

func (s *PostgresStore) CreateDocumentVersion(ctx context.Context, v *domain.DocumentVersion) error {
	if !s.available() {
		return errNoDB()
	}
	return s.pool.QueryRow(ctx, `
		INSERT INTO document_versions (document_id, version, content, size_bytes, created_by, note)
		VALUES ($1::uuid, $2, $3, $4, NULLIF($5, '')::uuid, $6)
		RETURNING id::text, created_at`,
		v.DocumentID, v.Version, v.Content, v.SizeBytes, v.CreatedBy, v.Note,
	).Scan(&v.ID, &v.CreatedAt)
}

func (s *PostgresStore) CreateReviewWorkflow(ctx context.Context, wf *domain.ReviewWorkflow) error {
	if !s.available() {
		return errNoDB()
	}
	return s.pool.QueryRow(ctx, `
		INSERT INTO review_workflows (
			channel_id, document_id, document_name, author_id, reviewer_id,
			status, round, max_rounds, current_version, created_by
		) VALUES (
			$1::uuid, $2::uuid, $3, $4::uuid, $5::uuid, $6, $7, $8, $9, NULLIF($10, '')::uuid
		)
		RETURNING id::text, created_at, updated_at`,
		wf.ChannelID, wf.DocumentID, wf.DocumentName, wf.AuthorID, wf.ReviewerID,
		wf.Status, wf.Round, wf.MaxRounds, wf.CurrentVersion, wf.CreatedBy,
	).Scan(&wf.ID, &wf.CreatedAt, &wf.UpdatedAt)
}

func scanReviewWorkflow(row pgx.Row) (*domain.ReviewWorkflow, error) {
	var wf domain.ReviewWorkflow
	err := row.Scan(&wf.ID, &wf.ChannelID, &wf.DocumentID, &wf.DocumentName,
		&wf.AuthorID, &wf.ReviewerID, &wf.Status, &wf.Round, &wf.MaxRounds,
		&wf.CurrentVersion, &wf.CreatedBy, &wf.CreatedAt, &wf.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &wf, nil
}

const reviewWorkflowSelect = `
	SELECT id::text, channel_id::text, document_id::text, document_name,
	       author_id::text, reviewer_id::text, status, round, max_rounds,
	       current_version, COALESCE(created_by::text, ''), created_at, updated_at
	FROM review_workflows`

func (s *PostgresStore) GetReviewWorkflow(ctx context.Context, id string) (*domain.ReviewWorkflow, error) {
	if !s.available() {
		return nil, errNoDB()
	}
	wf, err := scanReviewWorkflow(s.pool.QueryRow(ctx, reviewWorkflowSelect+` WHERE id = $1::uuid`, id))
	if err != nil {
		return nil, fmt.Errorf("get review workflow: %w", err)
	}
	return wf, nil
}

func (s *PostgresStore) FindActiveReviewWorkflow(ctx context.Context, channelID string) (*domain.ReviewWorkflow, error) {
	if !s.available() {
		return nil, errNoDB()
	}
	wf, err := scanReviewWorkflow(s.pool.QueryRow(ctx,
		reviewWorkflowSelect+` WHERE channel_id = $1::uuid AND status IN ('reviewing','revising') ORDER BY created_at DESC LIMIT 1`,
		channelID))
	if err != nil {
		return nil, fmt.Errorf("find active review workflow: %w", err)
	}
	return wf, nil
}

func (s *PostgresStore) ListReviewWorkflows(ctx context.Context, channelID string) ([]domain.ReviewWorkflow, error) {
	if !s.available() {
		return nil, errNoDB()
	}
	rows, err := s.pool.Query(ctx,
		reviewWorkflowSelect+` WHERE channel_id = $1::uuid ORDER BY created_at DESC LIMIT 50`, channelID)
	if err != nil {
		return nil, fmt.Errorf("list review workflows: %w", err)
	}
	defer rows.Close()
	out := []domain.ReviewWorkflow{}
	for rows.Next() {
		var wf domain.ReviewWorkflow
		if err := rows.Scan(&wf.ID, &wf.ChannelID, &wf.DocumentID, &wf.DocumentName,
			&wf.AuthorID, &wf.ReviewerID, &wf.Status, &wf.Round, &wf.MaxRounds,
			&wf.CurrentVersion, &wf.CreatedBy, &wf.CreatedAt, &wf.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan review workflow: %w", err)
		}
		out = append(out, wf)
	}
	return out, nil
}

func (s *PostgresStore) UpdateReviewWorkflow(ctx context.Context, wf *domain.ReviewWorkflow) error {
	if !s.available() {
		return errNoDB()
	}
	wf.UpdatedAt = time.Now()
	tag, err := s.pool.Exec(ctx, `
		UPDATE review_workflows SET status = $2, round = $3, current_version = $4, updated_at = $5
		WHERE id = $1::uuid`,
		wf.ID, wf.Status, wf.Round, wf.CurrentVersion, wf.UpdatedAt)
	if err != nil {
		return fmt.Errorf("update review workflow: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

func (s *PostgresStore) CreateDocumentReview(ctx context.Context, rv *domain.DocumentReview) error {
	if !s.available() {
		return errNoDB()
	}
	if rv.MustFix == nil {
		rv.MustFix = []string{}
	}
	return s.pool.QueryRow(ctx, `
		INSERT INTO document_reviews (workflow_id, document_id, version, reviewer_id, verdict, must_fix, body)
		VALUES ($1::uuid, $2::uuid, $3, $4::uuid, $5, $6::jsonb, $7)
		RETURNING id::text, created_at`,
		rv.WorkflowID, rv.DocumentID, rv.Version, rv.ReviewerID, rv.Verdict, marshalJSONB(rv.MustFix), rv.Body,
	).Scan(&rv.ID, &rv.CreatedAt)
}

func (s *PostgresStore) ListDocumentReviews(ctx context.Context, workflowID string) ([]domain.DocumentReview, error) {
	if !s.available() {
		return nil, errNoDB()
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, workflow_id::text, document_id::text, version, reviewer_id::text,
		       verdict, must_fix, body, created_at
		FROM document_reviews WHERE workflow_id = $1::uuid ORDER BY created_at ASC`, workflowID)
	if err != nil {
		return nil, fmt.Errorf("list document reviews: %w", err)
	}
	defer rows.Close()
	out := []domain.DocumentReview{}
	for rows.Next() {
		var rv domain.DocumentReview
		var mustRaw []byte
		if err := rows.Scan(&rv.ID, &rv.WorkflowID, &rv.DocumentID, &rv.Version, &rv.ReviewerID,
			&rv.Verdict, &mustRaw, &rv.Body, &rv.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan document review: %w", err)
		}
		rv.MustFix = []string{}
		if len(mustRaw) > 0 {
			_ = json.Unmarshal(mustRaw, &rv.MustFix)
		}
		if rv.MustFix == nil {
			rv.MustFix = []string{}
		}
		rv.Body = strings.TrimSpace(rv.Body)
		out = append(out, rv)
	}
	return out, nil
}
