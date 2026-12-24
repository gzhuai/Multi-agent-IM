package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHTTPAdapterSender_RestartGateway(t *testing.T) {
	var gotPath string
	var gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotMethod = r.Method
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true,"op":"restart","adapters":[]}`))
	}))
	defer srv.Close()

	sender := NewHTTPAdapterSender(srv.URL)
	err := sender.RestartGateway(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "/ops/restart", gotPath)
	assert.Equal(t, http.MethodPost, gotMethod)
}

func TestHTTPAdapterSender_RestartGateway_Error(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	}))
	defer srv.Close()

	sender := NewHTTPAdapterSender(srv.URL)
	err := sender.RestartGateway(context.Background())
	require.Error(t, err)
}
