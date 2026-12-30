package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/multi-agent-im/im-core/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeWorkspaceStore struct {
	emps map[string]*domain.Employee
}

func (f *fakeWorkspaceStore) GetEmployee(_ context.Context, id string) (*domain.Employee, error) {
	return f.emps[id], nil
}

func newWorkspaceFixture(t *testing.T) (*WorkspaceService, string) {
	t.Helper()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	require.NoError(t, os.MkdirAll(filepath.Join(work, "sub"), 0o755))
	old := time.Now().Add(-2 * time.Hour)
	recent := time.Now()
	require.NoError(t, os.WriteFile(filepath.Join(root, "SOUL.md"), []byte("# soul"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(work, "a.md"), []byte("# 文档"), 0o644))
	require.NoError(t, os.Chtimes(filepath.Join(work, "a.md"), old, old))
	require.NoError(t, os.WriteFile(filepath.Join(work, "clip.pptx"), []byte("pptx-bytes"), 0o644))
	require.NoError(t, os.Chtimes(filepath.Join(work, "clip.pptx"), recent, recent))
	require.NoError(t, os.WriteFile(filepath.Join(work, "sub", "c.txt"), []byte("hello"), 0o644))

	store := &fakeWorkspaceStore{emps: map[string]*domain.Employee{
		"emp_sofia": {ID: "emp_sofia", Name: "索菲娅", Platform: domain.PlatformOpenClaw,
			Placement: &domain.Placement{Platform: domain.PlatformOpenClaw, Workspace: root}},
		"emp_local": {ID: "emp_local", Name: "演示员工", Platform: domain.PlatformLocalDev,
			Placement: &domain.Placement{Platform: domain.PlatformLocalDev}},
	}}
	return NewWorkspaceService(store), root
}

func TestWorkspaceService_ListWorkDir(t *testing.T) {
	svc, _ := newWorkspaceFixture(t)
	listing, err := svc.List(context.Background(), "emp_sofia", "work")
	require.NoError(t, err)
	assert.Equal(t, "索菲娅", listing.EmployeeName)
	assert.Equal(t, "work", listing.Path)
	assert.Equal(t, "", listing.Parent)
	assert.True(t, listing.HasWorkDir)

	require.Len(t, listing.Entries, 3)
	// 目录在前，其余按修改时间倒序（最新在前）
	assert.Equal(t, "sub", listing.Entries[0].Name)
	assert.True(t, listing.Entries[0].IsDir)
	assert.Equal(t, "work/sub", listing.Entries[0].Path)
	assert.Equal(t, "clip.pptx", listing.Entries[1].Name)
	assert.Equal(t, "document", listing.Entries[1].Kind)
	assert.Equal(t, "a.md", listing.Entries[2].Name)
	assert.Equal(t, "markdown", listing.Entries[2].Kind)
	assert.Equal(t, "work/a.md", listing.Entries[2].Path)
	assert.Equal(t, "文档", listing.Entries[2].Summary, "Markdown 摘要取首行有效文字（去掉 # 标记）")

	// 进入子目录时 Parent 指向上一级
	sub, err := svc.List(context.Background(), "emp_sofia", "work/sub")
	require.NoError(t, err)
	assert.Equal(t, "work", sub.Parent)
	require.Len(t, sub.Entries, 1)
	assert.Equal(t, "text", sub.Entries[0].Kind)
}

func TestWorkspaceService_ListRoot(t *testing.T) {
	svc, _ := newWorkspaceFixture(t)
	listing, err := svc.List(context.Background(), "emp_sofia", "")
	require.NoError(t, err)
	require.Len(t, listing.Entries, 2)
	assert.Equal(t, "work", listing.Entries[0].Name)
	assert.True(t, listing.Entries[0].IsDir)
	assert.Equal(t, "SOUL.md", listing.Entries[1].Name)
}

func TestWorkspaceService_PathTraversalRejected(t *testing.T) {
	svc, root := newWorkspaceFixture(t)
	// 放一个指向工作区外的符号链接，确保不会被列目录 / 读取
	leak := filepath.Join(root, "work", "leak.txt")
	require.NoError(t, os.Symlink("/etc/hosts", leak))

	_, err := svc.List(context.Background(), "emp_sofia", "../")
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrInvalidArgument))

	_, err = svc.List(context.Background(), "emp_sofia", "work/../../etc")
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrInvalidArgument))

	_, _, _, err = svc.File(context.Background(), "emp_sofia", "work/leak.txt")
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrInvalidArgument), "符号链接逃逸必须被拒绝")

	// 列目录时逃逸链接不展示
	listing, err := svc.List(context.Background(), "emp_sofia", "work")
	require.NoError(t, err)
	for _, e := range listing.Entries {
		assert.NotEqual(t, "leak.txt", e.Name)
	}
}

func TestWorkspaceService_File(t *testing.T) {
	svc, root := newWorkspaceFixture(t)
	abs, norm, emp, err := svc.File(context.Background(), "emp_sofia", "work/a.md")
	require.NoError(t, err)
	assert.Equal(t, "work/a.md", norm)
	assert.Equal(t, "索菲娅", emp.Name)
	assert.Equal(t, filepath.Join(root, "work", "a.md"), abs)

	_, _, _, err = svc.File(context.Background(), "emp_sofia", "work/missing.md")
	assert.True(t, errors.Is(err, ErrWorkspaceFileNotFound))

	_, _, _, err = svc.File(context.Background(), "emp_sofia", "work/sub")
	assert.True(t, errors.Is(err, ErrInvalidArgument), "目录不能当文件读")

	_, _, _, err = svc.File(context.Background(), "emp_sofia", "")
	assert.True(t, errors.Is(err, ErrInvalidArgument))
}

func TestWorkspaceService_Errors(t *testing.T) {
	svc, _ := newWorkspaceFixture(t)

	_, err := svc.List(context.Background(), "emp_local", "")
	assert.True(t, errors.Is(err, ErrWorkspaceNotFound), "local_dev 员工没有工作区")

	_, err = svc.List(context.Background(), "emp_missing", "")
	assert.True(t, errors.Is(err, ErrEmployeeNotFound))
}

func TestWorkspaceService_OpenNative(t *testing.T) {
	svc, root := newWorkspaceFixture(t)
	var gotPath string
	var gotReveal bool
	svc.opener = func(abs string, reveal bool) error {
		gotPath, gotReveal = abs, reveal
		return nil
	}
	err := svc.OpenNative(context.Background(), "emp_sofia", "work/clip.pptx", false)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(root, "work", "clip.pptx"), gotPath)
	assert.False(t, gotReveal)

	err = svc.OpenNative(context.Background(), "emp_sofia", "work", true)
	require.NoError(t, err)
	assert.True(t, gotReveal)

	err = svc.OpenNative(context.Background(), "emp_sofia", "work/nope", false)
	assert.True(t, errors.Is(err, ErrWorkspaceFileNotFound))
}
