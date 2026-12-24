package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/multi-agent-im/im-core/internal/domain"
	"github.com/multi-agent-im/im-core/internal/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type hDocStore struct {
	docs map[string]*domain.ChannelDocument
}

func newHDocStore() *hDocStore { return &hDocStore{docs: map[string]*domain.ChannelDocument{}} }

func (f *hDocStore) ListChannelDocuments(_ context.Context, channelID string) ([]domain.ChannelDocument, error) {
	out := []domain.ChannelDocument{}
	for _, d := range f.docs {
		if d.ChannelID == channelID {
			out = append(out, *d)
		}
	}
	return out, nil
}
func (f *hDocStore) GetDocument(_ context.Context, id string) (*domain.ChannelDocument, error) {
	d, ok := f.docs[id]
	if !ok {
		return nil, nil
	}
	cp := *d
	return &cp, nil
}
func (f *hDocStore) CreateDocument(_ context.Context, doc *domain.ChannelDocument) error {
	cp := *doc
	cp.ID = "doc-1"
	cp.CreatedAt = time.Unix(100, 0)
	cp.UpdatedAt = time.Unix(100, 0)
	f.docs[cp.ID] = &cp
	doc.ID = cp.ID
	return nil
}
func (f *hDocStore) UpdateDocument(_ context.Context, doc *domain.ChannelDocument) error {
	cp := *doc
	f.docs[doc.ID] = &cp
	return nil
}
func (f *hDocStore) DeleteDocument(_ context.Context, id string) error {
	delete(f.docs, id)
	return nil
}

func newDocHandlerForTest() (*DocumentHandler, *hDocStore) {
	store := newHDocStore()
	return NewDocumentHandler(service.NewDocumentService(store)), store
}

func TestDocumentHandler_CRUDFlow(t *testing.T) {
	h, _ := newDocHandlerForTest()

	// 创建
	rec := doReq(t, h, http.MethodPost, "/api/documents", `{"channel_id":"ch1","name":"PRD.md","content":"# PRD"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var doc domain.ChannelDocument
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &doc))
	assert.Equal(t, "PRD.md", doc.Name)
	assert.Equal(t, "doc-1", doc.ID)

	// 列表
	rec = doReq(t, h, http.MethodGet, "/api/documents?channel_id=ch1", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var listResp struct {
		Documents []domain.ChannelDocument `json:"documents"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &listResp))
	require.Len(t, listResp.Documents, 1)

	// 读取
	rec = doReq(t, h, http.MethodGet, "/api/documents/doc-1", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "# PRD")

	// 更新
	rec = doReq(t, h, http.MethodPut, "/api/documents/doc-1", `{"name":"PRD-v2.md","content":"# PRD v2"}`)
	require.Equal(t, http.StatusOK, rec.Code)
	var updated domain.ChannelDocument
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &updated))
	assert.Equal(t, "PRD-v2.md", updated.Name)

	// 删除
	rec = doReq(t, h, http.MethodDelete, "/api/documents/doc-1", "")
	require.Equal(t, http.StatusOK, rec.Code)
	rec = doReq(t, h, http.MethodGet, "/api/documents/doc-1", "")
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestDocumentHandler_Errors(t *testing.T) {
	h, _ := newDocHandlerForTest()
	// 缺 channel_id
	assert.Equal(t, http.StatusBadRequest, doReq(t, h, http.MethodGet, "/api/documents", "").Code)
	// 非法 JSON / 缺 name
	assert.Equal(t, http.StatusBadRequest, doReq(t, h, http.MethodPost, "/api/documents", "{bad").Code)
	assert.Equal(t, http.StatusBadRequest, doReq(t, h, http.MethodPost, "/api/documents", `{"channel_id":"ch1"}`).Code)
	// 方法不支持
	assert.Equal(t, http.StatusMethodNotAllowed, doReq(t, h, http.MethodDelete, "/api/documents", "").Code)
	// 404
	assert.Equal(t, http.StatusNotFound, doReq(t, h, http.MethodGet, "/api/documents/nope", "").Code)
	assert.Equal(t, http.StatusNotFound, doReq(t, h, http.MethodGet, "/api/documents/a/b", "").Code)
	// nil service → 503
	assert.Equal(t, http.StatusServiceUnavailable, doReq(t, NewDocumentHandler(nil), http.MethodGet, "/api/documents?channel_id=ch1", "").Code)
}
