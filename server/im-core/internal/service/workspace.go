package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/multi-agent-im/im-core/internal/domain"
)

// ───────────────────────────────────────────────────────────────────────────
// 员工工作区文件（工作区文件面板）：浏览 / 读取 / 用本机应用打开员工 workspace。
//
// 员工的工作区来自 placement.workspace（OpenClaw / Hermes 员工有真实目录；
// local_dev 演示员工没有工作区）。安全约束：所有路径必须落在 workspace 内，
// 拒绝 `..` 与符号链接逃逸。
// ───────────────────────────────────────────────────────────────────────────

var (
	ErrWorkspaceNotFound     = errors.New("workspace not found")
	ErrWorkspaceFileNotFound = errors.New("workspace file not found")
)

// WorkspaceEmployeeStore 提供员工安置信息（*repository.PostgresStore 实现）。
type WorkspaceEmployeeStore interface {
	GetEmployee(ctx context.Context, id string) (*domain.Employee, error)
}

// WorkspaceEntry 是工作区列表的一项。
type WorkspaceEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"` // 相对 workspace 的路径（/ 分隔）
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	ModTime string `json:"mod_time"`
	Kind    string `json:"kind"`              // dir | markdown | text | image | document | file
	Summary string `json:"summary,omitempty"` // 文本 / Markdown 的首行摘要（帮助一眼看懂文件内容）
}

// WorkspaceListing 是一次目录列表结果。
type WorkspaceListing struct {
	EmployeeID   string           `json:"employee_id"`
	EmployeeName string           `json:"employee_name"`
	Path         string           `json:"path"`   // 当前目录（相对路径，根为 ""）
	Parent       string           `json:"parent"` // 上级目录（根为 ""）
	HasWorkDir   bool             `json:"has_work_dir"`
	Entries      []WorkspaceEntry `json:"entries"`
}

// WorkspaceService 浏览员工工作区文件。
type WorkspaceService struct {
	employees WorkspaceEmployeeStore
	opener    func(absPath string, reveal bool) error
}

// NewWorkspaceService 构造工作区服务。
func NewWorkspaceService(employees WorkspaceEmployeeStore) *WorkspaceService {
	return &WorkspaceService{employees: employees, opener: defaultOpenPath}
}

func defaultOpenPath(absPath string, reveal bool) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("%w: open native app is only supported on macOS", ErrUnsupportedOp)
	}
	args := []string{absPath}
	if reveal {
		args = []string{"-R", absPath}
	}
	return exec.Command("open", args...).Start()
}

// sanitizeRel 规范化相对路径并拒绝目录穿越。
func sanitizeRel(rel string) (string, error) {
	rel = strings.TrimSpace(strings.ReplaceAll(rel, "\\", "/"))
	rel = strings.TrimPrefix(rel, "./")
	rel = strings.Trim(rel, "/")
	if rel == "" || rel == "." {
		return "", nil
	}
	for _, part := range strings.Split(rel, "/") {
		if part == ".." {
			return "", fmt.Errorf("%w: path escapes workspace", ErrInvalidArgument)
		}
		if part == "" {
			continue
		}
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(rel)))
	if clean == ".." || strings.HasPrefix(clean, "../") || filepath.IsAbs(filepath.FromSlash(clean)) {
		return "", fmt.Errorf("%w: path escapes workspace", ErrInvalidArgument)
	}
	return clean, nil
}

// resolve 把相对路径解析为绝对路径，并校验仍在 workspace 内（含符号链接）。
func (s *WorkspaceService) resolve(root, rel string) (abs, norm string, err error) {
	norm, err = sanitizeRel(rel)
	if err != nil {
		return "", "", err
	}
	abs = filepath.Join(root, filepath.FromSlash(norm))
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", ErrWorkspaceNotFound
	}
	realAbs, err := filepath.EvalSymlinks(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return "", "", ErrWorkspaceFileNotFound
		}
		return "", "", fmt.Errorf("%w: %v", ErrInvalidArgument, err)
	}
	if realAbs != realRoot && !strings.HasPrefix(realAbs, realRoot+string(os.PathSeparator)) {
		return "", "", fmt.Errorf("%w: path escapes workspace", ErrInvalidArgument)
	}
	return abs, norm, nil
}

func (s *WorkspaceService) workspace(ctx context.Context, employeeID string) (string, *domain.Employee, error) {
	if s == nil || s.employees == nil {
		return "", nil, fmt.Errorf("%w: workspace service not configured", ErrUnsupportedOp)
	}
	emp, err := s.employees.GetEmployee(ctx, employeeID)
	if err != nil {
		return "", nil, err
	}
	if emp == nil {
		return "", nil, ErrEmployeeNotFound
	}
	if emp.Placement == nil || strings.TrimSpace(emp.Placement.Workspace) == "" {
		return "", emp, ErrWorkspaceNotFound
	}
	root := filepath.Clean(emp.Placement.Workspace)
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return "", emp, ErrWorkspaceNotFound
	}
	return root, emp, nil
}

