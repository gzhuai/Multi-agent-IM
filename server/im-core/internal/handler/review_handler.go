package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/multi-agent-im/im-core/internal/service"
)

// ReviewHandler 暴露评审工作流 REST 接口：
//
//	POST /api/reviews               启动方案评审（{channel_id, document_id, author_id, reviewer_id, max_rounds?}）
//	GET  /api/reviews?channel_id=   列出频道评审工作流
//	GET  /api/reviews/{id}          单个工作流详情（含评审记录）
type ReviewHandler struct {
	svc *service.ReviewWorkflowService
}

func NewReviewHandler(svc *service.ReviewWorkflowService) *ReviewHandler {
	return &ReviewHandler{svc: svc}
}

func writeReviewError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrInvalidArgument):
		writeErrorJSON(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, service.ErrDocumentNotFound), errors.Is(err, service.ErrReviewWorkflowNotFound), errors.Is(err, service.ErrEmployeeNotFound):
		writeErrorJSON(w, http.StatusNotFound, err.Error())
	case strings.Contains(err.Error(), "send reviewer task"):
		writeErrorJSON(w, http.StatusBadGateway, err.Error())
	default:
		writeErrorJSON(w, http.StatusInternalServerError, err.Error())
	}
}

func (h *ReviewHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeErrorJSON(w, http.StatusServiceUnavailable, "review service not configured")
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/reviews"), "/")

	if path == "" {
		switch r.Method {
		case http.MethodGet:
			channelID := strings.TrimSpace(r.URL.Query().Get("channel_id"))
			list, err := h.svc.List(r.Context(), channelID)
			if err != nil {
				writeReviewError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]interface{}{"workflows": list})
		case http.MethodPost:
			var req service.StartReviewRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErrorJSON(w, http.StatusBadRequest, "invalid body")
				return
			}
			if strings.TrimSpace(req.CreatedBy) == "" {
				req.CreatedBy = strings.TrimSpace(r.Header.Get("X-User-ID"))
			}
			wf, err := h.svc.StartReview(r.Context(), req)
			if err != nil {
				writeReviewError(w, err)
				return
			}
			writeJSON(w, http.StatusCreated, wf)
		default:
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		}
		return
	}

	if strings.Contains(path, "/") {
		writeErrorJSON(w, http.StatusNotFound, "not found")
		return
	}
	if r.Method != http.MethodGet {
		writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	wf, err := h.svc.Get(r.Context(), path)
	if err != nil {
		writeReviewError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, wf)
}
