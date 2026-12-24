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
)

// ErrApprovalNotFound 表示审批 id 不存在或已被处理 / 超时（Adapter Host 返回 404）。
var ErrApprovalNotFound = errors.New("approval not found or already resolved")

// ResolveApproval 把人类的审批决定回传给 Adapter Host（POST /approvals/{id}）。
func (s *HTTPAdapterSender) ResolveApproval(ctx context.Context, approvalID string, approved bool, comment, actor string) error {
	payload := map[string]any{
		"approved": approved,
		"comment":  comment,
		"actor":    actor,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal approval decision: %w", err)
	}
	u := fmt.Sprintf("%s/approvals/%s", s.baseURL, url.PathEscape(strings.TrimSpace(approvalID)))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create approval request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("adapter host unreachable: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	msg := strings.TrimSpace(string(raw))
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &e) == nil && strings.TrimSpace(e.Error) != "" {
		msg = strings.TrimSpace(e.Error)
	}

	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("%w: %s", ErrApprovalNotFound, msg)
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("adapter host %d: %s", resp.StatusCode, msg)
	}
	return nil
}
