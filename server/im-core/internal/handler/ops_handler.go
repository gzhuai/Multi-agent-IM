package handler

import (
	"context"
	"net/http"
)

// OpsRestarter 重载 Adapter Host 适配器（*service.HTTPAdapterSender 实现）。
type OpsRestarter interface {
	RestartGateway(ctx context.Context) error
}

// OpsHandler 处理运维操作（当前仅重启网关）。
type OpsHandler struct {
	restarter OpsRestarter
}

func NewOpsHandler(restarter OpsRestarter) *OpsHandler {
	return &OpsHandler{restarter: restarter}
}

func (h *OpsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if h.restarter == nil {
		writeErrorJSON(w, http.StatusServiceUnavailable, "ops restarter not configured")
		return
	}
	if err := h.restarter.RestartGateway(r.Context()); err != nil {
		writeErrorJSON(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":      true,
		"message": "网关已重启（适配器已重载）",
	})
}
