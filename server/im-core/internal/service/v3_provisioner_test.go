package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/multi-agent-im/im-core/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type provisionCall struct {
	platform string
	spec     map[string]any
}

type fakeProvisioner struct {
	calls []provisionCall
	res   map[string]any
	err   error
}

func (f *fakeProvisioner) Provision(_ context.Context, platform string, spec map[string]any) (map[string]any, error) {
	f.calls = append(f.calls, provisionCall{platform, spec})
	if f.err != nil {
		return nil, f.err
	}
	return f.res, nil
}

func TestEmployeeService_Create_CallsProvisioner(t *testing.T) {
	store := newFakeEmployeeStore()
	adder := &fakeMemberAdder{}
	prov := &fakeProvisioner{res: map[string]any{
		"agent_id":  "ignored",
		"endpoint":  "localdev://employees/xyz",
		"workspace": "/data/employees/xyz",
		"channels":  []any{"内部 IM", "飞书"},
		"status":    "active",
		"config":    map[string]any{"model": "deepseek-chat"},
	}}
	svc := NewEmployeeService(store, adder, prov)

	emp, err := svc.Create(context.Background(), CreateEmployeeRequest{
		Name: "莉莉", Role: "视觉设计师", Team: "设计团队", Platform: "local_dev",
		Soul: "细节控", RoleDocs: []string{"角色设定.md"}, ChannelID: "ch_album",
	})
	require.NoError(t, err)

	// 1) 调用了 provision
	require.Len(t, prov.calls, 1)
	call := prov.calls[0]
	assert.Equal(t, domain.PlatformLocalDev, call.platform)
	assert.Equal(t, emp.ID, call.spec["agent_id"])
	assert.Equal(t, "莉莉", call.spec["name"])
	assert.Equal(t, "视觉设计师", call.spec["role"])
	assert.Equal(t, "设计团队", call.spec["team"])
	assert.Equal(t, "细节控", call.spec["soul"])
	assert.Equal(t, []string{"角色设定.md"}, call.spec["role_docs"])
	assert.Equal(t, []string{"内部 IM"}, call.spec["channels"])

	// 2) 安置信息被 Adapter Host 的返回值补齐
	require.NotNil(t, emp.Placement)
	assert.Equal(t, "localdev://employees/xyz", emp.Placement.Endpoint)
	assert.Equal(t, "/data/employees/xyz", emp.Placement.Workspace)
	assert.Equal(t, []string{"内部 IM", "飞书"}, emp.Placement.Channels)
	assert.Equal(t, "deepseek-chat", emp.Placement.Config["model"])
	assert.Equal(t, "active", emp.Placement.Status)

	// 3) 员工已入库 & 拉群
	stored, err := svc.Get(context.Background(), emp.ID)
	require.NoError(t, err)
	assert.Equal(t, "localdev://employees/xyz", stored.Placement.Endpoint)
	require.Len(t, adder.calls, 1)
}

func TestEmployeeService_Create_ProvisionerErrorAborts(t *testing.T) {
	store := newFakeEmployeeStore()
	prov := &fakeProvisioner{err: errors.New("provision openclaw: adapter is down")}
	svc := NewEmployeeService(store, nil, prov)

	_, err := svc.Create(context.Background(), CreateEmployeeRequest{Name: "X", Platform: "openclaw"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "provision openclaw")
	assert.Empty(t, store.employees, "安置失败不应留下半成品员工")
}

func TestEmployeeService_Create_ProvisionerUnavailableWraps(t *testing.T) {
	prov := &fakeProvisioner{err: ErrAdapterUnavailable}
	svc := NewEmployeeService(newFakeEmployeeStore(), nil, prov)
	_, err := svc.Create(context.Background(), CreateEmployeeRequest{Name: "X", Platform: "openclaw"})
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrAdapterUnavailable), "应可被 handler 识别为 503 unavailable")
}