// List 列出员工工作区里某个目录的内容（rel 为空 = workspace 根）。
func (s *WorkspaceService) List(ctx context.Context, employeeID, rel string) (*WorkspaceListing, error) {
	root, emp, err := s.workspace(ctx, employeeID)
	if err != nil {
		return nil, err
	}
	abs, norm, err := s.resolve(root, rel)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, ErrWorkspaceFileNotFound
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%w: not a directory", ErrInvalidArgument)
	}
	items, err := os.ReadDir(abs)
	if err != nil {
		return nil, fmt.Errorf("read workspace dir: %w", err)
	}
	entries := make([]WorkspaceEntry, 0, len(items))
	for _, it := range items {
		fi, ierr := it.Info()
		if ierr != nil {
			continue
		}
		isDir := it.IsDir()
		// 符号链接跟随一次，防止把逃逸链接当成普通目录/文件展示
		if fi.Mode()&os.ModeSymlink != 0 {
			target, terr := filepath.EvalSymlinks(filepath.Join(abs, it.Name()))
			realRoot, _ := filepath.EvalSymlinks(root)
			if terr != nil || (target != realRoot && !strings.HasPrefix(target, realRoot+string(os.PathSeparator))) {
				continue
			}
			if st, serr := os.Stat(target); serr == nil {
				fi = st
				isDir = st.IsDir()
			}
		}
		child := it.Name()
		if norm != "" {
			child = norm + "/" + it.Name()
		}
		kind := workspaceFileKind(it.Name(), isDir)
		summary := ""
		if !isDir && (kind == "markdown" || kind == "text") && fi.Size() <= 2*1024*1024 {
			summary = workspaceSummary(filepath.Join(abs, it.Name()))
		}
		entries = append(entries, WorkspaceEntry{
			Name:    it.Name(),
			Path:    child,
			IsDir:   isDir,
			Size:    fi.Size(),
			ModTime: fi.ModTime().Format(time.RFC3339),
			Kind:    kind,
			Summary: summary,
		})
	}
	// 目录在前；其余按修改时间倒序（最新的产出排最前）
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		if entries[i].ModTime != entries[j].ModTime {
			return entries[i].ModTime > entries[j].ModTime
		}
		return entries[i].Name < entries[j].Name
	})
	parent := ""
	if idx := strings.LastIndex(norm, "/"); idx >= 0 {
		parent = norm[:idx]
	}
	_, workErr := os.Stat(filepath.Join(root, "work"))
	return &WorkspaceListing{
		EmployeeID:   emp.ID,
		EmployeeName: emp.Name,
		Path:         norm,
		Parent:       parent,
		HasWorkDir:   workErr == nil,
		Entries:      entries,
	}, nil
}

// File 返回可读取的文件绝对路径（校验在 workspace 内）。
func (s *WorkspaceService) File(ctx context.Context, employeeID, rel string) (abs, norm string, emp *domain.Employee, err error) {
	root, emp, err := s.workspace(ctx, employeeID)
	if err != nil {
		return "", "", nil, err
	}
	abs, norm, err = s.resolve(root, rel)
	if err != nil {
		return "", "", nil, err
	}
	if norm == "" {
		return "", "", nil, fmt.Errorf("%w: path is required", ErrInvalidArgument)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", "", nil, ErrWorkspaceFileNotFound
	}
	if info.IsDir() {
		return "", "", nil, fmt.Errorf("%w: is a directory", ErrInvalidArgument)
	}
	return abs, norm, emp, nil
}

// OpenNative 用本机默认应用打开文件（reveal=true 时在 Finder 中显示）。
func (s *WorkspaceService) OpenNative(ctx context.Context, employeeID, rel string, reveal bool) error {
	root, _, err := s.workspace(ctx, employeeID)
	if err != nil {
		return err
	}
	abs, _, err := s.resolve(root, rel)
	if err != nil {
		return err
	}
	if _, err := os.Stat(abs); err != nil {
		return ErrWorkspaceFileNotFound
	}
	opener := s.opener
	if opener == nil {
		opener = defaultOpenPath
	}
	if err := opener(abs, reveal); err != nil {
		return fmt.Errorf("open native app: %w", err)
	}
	return nil
}

// workspaceSummary 取文本 / Markdown 文件的第一行有效内容作为摘要（去掉 #/>/* 等 Markdown 标记，
// 最多 80 个字符），让文件列表一眼能看出这份文件是什么。
func workspaceSummary(absPath string) string {
	f, err := os.Open(absPath)
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, 4096)
	n, _ := f.Read(buf)
	text := strings.TrimPrefix(string(buf[:n]), "\ufeff")
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		line = strings.TrimLeft(line, "#>*-_` \t")
		line = strings.TrimSpace(strings.ReplaceAll(line, "|", " "))
		if line == "" {
			continue
		}
		runes := []rune(line)
		if len(runes) > 80 {
			return string(runes[:80]) + "…"
		}
		return line
	}
	return ""
}

func workspaceFileKind(name string, isDir bool) string {
	if isDir {
		return "dir"
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".markdown":
		return "markdown"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp":
		return "image"
	case ".pptx", ".ppt", ".key", ".pdf", ".docx", ".doc", ".xlsx", ".xls", ".csv":
		return "document"
	case ".txt", ".log", ".json", ".yaml", ".yml", ".toml", ".ini", ".html", ".htm",
		".css", ".js", ".ts", ".tsx", ".py", ".go", ".sh", ".sql":
		return "text"
	default:
		return "file"
	}
}
