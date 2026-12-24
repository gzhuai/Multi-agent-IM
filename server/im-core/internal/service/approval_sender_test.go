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
