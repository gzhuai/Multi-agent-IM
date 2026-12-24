package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// RestartGateway 通知 Adapter Host 重载适配器（POST /ops/restart）。
func (s *HTTPAdapterSender) RestartGateway(ctx context.Context) error {
	u := fmt.Sprintf("%s/ops/restart", s.baseURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, nil)
	if err != nil {
		return fmt.Errorf("create restart request: %w", err)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("adapter host unreachable: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 400 {
		return fmt.Errorf("adapter host %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}
