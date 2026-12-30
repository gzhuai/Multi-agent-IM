package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/multi-agent-im/im-core/internal/service"
)

// EmployeeHandler 暴露 v3 员工 / 安置 REST 接口（/api/employees...）。
//
//	GET    /api/employees                 员工名录
//	POST   /api/employees                 创建员工并登记安置（可带 channel_id 自动拉群）
//	GET    /api/employees/{id}            身份名片
//	PATCH  /api/employees/{id}            局部更新
//	DELETE /api/employees/{id}            下线
//	POST   /api/employees/{id}/redeploy   重新安置
type EmployeeHandler struct {
	svc *service.EmployeeService
}

// NewEmployeeHandler 构造员工 handler。
func NewEmployeeHandler(svc *service.EmployeeService) *EmployeeHandler {
	return &EmployeeHandler{svc: svc}
}

func writeErrorJSON(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// writeV3Error 把服务层错误映射为 HTTP 状态码。
func writeV3Error(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrInvalidArgument), errors.Is(err, service.ErrUnsupportedOp):
		writeErrorJSON(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, service.ErrEmployeeNotFound), errors.Is(err, service.ErrChannelNotFound), errors.Is(err, service.ErrArchiveNotFound),
		errors.Is(err, service.ErrWorkspaceNotFound), errors.Is(err, service.ErrWorkspaceFileNotFound):
		writeErrorJSON(w, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrAdapterUnavailable):
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error(), "unavailable": "true"})
	case errors.Is(err, service.ErrEmployeeBusy):
		writeErrorJSON(w, http.StatusConflict, err.Error())
	default:
		writeErrorJSON(w, http.StatusInternalServerError, err.Error())
	}
}

// ServeHTTP 处理 /api/employees 与 /api/employees/ 下的所有路径。
func (h *EmployeeHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/employees"), "/")

	if path == "" {
		switch r.Method {
		case http.MethodGet:
			h.List(w, r)
		case http.MethodPost:
			h.Create(w, r)
		default:
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		}
		return
	}

	parts := strings.Split(path, "/")
	id := parts[0]

	if len(parts) == 2 && parts[1] == "redeploy" {
		if r.Method != http.MethodPost {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		h.Redeploy(w, r, id)
		return
	}
	if len(parts) > 1 {
		writeErrorJSON(w, http.StatusNotFound, "not found")
		return
	}

	switch r.Method {
	case http.MethodGet:
		h.Get(w, r, id)
	case http.MethodPatch, http.MethodPut:
		h.Update(w, r, id)
	case http.MethodDelete:
		h.Delete(w, r, id)
	default:
		writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// List handles GET /api/employees
func (h *EmployeeHandler) List(w http.ResponseWriter, r *http.Request) {
	employees, err := h.svc.List(r.Context())
	if err != nil {
		writeV3Error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"employees": employees})
}

// Create handles POST /api/employees
func (h *EmployeeHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req service.CreateEmployeeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErrorJSON(w, http.StatusBadRequest, "invalid body")
		return
	}
	emp, err := h.svc.Create(r.Context(), req)
	if err != nil {
		writeV3Error(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, emp)
}

// Get handles GET /api/employees/{id}
func (h *EmployeeHandler) Get(w http.ResponseWriter, r *http.Request, id string) {
	emp, err := h.svc.Get(r.Context(), id)
	if err != nil {
		writeV3Error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, emp)
}

// Update handles PATCH /api/employees/{id}
func (h *EmployeeHandler) Update(w http.ResponseWriter, r *http.Request, id string) {
	var req service.UpdateEmployeeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErrorJSON(w, http.StatusBadRequest, "invalid body")
		return
	}
	emp, err := h.svc.Update(r.Context(), id, req)
	if err != nil {
		writeV3Error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, emp)
}

// Delete handles DELETE /api/employees/{id}（下线）
func (h *EmployeeHandler) Delete(w http.ResponseWriter, r *http.Request, id string) {
	if err := h.svc.Offline(r.Context(), id); err != nil {
		writeV3Error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "id": id})
}

// Redeploy handles POST /api/employees/{id}/redeploy
func (h *EmployeeHandler) Redeploy(w http.ResponseWriter, r *http.Request, id string) {
	emp, err := h.svc.Redeploy(r.Context(), id)
	if err != nil {
		writeV3Error(w, err)
		return
	}
	writeJSON(w, http.StatusOK, emp)
}
