package handler

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/multi-agent-im/im-core/internal/service"
)

// ConfigHandler 暴露 v3 配置接口：
//
//	GET /api/templates?kind=model|channel   配置模板库
//	GET /api/core-config                    当前核心配置（含版本号）
//	PUT /api/core-config                    保存核心配置 {body: {...}, note?: "..."}（版本 +1）
//	GET /api/core-config/versions?limit=20  版本历史
type ConfigHandler struct {
	svc *service.ConfigService
}

// NewConfigHandler 构造配置 handler。
func NewConfigHandler(svc *service.ConfigService) *ConfigHandler {
	return &ConfigHandler{svc: svc}
}

// ServeTemplates 处理 GET /api/templates
func (h *ConfigHandler) ServeTemplates(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	kind := r.URL.Query().Get("kind")
	list, err := h.svc.ListTemplates(r.Context(), kind)
	if err != nil {
		writeV3Error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"templates": list})
}

// ServeCoreConfig 处理 /api/core-config 与 /api/core-config/versions
func (h *ConfigHandler) ServeCoreConfig(w http.ResponseWriter, r *http.Request) {
	sub := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/core-config"), "/")

	if sub == "versions" {
		if r.Method != http.MethodGet {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		limit := 20
		if l := r.URL.Query().Get("limit"); l != "" {
			if n, err := strconv.Atoi(l); err == nil && n > 0 {
				limit = n
			}
		}
		versions, err := h.svc.ListCoreConfigVersions(r.Context(), limit)
		if err != nil {
			writeV3Error(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"versions": versions})
		return
	}
	if sub != "" {
		writeErrorJSON(w, http.StatusNotFound, "not found")
		return
	}

	switch r.Method {
	case http.MethodGet:
		cfg, err := h.svc.GetCoreConfig(r.Context())
		if err != nil {
			writeV3Error(w, err)
			return
		}
		writeJSON(w, http.StatusOK, cfg)

	case http.MethodPut, http.MethodPost:
		var req struct {
			Body json.RawMessage `json:"body"`
			Note string          `json:"note"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErrorJSON(w, http.StatusBadRequest, "invalid body")
			return
		}
		if len(req.Body) == 0 {
			writeErrorJSON(w, http.StatusBadRequest, "body is required (JSON object)")
			return
		}
		cfg, err := h.svc.SaveCoreConfig(r.Context(), req.Body, req.Note)
		if err != nil {
			writeV3Error(w, err)
			return
		}
		writeJSON(w, http.StatusOK, cfg)

	default:
		writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}
