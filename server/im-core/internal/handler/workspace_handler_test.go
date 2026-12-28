package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/multi-agent-im/im-core/internal/domain"
	"github.com/multi-agent-im/im-core/internal/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeWsStore struct{ emp *domain.Employee }

func (f *fakeWsStore) GetEmployee(_ context.Context, id string) (*domain.Employee, error) {
	if f.emp != nil && f.emp.ID == id {
		return f.emp, nil
	}
	return nil, nil
}

func newWorkspaceHandlerForTest(t *testing.T) (*WorkspaceHandler, string) {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "work"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "work", "plan.md"), []byte("# 计划\n内容"), 0o644))
	emp := &domain.Employee{ID: "emp_sofia", Name: "索菲娅", Platform: domain.PlatformOpenClaw,
		Placement: &domain.Placement{Platform: domain.PlatformOpenClaw, Workspace: root}}
	return NewWorkspaceHandler(service.NewWorkspaceService(&fakeWsStore{emp: emp})), root
}

func TestWorkspaceHandler_Files(t *testing.T) {
	h, _ := newWorkspaceHandlerForTest(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/workspaces/emp_sofia/files?path=work", nil)
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var listing struct {
		Path    string `json:"path"`
		Entries []struct {
			Name string `json:"name"`
			Kind string `json:"kind"`
		} `json:"entries"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &listing))
	assert.Equal(t, "work", listing.Path)
	require.Len(t, listing.Entries, 1)
	assert.Equal(t, "plan.md", listing.Entries[0].Name)
	assert.Equal(t, "markdown", listing.Entries[0].Kind)
}

func TestWorkspaceHandler_FileAndTraversal(t *testing.T) {
	h, _ := newWorkspaceHandlerForTest(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/workspaces/emp_sofia/file?path="+url.QueryEscape("work/plan.md"), nil))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "# 计划\n内容", rec.Body.String())
	assert.Contains(t, rec.Header().Get("Content-Type"), "text/markdown")

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/workspaces/emp_sofia/file?path="+url.QueryEscape("../../etc/passwd"), nil))
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/workspaces/emp_none/files", nil))
	assert.Equal(t, http.StatusNotFound, rec.Code)

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/workspaces/emp_sofia/files", nil))
	assert.Equal(t, http.StatusMethodNotAllowed, rec.Code)
}
