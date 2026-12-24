package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/multi-agent-im/im-core/internal/service"
)

// ApprovalResolver 把审批决定转发给 Adapter Host（*service.HTTPAdapterSender 实现）。
type ApprovalResolver interface {
	ResolveApproval(ctx context.Context, approvalID string, approved bool, comment, actor string) error
	ListApprovals(ctx context.Context) ([]service.ApprovalInfo, error)
}

// ApprovalHandler 处理前端的审批回传：POST /api/approvals/{approval_id}
//
//	{"approved": true, "comment": "可以"}
//
// 对应 Adapter Host 的 POST /approvals/{id}；审批不存在 / 已超时 → 404。
type ApprovalHandler struct {
	resolver ApprovalResolver
}

func NewApprovalHandler(resolver ApprovalResolver) *ApprovalHandler {
	return &ApprovalHandler{resolver: resolver}
}

type approvalRequest struct {
	Approved *bool  `json:"approved"`
	Comment  string `json:"comment"`
}

func (h *ApprovalHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/approvals"), "/")
	if path == "" {
		if r.Method == http.MethodGet {
			h.List(w, r)
			return
		}
		writeErrorJSON(w, http.StatusNotFound, "approval not found")
		return
	}
	if r.Method != http.MethodPost {
		writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	approvalID := strings.TrimSpace(path)
	if approvalID == "" || strings.Contains(approvalID, "/") {
		writeErrorJSON(w, http.StatusNotFound, "approval not found")
		return
	}

	var req approvalRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErrorJSON(w, http.StatusBadRequest, "invalid body")
		return
	}
	if req.Approved == nil {
		writeErrorJSON(w, http.StatusBadRequest, "approved (boolean) is required")
		return
	}

	if h.resolver == nil {
		writeErrorJSON(w, http.StatusServiceUnavailable, "approval resolver not configured")
		return
	}
	actor := strings.TrimSpace(r.Header.Get("X-User-ID"))
	err := h.resolver.ResolveApproval(r.Context(), approvalID, *req.Approved, req.Comment, actor)
	if err != nil {
		if errors.Is(err, service.ErrApprovalNotFound) {
			writeErrorJSON(w, http.StatusNotFound, err.Error())
			return
		}
		writeErrorJSON(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":          true,
		"approval_id": approvalID,
		"approved":    *req.Approved,
	})
}

// List 处理 GET /api/approvals?channel_id=...：返回当前挂起的审批（前端刷新后恢复卡片）。
func (h *ApprovalHandler) List(w http.ResponseWriter, r *http.Request) {
	if h.resolver == nil {
		writeErrorJSON(w, http.StatusServiceUnavailable, "approval resolver not configured")
		return
	}
	items, err := h.resolver.ListApprovals(r.Context())
	if err != nil {
		writeErrorJSON(w, http.StatusBadGateway, err.Error())
		return
	}
	if items == nil {
		items = []service.ApprovalInfo{}
	}
	if channelID := strings.TrimSpace(r.URL.Query().Get("channel_id")); channelID != "" {
		filtered := make([]service.ApprovalInfo, 0, len(items))
		for _, it := range items {
			if it.ChannelID == channelID {
				filtered = append(filtered, it)
			}
		}
		items = filtered
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"approvals": items})
}
