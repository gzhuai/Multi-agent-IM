package handler

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/multi-agent-im/im-core/internal/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeApprovalResolver struct {
	gotID       string
	gotApproved bool
	gotComment  string
	gotActor    string
	err         error
	calls       int
}

func (f *fakeApprovalResolver) ResolveApproval(_ context.Context, id string, approved bool, comment, actor string) error {
	f.calls++
	f.gotID = id
	f.gotApproved = approved
	f.gotComment = comment
	f.gotActor = actor
	return f.err
}

func TestApprovalHandler_ResolveApprove(t *testing.T) {
	r := &fakeApprovalResolver{}
	h := NewApprovalHandler(r)

	req := httptest.NewRequest(http.MethodPost, "/api/approvals/ap-123", bytes.NewBufferString(`{"approved":true,"comment":"可以"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-User-ID", "user-1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	m := decodeJSON(t, rec)
	assert.Equal(t, true, m["ok"])
	assert.Equal(t, "ap-123", m["approval_id"])
	assert.Equal(t, true, m["approved"])
	assert.Equal(t, "ap-123", r.gotID)
	assert.Equal(t, true, r.gotApproved)
	assert.Equal(t, "可以", r.gotComment)
	assert.Equal(t, "user-1", r.gotActor)
}

func TestApprovalHandler_ResolveDeny(t *testing.T) {
	r := &fakeApprovalResolver{}
	h := NewApprovalHandler(r)

	rec := doReq(t, h, http.MethodPost, "/api/approvals/ap-9", `{"approved":false}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.False(t, r.gotApproved)
}

func TestApprovalHandler_ValidationAndErrors(t *testing.T) {
	r := &fakeApprovalResolver{}
	h := NewApprovalHandler(r)

	// 非 POST
	assert.Equal(t, http.StatusMethodNotAllowed, doReq(t, h, http.MethodGet, "/api/approvals/ap-1", "").Code)

	// 缺 id
	assert.Equal(t, http.StatusNotFound, doReq(t, h, http.MethodPost, "/api/approvals/", `{"approved":true}`).Code)

	// 非法 JSON
	assert.Equal(t, http.StatusBadRequest, doReq(t, h, http.MethodPost, "/api/approvals/ap-1", `{bad`).Code)

	// 缺 approved 字段
	assert.Equal(t, http.StatusBadRequest, doReq(t, h, http.MethodPost, "/api/approvals/ap-1", `{"comment":"x"}`).Code)

	// 审批不存在 → 404
	r.err = service.ErrApprovalNotFound
	assert.Equal(t, http.StatusNotFound, doReq(t, h, http.MethodPost, "/api/approvals/ap-1", `{"approved":true}`).Code)

	// 其他错误 → 502
	r.err = assert.AnError
	rec := doReq(t, h, http.MethodPost, "/api/approvals/ap-1", `{"approved":true}`)
	assert.Equal(t, http.StatusBadGateway, rec.Code)
}

func TestApprovalHandler_NilResolver(t *testing.T) {
	h := NewApprovalHandler(nil)
	rec := doReq(t, h, http.MethodPost, "/api/approvals/ap-1", `{"approved":true}`)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
}
