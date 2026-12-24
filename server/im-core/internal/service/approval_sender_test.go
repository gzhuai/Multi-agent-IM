package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHTTPAdapterSender_ResolveApproval_Success(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true,"resolved":true}`))
	}))
	defer srv.Close()

	sender := NewHTTPAdapterSender(srv.URL)
	err := sender.ResolveApproval(context.Background(), "ap-1", true, "可以", "u1")
	require.NoError(t, err)

	assert.Equal(t, "/approvals/ap-1", gotPath)
	assert.Equal(t, true, gotBody["approved"])
	assert.Equal(t, "可以", gotBody["comment"])
	assert.Equal(t, "u1", gotBody["actor"])
}

func TestHTTPAdapterSender_ResolveApproval_NotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"approval not found or already resolved: ap-x"}`))
	}))
	defer srv.Close()

	sender := NewHTTPAdapterSender(srv.URL)
	err := sender.ResolveApproval(context.Background(), "ap-x", false, "", "u1")
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrApprovalNotFound)
}

func TestHTTPAdapterSender_ResolveApproval_Unreachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()

	sender := NewHTTPAdapterSender(url)
	err := sender.ResolveApproval(context.Background(), "ap-1", true, "", "u1")
	require.Error(t, err)
}

func TestHTTPAdapterSender_ListApprovals(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"approvals":[{"approval_id":"a1","agent_id":"e1","agent_name":"赫尔墨斯","channel_id":"c1","tool_name":"hermes chat","action_description":"跑任务","risk_level":"high","tool_params":{"prompt":"hi"},"timeout_seconds":300,"created_at":1000,"expires_at":301000}]}`))
	}))
	defer srv.Close()

	sender := NewHTTPAdapterSender(srv.URL)
	list, err := sender.ListApprovals(context.Background())
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "/approvals", gotPath)
	assert.Equal(t, "a1", list[0].ApprovalID)
	assert.Equal(t, "c1", list[0].ChannelID)
	assert.Equal(t, "hermes chat", list[0].ToolName)
	assert.Equal(t, 300, list[0].TimeoutSeconds)
	assert.Equal(t, int64(1000), list[0].CreatedAt)
}

func TestHTTPAdapterSender_ListApprovals_Error(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	}))
	defer srv.Close()

	sender := NewHTTPAdapterSender(srv.URL)
	_, err := sender.ListApprovals(context.Background())
	require.Error(t, err)
}
