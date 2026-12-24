package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/multi-agent-im/im-core/internal/service"
)

// DocumentHandler 暴露项目组文档库 REST 接口：
//
//	GET    /api/documents?channel_id=...     列出频道文档
//	POST   /api/documents                    {channel_id, name, content} 新建
//	GET    /api/documents/{id}               读取文档
//	PUT    /api/documents/{id}               {name?, content?} 更新
//	DELETE /api/documents/{id}               删除
type DocumentHandler struct {
	svc *service.DocumentService
}

func NewDocumentHandler(svc *service.DocumentService) *DocumentHandler {
	return &DocumentHandler{svc: svc}
}

func writeDocError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrInvalidArgument):
		writeErrorJSON(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, service.ErrDocumentNotFound):
		writeErrorJSON(w, http.StatusNotFound, err.Error())
	default:
		writeErrorJSON(w, http.StatusInternalServerError, err.Error())
	}
}

func (h *DocumentHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeErrorJSON(w, http.StatusServiceUnavailable, "document service not configured")
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/documents"), "/")

	if path == "" {
		switch r.Method {
		case http.MethodGet:
			channelID := strings.TrimSpace(r.URL.Query().Get("channel_id"))
			docs, err := h.svc.List(r.Context(), channelID)
			if err != nil {
				writeDocError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]interface{}{"documents": docs})
		case http.MethodPost:
			var req struct {
				ChannelID string `json:"channel_id"`
				Name      string `json:"name"`
				Content   string `json:"content"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErrorJSON(w, http.StatusBadRequest, "invalid body")
				return
			}
			creator := strings.TrimSpace(r.Header.Get("X-User-ID"))
			doc, err := h.svc.Create(r.Context(), req.ChannelID, req.Name, req.Content, creator)
			if err != nil {
				writeDocError(w, err)
				return
			}
			writeJSON(w, http.StatusCreated, doc)
		default:
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		}
		return
	}

	if strings.Contains(path, "/") {
		writeErrorJSON(w, http.StatusNotFound, "not found")
		return
	}
	id := path
	switch r.Method {
	case http.MethodGet:
		doc, err := h.svc.Get(r.Context(), id)
		if err != nil {
			writeDocError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, doc)
	case http.MethodPut, http.MethodPatch:
		var req struct {
			Name    *string `json:"name"`
			Content *string `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErrorJSON(w, http.StatusBadRequest, "invalid body")
			return
		}
		doc, err := h.svc.Update(r.Context(), id, req.Name, req.Content)
		if err != nil {
			writeDocError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, doc)
	case http.MethodDelete:
		if err := h.svc.Delete(r.Context(), id); err != nil {
			writeDocError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true})
	default:
		writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}
