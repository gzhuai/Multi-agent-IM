package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/multi-agent-im/im-core/internal/service"
)

type QuickPromptHandler struct{ svc *service.QuickPromptService }

func NewQuickPromptHandler(svc *service.QuickPromptService) *QuickPromptHandler {
	return &QuickPromptHandler{svc: svc}
}

func (h *QuickPromptHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeErrorJSON(w, http.StatusServiceUnavailable, "quick prompt service not configured")
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/quick-prompts"), "/")
	if path == "" {
		switch r.Method {
		case http.MethodGet:
			list, err := h.svc.List(r.Context())
			if err != nil {
				writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]interface{}{"prompts": list})
		case http.MethodPost:
			var req struct {
				Title   string `json:"title"`
				Content string `json:"content"`
				Sort    int    `json:"sort"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeErrorJSON(w, http.StatusBadRequest, "invalid body")
				return
			}
			q, err := h.svc.Create(r.Context(), req.Title, req.Content, req.Sort)
			if err != nil {
				if errors.Is(err, service.ErrInvalidArgument) {
					writeErrorJSON(w, http.StatusBadRequest, err.Error())
				} else {
					writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				}
				return
			}
			writeJSON(w, http.StatusCreated, q)
		default:
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		}
		return
	}
	if strings.Contains(path, "/") {
		writeErrorJSON(w, http.StatusNotFound, "not found")
		return
	}
	if r.Method != http.MethodDelete {
		writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if err := h.svc.Delete(r.Context(), path); err != nil {
		if errors.Is(err, service.ErrInvalidArgument) {
			writeErrorJSON(w, http.StatusBadRequest, err.Error())
		} else {
			writeErrorJSON(w, http.StatusNotFound, "quick prompt not found")
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true})
}
