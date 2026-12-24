package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/multi-agent-im/api-gateway/internal/middleware"
)

func TestProxyToIMCore_InjectsAuthenticatedUserHeaders(t *testing.T) {
	var gotUserID, gotUsername, gotSpoof string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUserID = r.Header.Get("X-User-ID")
		gotUsername = r.Header.Get("X-Username")
		gotSpoof = r.Header.Get("X-Injected")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer upstream.Close()

	u, _ := url.Parse(upstream.URL)
	p := NewProxy(strings.TrimPrefix(u.Host, "http://"))

	req := httptest.NewRequest(http.MethodGet, "/api/employees", nil)
	// 客户端伪造的头必须被网关覆盖
	req.Header.Set("X-User-ID", "spoofed-user")
	ctx := context.WithValue(req.Context(), middleware.UserIDKey, "real-user")
	ctx = context.WithValue(ctx, middleware.UsernameKey, "alice")
	req = req.WithContext(ctx)

	rec := httptest.NewRecorder()
	p.ProxyToIMCore(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if gotUserID != "real-user" {
		t.Fatalf("X-User-ID = %q, want real-user", gotUserID)
	}
	if gotUsername != "alice" {
		t.Fatalf("X-Username = %q, want alice", gotUsername)
	}
	if gotSpoof != "" {
		t.Fatalf("unexpected header X-Injected=%q", gotSpoof)
	}
}
