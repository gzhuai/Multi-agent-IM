package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/multi-agent-im/im-core/internal/domain"
	"github.com/multi-agent-im/im-core/internal/service"
)

// ConversationV3Handler 暴露 v3 会话设置 / 上下文 / 归档 REST 接口。
//
//	GET   /api/conversations/{id}/nudge          读取督促设置（完整 v3 设置）
//	PATCH /api/conversations/{id}/nudge          修改督促开关 / 间隔 {enabled?, interval?}
//	POST  /api/conversations/{id}/nudge          立即督促一次（不看到期）
//	POST  /api/conversations/{id}/wrapup         请求群主输出结项汇报卡
//	POST  /api/conversations/{id}/context/{op}   上下文操作：compress | archive | reset
//	GET   /api/conversations/{id}/archives       归档列表（不含正文）
//	GET   /api/archives/{id}                     单条归档（含 markdown）
type ConversationV3Handler struct {
	svc      *service.ConversationV3Service
	nudger   *service.NudgeScheduler
	wrapuper WrapUpRequester
}

// WrapUpRequester 请求群主输出结项汇报卡（*service.V3Dispatcher 实现；main 里做异步包装）。
type WrapUpRequester interface {
	DispatchWrapUp(ctx context.Context, channelID string) error
}

// NewConversationV3Handler 构造会话 v3 handler。nudger 可为 nil（此时 POST nudge 返回 503）；
// wrapuper 可选（此时 POST wrapup 返回 503）。
func NewConversationV3Handler(svc *service.ConversationV3Service, nudger *service.NudgeScheduler, wrapupers ...WrapUpRequester) *ConversationV3Handler {
	var w WrapUpRequester
	if len(wrapupers) > 0 {
		w = wrapupers[0]
	}
	return &ConversationV3Handler{svc: svc, nudger: nudger, wrapuper: w}
}

// ServeHTTP 处理 /api/conversations/ 下的路径。
func (h *ConversationV3Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/conversations"), "/")
	parts := strings.Split(path, "/")
	if len(parts) < 1 || parts[0] == "" {
		writeErrorJSON(w, http.StatusNotFound, "not found")
		return
	}
	channelID := parts[0]

	// PATCH /api/conversations/{id} —— 修改项目组设置（群主 / 群公告）
	if len(parts) == 1 {
		if r.Method != http.MethodPatch {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		h.handleUpdate(w, r, channelID)
		return
	}
	if parts[1] == "" {
		writeErrorJSON(w, http.StatusNotFound, "not found")
		return
	}

	switch parts[1] {
	case "nudge":
		h.handleNudge(w, r, channelID)

	case "wrapup":
		h.handleWrapUp(w, r, channelID)

	case "approval":
		h.handleApproval(w, r, channelID)

	case "context":
		if len(parts) != 3 || parts[2] == "" {
			writeErrorJSON(w, http.StatusNotFound, "not found")
			return
		}
		if r.Method != http.MethodPost {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		res, err := h.svc.ContextOp(r.Context(), channelID, parts[2])
		if err != nil {
			writeV3Error(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)

	case "archives":
		if r.Method != http.MethodGet {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		list, err := h.svc.ListArchives(r.Context(), channelID)
		if err != nil {
			writeV3Error(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"archives": list})

	default:
		writeErrorJSON(w, http.StatusNotFound, "not found")
	}
}

func (h *ConversationV3Handler) handleUpdate(w http.ResponseWriter, r *http.Request, channelID string) {
	var req struct {
		OwnerID      *string              `json:"owner_id"`
		Announcement *domain.Announcement `json:"announcement"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErrorJSON(w, http.StatusBadRequest, "invalid body")
		return
	}
	st, err := h.svc.UpdateSettings(r.Context(), channelID, req.OwnerID, req.Announcement)
	if err != nil {
		writeV3Error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (h *ConversationV3Handler) handleNudge(w http.ResponseWriter, r *http.Request, channelID string) {
	switch r.Method {
	case http.MethodGet:
		st, err := h.svc.GetSettings(r.Context(), channelID)
		if err != nil {
			writeV3Error(w, err)
			return
		}
		writeJSON(w, http.StatusOK, st)
	case http.MethodPatch:
		var req struct {
			Enabled  *bool `json:"enabled"`
			Interval *int  `json:"interval"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErrorJSON(w, http.StatusBadRequest, "invalid body")
			return
		}
		st, err := h.svc.SetNudge(r.Context(), channelID, req.Enabled, req.Interval)
		if err != nil {
			writeV3Error(w, err)
			return
		}
		writeJSON(w, http.StatusOK, st)
	case http.MethodPost:
		if h.nudger == nil {
			writeErrorJSON(w, http.StatusServiceUnavailable, "nudge scheduler not configured")
			return
		}
		res, err := h.nudger.NudgeNow(r.Context(), channelID)
		if err != nil {
			writeV3Error(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	default:
		writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// handleWrapUp 处理 POST /api/conversations/{id}/wrapup：请群主立即输出结项汇报卡。
func (h *ConversationV3Handler) handleWrapUp(w http.ResponseWriter, r *http.Request, channelID string) {
	if r.Method != http.MethodPost {
		writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if h.wrapuper == nil {
		writeErrorJSON(w, http.StatusServiceUnavailable, "wrapup requester not configured")
		return
	}
	if err := h.wrapuper.DispatchWrapUp(r.Context(), channelID); err != nil {
		writeV3Error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "已请求群主输出结项汇报"})
}

// ServeArchiveHTTP 处理 /api/archives/{id}（单条归档，含 markdown）。
func (h *ConversationV3Handler) ServeArchiveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/archives"), "/")
	if id == "" || strings.Contains(id, "/") {
		writeErrorJSON(w, http.StatusNotFound, "not found")
		return
	}
	arc, err := h.svc.GetArchive(r.Context(), id)
	if err != nil {
		writeV3Error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, arc)
}

func (h *ConversationV3Handler) handleApproval(w http.ResponseWriter, r *http.Request, channelID string) {
	switch r.Method {
	case http.MethodGet:
		st, err := h.svc.GetSettings(r.Context(), channelID)
		if err != nil {
			writeV3Error(w, err)
			return
		}
		writeJSON(w, http.StatusOK, st)
	case http.MethodPatch:
		var req struct {
			Mode string `json:"mode"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErrorJSON(w, http.StatusBadRequest, "invalid body")
			return
		}
		st, err := h.svc.SetApprovalMode(r.Context(), channelID, req.Mode)
		if err != nil {
			writeV3Error(w, err)
			return
		}
		writeJSON(w, http.StatusOK, st)
	default:
		writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}
