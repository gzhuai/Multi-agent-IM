package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/multi-agent-im/im-core/internal/domain"
)

type QuickPromptStore interface {
	ListQuickPrompts(ctx context.Context) ([]domain.QuickPrompt, error)
	CreateQuickPrompt(ctx context.Context, q *domain.QuickPrompt) error
	DeleteQuickPrompt(ctx context.Context, id string) error
}

type QuickPromptService struct{ store QuickPromptStore }

func NewQuickPromptService(store QuickPromptStore) *QuickPromptService {
	return &QuickPromptService{store: store}
}

func (s *QuickPromptService) List(ctx context.Context) ([]domain.QuickPrompt, error) {
	list, err := s.store.ListQuickPrompts(ctx)
	if list == nil {
		list = []domain.QuickPrompt{}
	}
	return list, err
}

func (s *QuickPromptService) Create(ctx context.Context, title, content string, sort int) (*domain.QuickPrompt, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, fmt.Errorf("%w: title is required", ErrInvalidArgument)
	}
	if len([]rune(title)) > 160 {
		return nil, fmt.Errorf("%w: title too long", ErrInvalidArgument)
	}
	q := &domain.QuickPrompt{Title: title, Content: content, Sort: sort}
	if err := s.store.CreateQuickPrompt(ctx, q); err != nil {
		return nil, err
	}
	return q, nil
}

func (s *QuickPromptService) Delete(ctx context.Context, id string) error {
	return s.store.DeleteQuickPrompt(ctx, strings.TrimSpace(id))
}
