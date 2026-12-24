package handler

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
)

type fakeOpsRestarter struct {
	calls int
	err   error
}

func (f *fakeOpsRestarter) RestartGateway(_ context.Context) error {
	f.calls++
	return f.err
}

func TestOpsHandler_RestartGateway(t *testing.T) {
	r := &fakeOpsRestarter{}
	h := NewOpsHandler(r)

	rec := doReq(t, h, http.MethodPost, "/api/ops/restart-gateway", "{}")
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	m := decodeJSON(t, rec)
	assert.Equal(t, true, m["ok"])
	assert.Equal(t, 1, r.calls)

	// 非 POST → 405
	assert.Equal(t, http.StatusMethodNotAllowed, doReq(t, h, http.MethodGet, "/api/ops/restart-gateway", "").Code)

	// 下游错误 → 502
	r.err = assert.AnError
	assert.Equal(t, http.StatusBadGateway, doReq(t, h, http.MethodPost, "/api/ops/restart-gateway", "{}").Code)

	// 未配置 → 503
	assert.Equal(t, http.StatusServiceUnavailable, doReq(t, NewOpsHandler(nil), http.MethodPost, "/api/ops/restart-gateway", "{}").Code)
}
