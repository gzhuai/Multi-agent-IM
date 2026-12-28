package handler

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/multi-agent-im/im-core/internal/service"
)

// WorkspaceHandler 提供员工工作区文件的浏览 / 读取 / 本机打开（工作区文件面板）。
//
//	GET  /api/workspaces/{employee_id}/files?path=work      列目录
//	GET  /api/workspaces/{employee_id}/file?path=work/x.md  取文件内容（download=1 时按附件下载）
//	POST /api/workspaces/{employee_id}/open  {"path":"work/x.pptx","reveal":false}  用本机应用打开
type WorkspaceHandler struct {
	svc *service.WorkspaceService
}

// NewWorkspaceHandler 构造工作区文件 handler。
func NewWorkspaceHandler(svc *service.WorkspaceService) *WorkspaceHandler {
	return &WorkspaceHandler{svc: svc}
}

// ServeHTTP 处理 /api/workspaces/ 下的路径。
func (h *WorkspaceHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/workspaces"), "/")
	parts := strings.Split(rest, "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		writeErrorJSON(w, http.StatusNotFound, "not found")
		return
	}
	if h.svc == nil {
		writeErrorJSON(w, http.StatusServiceUnavailable, "workspace service not configured")
		return
	}
	employeeID, action := parts[0], parts[1]
	switch action {
	case "files":
		if r.Method != http.MethodGet {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		listing, err := h.svc.List(r.Context(), employeeID, r.URL.Query().Get("path"))
		if err != nil {
			writeV3Error(w, err)
			return
		}
		writeJSON(w, http.StatusOK, listing)

	case "file":
		if r.Method != http.MethodGet {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		abs, _, _, err := h.svc.File(r.Context(), employeeID, r.URL.Query().Get("path"))
		if err != nil {
			writeV3Error(w, err)
			return
		}
		f, err := os.Open(abs)
		if err != nil {
			writeV3Error(w, service.ErrWorkspaceFileNotFound)
			return
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			writeErrorJSON(w, http.StatusInternalServerError, "stat file failed")
			return
		}
		ctype := workspaceContentType(filepath.Ext(abs))
		if ctype == "" {
			head := make([]byte, 512)
			n, _ := f.Read(head)
			ctype = http.DetectContentType(head[:n])
			_, _ = f.Seek(0, io.SeekStart)
		}
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.URL.Query().Get("download") == "1" {
			w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(filepath.Base(abs)))
		}
		http.ServeContent(w, r, filepath.Base(abs), info.ModTime(), f)

	case "open":
		if r.Method != http.MethodPost {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req struct {
			Path   string `json:"path"`
			Reveal bool   `json:"reveal"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErrorJSON(w, http.StatusBadRequest, "invalid body")
			return
		}
		if err := h.svc.OpenNative(r.Context(), employeeID, req.Path, req.Reveal); err != nil {
			writeV3Error(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "已用本机应用打开"})

	default:
		writeErrorJSON(w, http.StatusNotFound, "not found")
	}
}

// workspaceContentType 给常见工作区文件类型显式指定 Content-Type（不依赖系统 mime 表）。
func workspaceContentType(ext string) string {
	switch strings.ToLower(ext) {
	case ".md", ".markdown":
		return "text/markdown; charset=utf-8"
	case ".txt", ".log":
		return "text/plain; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	}
	return mime.TypeByExtension(strings.ToLower(ext))
}
