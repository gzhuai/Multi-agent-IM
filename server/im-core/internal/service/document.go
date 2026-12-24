package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/multi-agent-im/im-core/internal/domain"
)

// ErrDocumentNotFound 表示文档不存在。
var ErrDocumentNotFound = errors.New("document not found")

// DocumentStore 是文档库持久化接口（*repository.PostgresStore 实现）。
type DocumentStore interface {
	ListChannelDocuments(ctx context.Context, channelID string) ([]domain.ChannelDocument, error)
	GetDocument(ctx context.Context, id string) (*domain.ChannelDocument, error)
	CreateDocument(ctx context.Context, doc *domain.ChannelDocument) error
	UpdateDocument(ctx context.Context, doc *domain.ChannelDocument) error
	DeleteDocument(ctx context.Context, id string) error
}

// DocumentService 提供项目组文档库的增删改查。
type DocumentService struct {
	store DocumentStore
	now   func() time.Time
}

func NewDocumentService(store DocumentStore) *DocumentService {
	return &DocumentService{store: store, now: time.Now}
}

func (s *DocumentService) List(ctx context.Context, channelID string) ([]domain.ChannelDocument, error) {
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return nil, fmt.Errorf("%w: channel_id is required", ErrInvalidArgument)
	}
	docs, err := s.store.ListChannelDocuments(ctx, channelID)
	if docs == nil {
		docs = []domain.ChannelDocument{}
	}
	return docs, err
}

func (s *DocumentService) Get(ctx context.Context, id string) (*domain.ChannelDocument, error) {
	doc, err := s.store.GetDocument(ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, ErrDocumentNotFound
	}
	return doc, nil
}

func (s *DocumentService) Create(ctx context.Context, channelID, name, content, createdBy string) (*domain.ChannelDocument, error) {
	channelID = strings.TrimSpace(channelID)
	name = strings.TrimSpace(name)
	if channelID == "" {
		return nil, fmt.Errorf("%w: channel_id is required", ErrInvalidArgument)
	}
	if name == "" {
		return nil, fmt.Errorf("%w: name is required", ErrInvalidArgument)
	}
	if len([]rune(name)) > 300 {
		return nil, fmt.Errorf("%w: name too long", ErrInvalidArgument)
	}
	now := s.now()
	doc := &domain.ChannelDocument{
		ChannelID: channelID,
		Name:      name,
		Content:   content,
		SizeBytes: len(content),
		CreatedBy: strings.TrimSpace(createdBy),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.store.CreateDocument(ctx, doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func (s *DocumentService) Update(ctx context.Context, id string, name *string, content *string) (*domain.ChannelDocument, error) {
	doc, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if name != nil {
		trimmed := strings.TrimSpace(*name)
		if trimmed == "" {
			return nil, fmt.Errorf("%w: name cannot be empty", ErrInvalidArgument)
		}
		if len([]rune(trimmed)) > 300 {
			return nil, fmt.Errorf("%w: name too long", ErrInvalidArgument)
		}
		doc.Name = trimmed
	}
	if content != nil {
		doc.Content = *content
		doc.SizeBytes = len(*content)
	}
	doc.UpdatedAt = s.now()
	if err := s.store.UpdateDocument(ctx, doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func (s *DocumentService) Delete(ctx context.Context, id string) error {
	if _, err := s.Get(ctx, id); err != nil {
		return err
	}
	return s.store.DeleteDocument(ctx, strings.TrimSpace(id))
}
