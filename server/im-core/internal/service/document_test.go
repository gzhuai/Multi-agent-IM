package service

import (
	"context"
	"testing"
	"time"

	"github.com/multi-agent-im/im-core/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeDocStore struct {
	docs   map[string]*domain.ChannelDocument
	order  []string
	deleted []string
}

func newFakeDocStore() *fakeDocStore {
	return &fakeDocStore{docs: map[string]*domain.ChannelDocument{}}
}

func (f *fakeDocStore) ListChannelDocuments(_ context.Context, channelID string) ([]domain.ChannelDocument, error) {
	out := []domain.ChannelDocument{}
	for _, id := range f.order {
		if d := f.docs[id]; d != nil && d.ChannelID == channelID {
			out = append(out, *d)
		}
	}
	return out, nil
}
func (f *fakeDocStore) GetDocument(_ context.Context, id string) (*domain.ChannelDocument, error) {
	d, ok := f.docs[id]
	if !ok {
		return nil, nil
	}
	cp := *d
	return &cp, nil
}
func (f *fakeDocStore) CreateDocument(_ context.Context, doc *domain.ChannelDocument) error {
	cp := *doc
	cp.ID = "doc-" + string(rune('1'+len(f.order)))
	f.docs[cp.ID] = &cp
	f.order = append(f.order, cp.ID)
	doc.ID = cp.ID
	return nil
}
func (f *fakeDocStore) UpdateDocument(_ context.Context, doc *domain.ChannelDocument) error {
	cp := *doc
	f.docs[doc.ID] = &cp
	return nil
}
func (f *fakeDocStore) DeleteDocument(_ context.Context, id string) error {
	f.deleted = append(f.deleted, id)
	delete(f.docs, id)
	return nil
}

func TestDocumentService_CRUD(t *testing.T) {
	store := newFakeDocStore()
	svc := NewDocumentService(store)
	svc.now = func() time.Time { return time.Unix(100, 0) }

	// 校验
	_, err := svc.Create(context.Background(), "", "a.md", "x", "")
	require.Error(t, err)
	_, err = svc.Create(context.Background(), "ch1", "  ", "x", "")
	require.Error(t, err)

	doc, err := svc.Create(context.Background(), "ch1", " 方案.md ", "# 方案", "u1")
	require.NoError(t, err)
	assert.Equal(t, "方案.md", doc.Name)
	assert.Equal(t, len("# 方案"), doc.SizeBytes)
	assert.Equal(t, "u1", doc.CreatedBy)

	list, err := svc.List(context.Background(), "ch1")
	require.NoError(t, err)
	require.Len(t, list, 1)

	name := "新名称.md"
	content := "更新后的内容"
	updated, err := svc.Update(context.Background(), doc.ID, &name, &content)
	require.NoError(t, err)
	assert.Equal(t, "新名称.md", updated.Name)
	assert.Equal(t, len(content), updated.SizeBytes)

	// 部分更新只改内容
	content2 := "只改内容"
	updated, err = svc.Update(context.Background(), doc.ID, nil, &content2)
	require.NoError(t, err)
	assert.Equal(t, "新名称.md", updated.Name)
	assert.Equal(t, content2, updated.Content)

	// 空名称拒绝
	empty := "  "
	_, err = svc.Update(context.Background(), doc.ID, &empty, nil)
	require.Error(t, err)

	require.NoError(t, svc.Delete(context.Background(), doc.ID))
	assert.Equal(t, []string{doc.ID}, store.deleted)
	_, err = svc.Get(context.Background(), doc.ID)
	assert.ErrorIs(t, err, ErrDocumentNotFound)
}
