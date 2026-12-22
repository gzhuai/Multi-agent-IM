package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/multi-agent-im/im-core/internal/domain"
	"github.com/multi-agent-im/im-core/internal/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ── 督促「立即执行」接口 ─────────────────────────────────────────────────────

func TestConversationV3Handler_NudgeNow(t *testing.T) {
	h, store := newConvHandlerForTest()

	rec := doReq(t, h, http.MethodPost, "/api/conversations/ch1/nudge", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	m := decodeJSON(t, rec)
	assert.Equal(t, "ch1", m["channel_id"])
	assert.Equal(t, "emp_cynthia", m["owner_id"])
	assert.Equal(t, float64(1), m["checks"])
	assert.Equal(t, true, m["dispatched"])
	assert.Equal(t, []string{"ch1:emp_cynthia"}, store.nudgeDispatches)
	assert.Equal(t, 1, store.settings["ch1"].NudgeChecks)

	// 再来一次 checks 递增
	rec = doReq(t, h, http.MethodPost, "/api/conversations/ch1/nudge", "")
	require.Equal(t, http.StatusOK, rec.Code)
	m = decodeJSON(t, rec)
	assert.Equal(t, float64(2), m["checks"])
	assert.Len(t, store.nudgeDispatches, 2)

	// 无群主的频道 → 400
	store.settings["ch_no_owner"] = &domain.ConversationSettings{}
	assert.Equal(t, http.StatusBadRequest, doReq(t, h, http.MethodPost, "/api/conversations/ch_no_owner/nudge", "").Code)

	// 频道不存在 → 404
	assert.Equal(t, http.StatusNotFound, doReq(t, h, http.MethodPost, "/api/conversations/missing/nudge", "").Code)

	// 未配置 scheduler → 503（GET/PATCH 仍可用）
	hNil := NewConversationV3Handler(service.NewConversationV3Service(store), nil)
	assert.Equal(t, http.StatusServiceUnavailable, doReq(t, hNil, http.MethodPost, "/api/conversations/ch1/nudge", "").Code)
	assert.Equal(t, http.StatusOK, doReq(t, hNil, http.MethodGet, "/api/conversations/ch1/nudge", "").Code)
}

// ── 配置模板 / 核心配置接口 ──────────────────────────────────────────────────

type hConfigStore struct {
	templates []domain.ConfigTemplate
	core      *domain.CoreConfig
	versions  []domain.CoreConfigVersion
	lastLimit int
}

func (f *hConfigStore) ListConfigTemplates(_ context.Context, kind string) ([]domain.ConfigTemplate, error) {
	var out []domain.ConfigTemplate
	for _, t := range f.templates {
		if kind == "" || t.Kind == kind {
			out = append(out, t)
		}
	}
	return out, nil
}

func (f *hConfigStore) GetCoreConfig(context.Context) (*domain.CoreConfig, error) {
	if f.core == nil {
		return nil, nil
	}
	cp := *f.core
	return &cp, nil
}

func (f *hConfigStore) SaveCoreConfig(_ context.Context, body []byte, note string) (*domain.CoreConfig, error) {
	var obj map[string]any
	_ = json.Unmarshal(body, &obj)
	v := 1
	if f.core != nil {
		v = f.core.Version + 1
	}
	f.core = &domain.CoreConfig{Body: obj, Version: v, UpdatedAt: time.Now()}
	f.versions = append([]domain.CoreConfigVersion{{Version: v, Body: obj, Note: note}}, f.versions...)
	return f.core, nil
}

func (f *hConfigStore) ListCoreConfigVersions(_ context.Context, limit int) ([]domain.CoreConfigVersion, error) {
	f.lastLimit = limit
	return f.versions, nil
}

func newConfigHandlerForTest() (*ConfigHandler, *hConfigStore) {
	store := &hConfigStore{templates: []domain.ConfigTemplate{
		{ID: "t1", Kind: "model", Name: "DeepSeek Chat", Provider: "DeepSeek", Model: "deepseek-chat"},
		{ID: "t2", Kind: "channel", Name: "飞书", Provider: "feishu"},
	}}
	return NewConfigHandler(service.NewConfigService(store)), store
}

func TestConfigHandler_Templates(t *testing.T) {
	h, _ := newConfigHandlerForTest()
	th := http.HandlerFunc(h.ServeTemplates)

	rec := doReq(t, th, http.MethodGet, "/api/templates", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var resp struct {
		Templates []domain.ConfigTemplate `json:"templates"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	assert.Len(t, resp.Templates, 2)

	rec = doReq(t, th, http.MethodGet, "/api/templates?kind=model", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Len(t, resp.Templates, 1)
	assert.Equal(t, "model", resp.Templates[0].Kind)

	assert.Equal(t, http.StatusBadRequest, doReq(t, th, http.MethodGet, "/api/templates?kind=nope", "").Code)
	assert.Equal(t, http.StatusMethodNotAllowed, doReq(t, th, http.MethodPost, "/api/templates", "{}").Code)
}

func TestConfigHandler_CoreConfig(t *testing.T) {
	h, store := newConfigHandlerForTest()
	ch := http.HandlerFunc(h.ServeCoreConfig)

	// 初始：v0 空配置
	rec := doReq(t, ch, http.MethodGet, "/api/core-config", "")
	require.Equal(t, http.StatusOK, rec.Code)
	m := decodeJSON(t, rec)
	assert.Equal(t, float64(0), m["version"])
	body, _ := m["body"].(map[string]any)
	assert.NotNil(t, body)
	assert.Empty(t, body)

	// 保存 v1
	rec = doReq(t, ch, http.MethodPut, "/api/core-config",
		`{"body":{"gateway":{"name":"solo-brave","port":18789},"nudge":{"interval":"5m"}},"note":"初始配置"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	m = decodeJSON(t, rec)
	assert.Equal(t, float64(1), m["version"])
	_, ok := m["body"].(map[string]any)
	require.True(t, ok)

	// 再保存 → v2（POST 也可以）
	rec = doReq(t, ch, http.MethodPost, "/api/core-config", `{"body":{"defaultModel":"deepseek-chat"},"note":"换默认模型"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	m = decodeJSON(t, rec)
	assert.Equal(t, float64(2), m["version"])

	// GET 当前
	rec = doReq(t, ch, http.MethodGet, "/api/core-config", "")
	require.Equal(t, http.StatusOK, rec.Code)
	m = decodeJSON(t, rec)
	assert.Equal(t, float64(2), m["version"])

	// 版本历史（最新在前）
	rec = doReq(t, ch, http.MethodGet, "/api/core-config/versions?limit=5", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var vresp struct {
		Versions []domain.CoreConfigVersion `json:"versions"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &vresp))
	require.Len(t, vresp.Versions, 2)
	assert.Equal(t, 2, vresp.Versions[0].Version)
	assert.Equal(t, "换默认模型", vresp.Versions[0].Note)
	assert.Equal(t, 1, vresp.Versions[1].Version)
	assert.Equal(t, 5, store.lastLimit)

	// 非法 limit 回退默认 20
	rec = doReq(t, ch, http.MethodGet, "/api/core-config/versions?limit=abc", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 20, store.lastLimit)
}

func TestConfigHandler_CoreConfigInvalid(t *testing.T) {
	h, _ := newConfigHandlerForTest()
	ch := http.HandlerFunc(h.ServeCoreConfig)

	assert.Equal(t, http.StatusBadRequest, doReq(t, ch, http.MethodPut, "/api/core-config", `not-json`).Code)
	assert.Equal(t, http.StatusBadRequest, doReq(t, ch, http.MethodPut, "/api/core-config", `{"note":"没有 body"}`).Code)
	assert.Equal(t, http.StatusBadRequest, doReq(t, ch, http.MethodPut, "/api/core-config", `{"body":[1,2,3]}`).Code)
	assert.Equal(t, http.StatusBadRequest, doReq(t, ch, http.MethodPut, "/api/core-config", `{"body":"str"}`).Code)
	assert.Equal(t, http.StatusNotFound, doReq(t, ch, http.MethodGet, "/api/core-config/whatever", "").Code)
	assert.Equal(t, http.StatusMethodNotAllowed, doReq(t, ch, http.MethodDelete, "/api/core-config", "").Code)
	assert.Equal(t, http.StatusMethodNotAllowed, doReq(t, ch, http.MethodPost, "/api/core-config/versions", "").Code)
}

// ── Hub 事件广播 ─────────────────────────────────────────────────────────────

func TestHub_BroadcastEvent(t *testing.T) {
	hub := NewHub(nil)
	client := &Client{ID: "conn-1", Send: make(chan []byte, 4)}
	hub.connections["conn-1"] = client
	hub.Subscribe("ch1", "conn-1")

	hub.BroadcastEvent("ch1", []byte(`{"type":"agent_event","event":"thinking"}`))
	select {
	case msg := <-client.Send:
		assert.Equal(t, `{"type":"agent_event","event":"thinking"}`, string(msg))
	default:
		t.Fatal("expected event to be delivered to subscribed connection")
	}

	// 未订阅的频道：不会收到，也不应 panic
	hub.BroadcastEvent("other", []byte(`{}`))
	hub.BroadcastEvent("missing", []byte(`{}`))
	select {
	case msg := <-client.Send:
		t.Fatalf("unexpected event: %s", msg)
	default:
	}

	// 已订阅但连接不存在：跳过
	hub.Subscribe("ch2", "ghost-conn")
	hub.BroadcastEvent("ch2", []byte(`{}`))
}