func TestEmployeeService_Redeploy_CallsProvisioner(t *testing.T) {
	store := newFakeEmployeeStore()
	prov := &fakeProvisioner{res: map[string]any{"endpoint": "localdev://employees/again"}}
	svc := NewEmployeeService(store, nil, prov)

	created, err := svc.Create(context.Background(), CreateEmployeeRequest{Name: "盖茨", Platform: "local_dev"})
	require.NoError(t, err)
	require.Len(t, prov.calls, 1)

	// 重新安置 → 再次 provision + 应用并持久化返回的安置信息
	prov.res = map[string]any{
		"endpoint": "localdev://employees/again", "workspace": "/ws/again",
		"config": map[string]any{"profile": "v3abc"},
	}
	emp, err := svc.Redeploy(context.Background(), created.ID)
	require.NoError(t, err)
	assert.Len(t, prov.calls, 2)
	assert.Equal(t, created.ID, prov.calls[1].spec["agent_id"])
	assert.NotZero(t, store.touched[created.ID])
	require.NotNil(t, emp.Placement)
	assert.Equal(t, "localdev://employees/again", emp.Placement.Endpoint)
	assert.Equal(t, "/ws/again", emp.Placement.Workspace)
	assert.Equal(t, "v3abc", emp.Placement.Config["profile"])
	// 已持久化（重新读取仍是新值）
	stored, err := store.GetEmployee(context.Background(), created.ID)
	require.NoError(t, err)
	assert.Equal(t, "localdev://employees/again", stored.Placement.Endpoint)

	// provision 失败 → Redeploy 返回错误
	prov.err = ErrAdapterUnavailable
	_, err = svc.Redeploy(context.Background(), created.ID)
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrAdapterUnavailable))
}

// ── HTTPAdapterSender.Provision ───────────────────────────────────────────────

func TestHTTPAdapterSender_Provision_Success(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"endpoint":"localdev://employees/e1","workspace":"/ws/e1","status":"active"}`))
	}))
	defer srv.Close()

	sender := NewHTTPAdapterSender(srv.URL)
	res, err := sender.Provision(context.Background(), "local_dev", map[string]any{"agent_id": "e1", "name": "莉莉"})
	require.NoError(t, err)
	assert.Equal(t, "/adapters/local_dev/provision", gotPath)
	assert.Equal(t, "e1", gotBody["agent_id"])
	assert.Equal(t, "localdev://employees/e1", res["endpoint"])
	assert.Equal(t, "/ws/e1", res["workspace"])
}

func TestHTTPAdapterSender_Provision_Unavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"OpenClaw 未安装","unavailable":true}`))
	}))
	defer srv.Close()

	sender := NewHTTPAdapterSender(srv.URL)
	_, err := sender.Provision(context.Background(), "openclaw", map[string]any{"agent_id": "e1"})
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrAdapterUnavailable))
	assert.Contains(t, err.Error(), "OpenClaw")
}

func TestHTTPAdapterSender_Provision_BadRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"agent_id is required"}`))
	}))
	defer srv.Close()

	sender := NewHTTPAdapterSender(srv.URL)
	_, err := sender.Provision(context.Background(), "local_dev", map[string]any{})
	require.Error(t, err)
	assert.False(t, errors.Is(err, ErrAdapterUnavailable))
	assert.Contains(t, err.Error(), "400")
	assert.Contains(t, err.Error(), "agent_id")
}

func TestApplyProvisionResult_PartialAndNil(t *testing.T) {
	// 部分字段：只覆盖给出了的字段
	p := &domain.Placement{Endpoint: "keep://e", Workspace: "keep-ws", Channels: []string{"内部 IM"}, Status: "active"}
	applyProvisionResult(p, map[string]any{"workspace": "new-ws"})
	assert.Equal(t, "keep://e", p.Endpoint)
	assert.Equal(t, "new-ws", p.Workspace)
	assert.Equal(t, []string{"内部 IM"}, p.Channels)

	// 空 / nil 安全
	applyProvisionResult(nil, map[string]any{"endpoint": "x"})
	applyProvisionResult(p, nil)
	assert.Equal(t, "keep://e", p.Endpoint)

	// channels 里的非字符串被忽略；空 channels 不覆盖
	applyProvisionResult(p, map[string]any{"channels": []any{"飞书", 123, ""}})
	assert.Equal(t, []string{"飞书"}, p.Channels)
	applyProvisionResult(p, map[string]any{"channels": []any{}})
	assert.Equal(t, []string{"飞书"}, p.Channels)
}
