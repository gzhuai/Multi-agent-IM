package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/multi-agent-im/im-core/internal/domain"
)

// ───────────────────────────────────────────────────────────────────────────
// v3 安置（provision）接线：EmployeeService 在创建 / 重新安置员工时调用
// Adapter Host（agent-runtime）的 POST /adapters/{platform}/provision：
// 在外部平台写工作区（SOUL.md / 角色文档）并返回安置信息（endpoint / workspace / config）。
// ───────────────────────────────────────────────────────────────────────────

// ErrAdapterUnavailable 表示外部平台不可用（Adapter Host 返回 503 / unavailable），
// 例如 OpenClaw 未安装 —— handler 映射为 HTTP 503 + unavailable，前端可提示改选 local_dev。
var ErrAdapterUnavailable = errors.New("adapter unavailable")

// Provisioner 在外部平台安置 / 重新安置员工（*HTTPAdapterSender 实现；测试可替换）。
type Provisioner interface {
	Provision(ctx context.Context, platform string, spec map[string]any) (map[string]any, error)
}

// Provision 调用 Adapter Host 的 /adapters/{platform}/provision。
//   - 200 → 返回 placement map（endpoint / workspace / channels / config / status ...）
//   - 503 → 包装 ErrAdapterUnavailable
//   - 其他 ≥400 → 常规 error（带 Adapter Host 的错误信息）
func (s *HTTPAdapterSender) Provision(ctx context.Context, platform string, spec map[string]any) (map[string]any, error) {
	body, err := json.Marshal(spec)
	if err != nil {
		return nil, fmt.Errorf("marshal provision spec: %w", err)
	}
	u := fmt.Sprintf("%s/adapters/%s/provision", s.baseURL, url.PathEscape(platform))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create provision request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("adapter host unreachable: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))

	if resp.StatusCode == http.StatusServiceUnavailable {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		msg := strings.TrimSpace(e.Error)
		if msg == "" {
			msg = "adapter unavailable"
		}
		return nil, fmt.Errorf("%w: %s", ErrAdapterUnavailable, msg)
	}
	if resp.StatusCode >= 400 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		msg := strings.TrimSpace(e.Error)
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		return nil, fmt.Errorf("adapter host %d: %s", resp.StatusCode, msg)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode provision response: %w", err)
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

// provisionSpec 构造发给 Adapter Host 的安置规格（与 adapters/docs.py 约定一致）。
func provisionSpec(emp *domain.Employee, placement *domain.Placement) map[string]any {
	spec := map[string]any{
		"agent_id":  emp.ID,
		"name":      emp.Name,
		"role":      emp.Role,
		"team":      emp.Team,
		"platform":  emp.Platform,
		"soul":      emp.Soul,
		"role_docs": emp.RoleDocs,
		"channels":  []string{},
		"model":     emp.Model,
	}
	if placement != nil {
		if placement.Workspace != "" {
			spec["workspace"] = placement.Workspace
		}
		if len(placement.Channels) > 0 {
			spec["channels"] = placement.Channels
		}
		if placement.ModelTemplateID != "" {
			spec["model_template_id"] = placement.ModelTemplateID
		}
		if len(placement.Config) > 0 {
			spec["config"] = placement.Config
		}
	}
	return spec
}

// applyProvisionResult 用 Adapter Host 返回的安置信息补齐 / 覆盖本地 placement。
func applyProvisionResult(p *domain.Placement, res map[string]any) {
	if p == nil || res == nil {
		return
	}
	if v, ok := res["endpoint"].(string); ok && strings.TrimSpace(v) != "" {
		p.Endpoint = v
	}
	if v, ok := res["workspace"].(string); ok && strings.TrimSpace(v) != "" {
		p.Workspace = v
	}
	if arr, ok := res["channels"].([]any); ok && len(arr) > 0 {
		chs := make([]string, 0, len(arr))
		for _, x := range arr {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				chs = append(chs, s)
			}
		}
		if len(chs) > 0 {
			p.Channels = chs
		}
	}
	if cfg, ok := res["config"].(map[string]any); ok {
		p.Config = cfg
	}
	if v, ok := res["status"].(string); ok && strings.TrimSpace(v) != "" {
		p.Status = v
	}
}
