package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/multi-agent-im/im-core/internal/domain"
	"github.com/multi-agent-im/im-core/internal/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ── 测试用内存实现 ────────────────────────────────────────────────────────────

type hEmpStore struct {
	employees map[string]*domain.Employee
	order     []string
	touched   []string
	offlined  []string
}

func newHEmpStore() *hEmpStore {
	return &hEmpStore{employees: map[string]*domain.Employee{}}
}
func (f *hEmpStore) ListEmployees(context.Context) ([]domain.Employee, error) {
	out := make([]domain.Employee, 0, len(f.order))
	for _, id := range f.order {
		out = append(out, *f.employees[id])
	}
	return out, nil
}
func (f *hEmpStore) GetEmployee(_ context.Context, id string) (*domain.Employee, error) {
	e, ok := f.employees[id]
	if !ok {
		return nil, nil
	}
	cp := *e
	return &cp, nil
}
func (f *hEmpStore) CreateEmployee(_ context.Context, e *domain.Employee) error {
	cp := *e
	f.employees[e.ID] = &cp
	f.order = append(f.order, e.ID)
	return nil
}
func (f *hEmpStore) UpdateEmployee(_ context.Context, e *domain.Employee) error {
	cp := *e
	f.employees[e.ID] = &cp
	return nil
}
func (f *hEmpStore) UpdatePlacement(_ context.Context, agentID string, p *domain.Placement) error {
	if e, ok := f.employees[agentID]; ok && e.Placement != nil && p != nil {
		cp := *p
		e.Placement = &cp
	}
	return nil
}

func (f *hEmpStore) TouchPlacement(_ context.Context, agentID string, _ time.Time) error {
	f.touched = append(f.touched, agentID)
	return nil
}
func (f *hEmpStore) OfflineEmployee(_ context.Context, agentID string) error {
	f.offlined = append(f.offlined, agentID)
	return nil
}

type hMemberAdder struct{ calls [][2]string }

func (f *hMemberAdder) AddChannelMember(_ context.Context, channelID, memberID, memberType, role string) error {
	f.calls = append(f.calls, [2]string{channelID, memberID})
	return nil
}

type hConvStore struct {
	settings        map[string]*domain.ConversationSettings
	names           map[string]string
	messages        map[string][]domain.Message
	archives        map[string]*domain.Archive
	nudgeDispatches []string
}

// 以下两个方法让 hConvStore 同时满足 service.NudgeStore
func (f *hConvStore) ListDueNudges(_ context.Context, now time.Time) ([]domain.NudgeTarget, error) {
	var out []domain.NudgeTarget
	for id, st := range f.settings {
		if !st.NudgeEnabled || st.OwnerID == "" {
			continue
		}
		interval := st.NudgeInterval
		if interval <= 0 {
			interval = 30
		}
		due := st.NudgeLastRun == nil || now.Sub(*st.NudgeLastRun) >= time.Duration(interval)*time.Second
		if due {
			out = append(out, domain.NudgeTarget{ChannelID: id, OwnerID: st.OwnerID, IntervalSeconds: interval, Checks: st.NudgeChecks})
		}
	}
	return out, nil
}
func (f *hConvStore) RecordNudgeRun(_ context.Context, channelID string, at time.Time) (int, error) {
	st, ok := f.settings[channelID]
	if !ok {
		return 0, errors.New("channel not found")
	}
	st.NudgeChecks++
	t := at
	st.NudgeLastRun = &t
	return st.NudgeChecks, nil
}

func newHConvStore() *hConvStore {
	return &hConvStore{
		settings: map[string]*domain.ConversationSettings{},
		names:    map[string]string{},
		messages: map[string][]domain.Message{},
		archives: map[string]*domain.Archive{},
	}
}
func (f *hConvStore) GetChannelSettings(_ context.Context, id string) (*domain.ConversationSettings, error) {
	st, ok := f.settings[id]
	if !ok {
		return nil, nil
	}
	cp := *st
	return &cp, nil
}
func (f *hConvStore) UpdateChannelSettings(_ context.Context, id string, st *domain.ConversationSettings) error {
	cp := *st
	f.settings[id] = &cp
	return nil
}
func (f *hConvStore) GetChannelName(_ context.Context, id string) (string, error) {
	return f.names[id], nil
}
func (f *hConvStore) ListChannelMessages(_ context.Context, id string, _ int) ([]domain.Message, error) {
	return append([]domain.Message(nil), f.messages[id]...), nil
}
func (f *hConvStore) DeleteChannelMessages(_ context.Context, id string) error {
	delete(f.messages, id)
	return nil
}
func (f *hConvStore) CreateArchive(_ context.Context, a *domain.Archive) error {
	cp := *a
	f.archives[a.ID] = &cp
	return nil
}
func (f *hConvStore) ListArchives(_ context.Context, channelID string) ([]domain.Archive, error) {
	var out []domain.Archive
	for _, a := range f.archives {
		if a.ChannelID == channelID {
			cp := *a
			cp.Markdown = ""
			out = append(out, cp)
		}
	}
	return out, nil
}
func (f *hConvStore) GetArchive(_ context.Context, id string) (*domain.Archive, error) {
	a, ok := f.archives[id]
	if !ok {
		return nil, nil
	}
	cp := *a
	return &cp, nil
}

func doReq(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var buf *bytes.Buffer
	if body == "" {
		buf = bytes.NewBuffer(nil)
	} else {
		buf = bytes.NewBufferString(body)
	}
	req := httptest.NewRequest(method, path, buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeJSON(t *testing.T, rec *httptest.ResponseRecorder) map[string]interface{} {
	t.Helper()
	var m map[string]interface{}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &m), "body=%s", rec.Body.String())
	return m
}

// ── EmployeeHandler ──────────────────────────────────────────────────────────

func newEmployeeHandlerForTest() (*EmployeeHandler, *hEmpStore, *hMemberAdder) {
	store := newHEmpStore()
	adder := &hMemberAdder{}
	svc := service.NewEmployeeService(store, adder)
	return NewEmployeeHandler(svc), store, adder
}

func TestEmployeeHandler_CRUDFlow(t *testing.T) {
	h, store, adder := newEmployeeHandlerForTest()

	// 空列表
	rec := doReq(t, h, http.MethodGet, "/api/employees", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var listResp struct {
		Employees []domain.Employee `json:"employees"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &listResp))
	assert.Empty(t, listResp.Employees)

	// 创建（带 channel_id 拉群）
	rec = doReq(t, h, http.MethodPost, "/api/employees",
		`{"name":"莉莉","role":"视觉设计师","team":"设计团队","platform":"openclaw","tags":["设计"],"channel_id":"ch1"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var emp domain.Employee
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &emp))
	assert.NotEmpty(t, emp.ID)
	assert.Equal(t, "莉莉", emp.Name)
	assert.True(t, strings.HasPrefix(emp.Placement.Endpoint, "openclaw://local/agent-"))
	assert.Equal(t, "🦞", emp.AvatarEmoji)
	require.Len(t, adder.calls, 1)
	assert.Equal(t, [2]string{"ch1", emp.ID}, adder.calls[0])

	// 列表
	rec = doReq(t, h, http.MethodGet, "/api/employees", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &listResp))
	require.Len(t, listResp.Employees, 1)
	assert.Equal(t, "莉莉", listResp.Employees[0].Name)

	// 单个
	rec = doReq(t, h, http.MethodGet, "/api/employees/"+emp.ID, "")
	require.Equal(t, http.StatusOK, rec.Code)

	// 局部更新
	rec = doReq(t, h, http.MethodPatch, "/api/employees/"+emp.ID, `{"role":"高级视觉设计师","soul":"细节控"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var updated domain.Employee
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &updated))
	assert.Equal(t, "高级视觉设计师", updated.Role)
	assert.Equal(t, "细节控", updated.Soul)
	assert.Equal(t, "莉莉", updated.Name, "未给出的字段应保持不变")

	// 重新安置
	rec = doReq(t, h, http.MethodPost, "/api/employees/"+emp.ID+"/redeploy", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, []string{emp.ID}, store.touched)

	// 下线
	rec = doReq(t, h, http.MethodDelete, "/api/employees/"+emp.ID, "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, []string{emp.ID}, store.offlined)
}

func TestEmployeeHandler_Errors(t *testing.T) {
	h, _, _ := newEmployeeHandlerForTest()

	assert.Equal(t, http.StatusBadRequest, doReq(t, h, http.MethodPost, "/api/employees", `not-json`).Code)
	assert.Equal(t, http.StatusBadRequest, doReq(t, h, http.MethodPost, "/api/employees", `{"name":"  "}`).Code)
	assert.Equal(t, http.StatusBadRequest, doReq(t, h, http.MethodPost, "/api/employees", `{"name":"X","platform":"nope"}`).Code)
	assert.Equal(t, http.StatusMethodNotAllowed, doReq(t, h, http.MethodPut, "/api/employees", `{}`).Code)
	assert.Equal(t, http.StatusNotFound, doReq(t, h, http.MethodGet, "/api/employees/missing", "").Code)
	assert.Equal(t, http.StatusNotFound, doReq(t, h, http.MethodPatch, "/api/employees/missing", `{"role":"x"}`).Code)
	assert.Equal(t, http.StatusNotFound, doReq(t, h, http.MethodDelete, "/api/employees/missing", "").Code)
	assert.Equal(t, http.StatusNotFound, doReq(t, h, http.MethodPost, "/api/employees/missing/redeploy", "").Code)
	assert.Equal(t, http.StatusNotFound, doReq(t, h, http.MethodGet, "/api/employees/a/b", "").Code)
	assert.Equal(t, http.StatusMethodNotAllowed, doReq(t, h, http.MethodGet, "/api/employees/abc/redeploy", "").Code)
}

func TestEmployeeHandler_ClaudeCodeWorker(t *testing.T) {
	h, _, _ := newEmployeeHandlerForTest()
	rec := doReq(t, h, http.MethodPost, "/api/employees",
		`{"name":"Claude Code","platform":"claude_code","aliases":["claude code","claudecode"],"placement":{"workspace":"D:/ws"}}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var emp domain.Employee
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &emp))
	assert.True(t, emp.IsRealWorker)
	assert.Equal(t, "cli://local/claude-code", emp.Placement.Endpoint)
	assert.Equal(t, "D:/ws", emp.Placement.Workspace)
}

// ── ConversationV3Handler ────────────────────────────────────────────────────

func newConvHandlerForTest() (*ConversationV3Handler, *hConvStore) {
	store := newHConvStore()
	store.settings["ch1"] = &domain.ConversationSettings{OwnerID: "emp_cynthia", ContextTokens: 18400, ContextLimit: 200000, NudgeInterval: 30}
	store.names["ch1"] = "绘本相册项目"
	store.messages["ch1"] = []domain.Message{
		{ID: "m1", ChannelID: "ch1", SenderType: "human", SenderName: "你", Content: "早上好", CreatedAt: time.Now()},
		{ID: "m2", ChannelID: "ch1", SenderType: "agent", SenderID: "emp_cynthia", SenderName: "辛西亚", Content: "收到，我来牵头。", CreatedAt: time.Now()},
	}
	sched := service.NewNudgeScheduler(store, service.NudgeDispatcherFunc(
		func(_ context.Context, channelID, ownerID string, checks int) error {
			store.nudgeDispatches = append(store.nudgeDispatches, channelID+":"+ownerID)
			return nil
		}))
	return NewConversationV3Handler(service.NewConversationV3Service(store), sched), store
}

type fakeWrapUp struct {
	channels []string
	err      error
}

func (f *fakeWrapUp) DispatchWrapUp(_ context.Context, channelID string) error {
	f.channels = append(f.channels, channelID)
	return f.err
}

func TestConversationV3Handler_WrapUp(t *testing.T) {
	store := newHConvStore()
	store.settings["ch1"] = &domain.ConversationSettings{OwnerID: "emp_cynthia"}
	w := &fakeWrapUp{}
	h := NewConversationV3Handler(service.NewConversationV3Service(store), nil, w)

	rec := doReq(t, h, http.MethodPost, "/api/conversations/ch1/wrapup", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []string{"ch1"}, w.channels)
	m := decodeJSON(t, rec)
	assert.Equal(t, true, m["ok"])
	assert.Contains(t, m["message"], "结项汇报")

	// 群主忙 → 409
	w.err = service.ErrEmployeeBusy
	assert.Equal(t, http.StatusConflict, doReq(t, h, http.MethodPost, "/api/conversations/ch1/wrapup", "").Code)
	// 未配置 → 503
	h2 := NewConversationV3Handler(service.NewConversationV3Service(store), nil)
	assert.Equal(t, http.StatusServiceUnavailable, doReq(t, h2, http.MethodPost, "/api/conversations/ch1/wrapup", "").Code)
	// 方法不允许
	assert.Equal(t, http.StatusMethodNotAllowed, doReq(t, h, http.MethodGet, "/api/conversations/ch1/wrapup", "").Code)
}

func TestConversationV3Handler_Nudge(t *testing.T) {
	h, store := newConvHandlerForTest()

	rec := doReq(t, h, http.MethodGet, "/api/conversations/ch1/nudge", "")
	require.Equal(t, http.StatusOK, rec.Code)
	m := decodeJSON(t, rec)
	assert.Equal(t, false, m["nudge_enabled"])

	rec = doReq(t, h, http.MethodPatch, "/api/conversations/ch1/nudge", `{"enabled":true,"interval":60}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	m = decodeJSON(t, rec)
	assert.Equal(t, true, m["nudge_enabled"])
	assert.Equal(t, float64(60), m["nudge_interval"])
	assert.NotNil(t, m["nudge_last_run"])
	assert.Equal(t, true, store.settings["ch1"].NudgeEnabled)

	// 非法间隔
	assert.Equal(t, http.StatusBadRequest, doReq(t, h, http.MethodPatch, "/api/conversations/ch1/nudge", `{"interval":0}`).Code)
	// 非法 body
	assert.Equal(t, http.StatusBadRequest, doReq(t, h, http.MethodPatch, "/api/conversations/ch1/nudge", `xx`).Code)
	// 方法不允许
	assert.Equal(t, http.StatusMethodNotAllowed, doReq(t, h, http.MethodDelete, "/api/conversations/ch1/nudge", "").Code)
	// 频道不存在
	assert.Equal(t, http.StatusNotFound, doReq(t, h, http.MethodGet, "/api/conversations/missing/nudge", "").Code)
}

func TestConversationV3Handler_ContextAndArchives(t *testing.T) {
	h, store := newConvHandlerForTest()

	// 压缩
	rec := doReq(t, h, http.MethodPost, "/api/conversations/ch1/context/compress", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	m := decodeJSON(t, rec)
	assert.Equal(t, "compress", m["op"])
	assert.Equal(t, float64(18400), m["tokens_before"])
	assert.Equal(t, float64(9200), m["tokens_after"])
	assert.Equal(t, 9200, store.settings["ch1"].ContextTokens)

	// 归档
	rec = doReq(t, h, http.MethodPost, "/api/conversations/ch1/context/archive", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	m = decodeJSON(t, rec)
	assert.Equal(t, "archive", m["op"])
	assert.Equal(t, float64(0), m["tokens_after"])
	arc, ok := m["archive"].(map[string]interface{})
	require.True(t, ok, "应返回 archive 对象")
	name, _ := arc["name"].(string)
	assert.True(t, strings.HasPrefix(name, "绘本相册项目_"), name)
	assert.True(t, strings.HasSuffix(name, ".md"), name)
	md, _ := arc["markdown"].(string)
	assert.Contains(t, md, "会话归档")
	assert.Contains(t, md, "辛西亚（AI 员工）")
	assert.Empty(t, store.messages["ch1"], "归档后消息清空")

	// 归档列表（不含正文）
	rec = doReq(t, h, http.MethodGet, "/api/conversations/ch1/archives", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var listResp struct {
		Archives []domain.Archive `json:"archives"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &listResp))
	require.Len(t, listResp.Archives, 1)
	assert.Equal(t, name, listResp.Archives[0].Name)
	assert.Empty(t, listResp.Archives[0].Markdown)

	// 单条归档（含 markdown）—— 走独立的 /api/archives 路由
	arcH := http.HandlerFunc(h.ServeArchiveHTTP)
	arcID := arc["id"].(string)
	rec = doReq(t, arcH, http.MethodGet, "/api/archives/"+arcID, "")
	require.Equal(t, http.StatusOK, rec.Code)
	var got domain.Archive
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	assert.Equal(t, name, got.Name)
	assert.Contains(t, got.Markdown, "会话归档")

	// 不存在的归档 / 缺少 id
	assert.Equal(t, http.StatusNotFound, doReq(t, arcH, http.MethodGet, "/api/archives/nope", "").Code)
	assert.Equal(t, http.StatusNotFound, doReq(t, arcH, http.MethodGet, "/api/archives/", "").Code)
	assert.Equal(t, http.StatusMethodNotAllowed, doReq(t, arcH, http.MethodPost, "/api/archives/"+arcID, "").Code)
	assert.Equal(t, http.StatusNotFound, doReq(t, arcH, http.MethodGet, "/api/archives/a/b", "").Code)

	// 未知上下文操作
	assert.Equal(t, http.StatusBadRequest, doReq(t, h, http.MethodPost, "/api/conversations/ch1/context/explode", "").Code)
	// 方法不允许 / 缺 op / 缺 id
	assert.Equal(t, http.StatusMethodNotAllowed, doReq(t, h, http.MethodGet, "/api/conversations/ch1/context/compress", "").Code)
	assert.Equal(t, http.StatusNotFound, doReq(t, h, http.MethodPost, "/api/conversations/ch1/context", "").Code)
	assert.Equal(t, http.StatusMethodNotAllowed, doReq(t, h, http.MethodGet, "/api/conversations/ch1", "").Code)
	// 频道不存在
	assert.Equal(t, http.StatusNotFound, doReq(t, h, http.MethodPost, "/api/conversations/missing/context/compress", "").Code)
	// 未知子路径
	assert.Equal(t, http.StatusNotFound, doReq(t, h, http.MethodGet, "/api/conversations/ch1/whatever", "").Code)
}

func TestConversationV3Handler_ContextReset(t *testing.T) {
	h, store := newConvHandlerForTest()
	rec := doReq(t, h, http.MethodPost, "/api/conversations/ch1/context/reset", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	m := decodeJSON(t, rec)
	assert.Equal(t, "reset", m["op"])
	assert.Equal(t, float64(0), m["tokens_after"])
	assert.Nil(t, m["archive"])
	assert.Empty(t, store.messages["ch1"])
}

// 编译期断言：fake 实现满足 service 接口
var (
	_ service.EmployeeStore     = (*hEmpStore)(nil)
	_ service.MemberAdder       = (*hMemberAdder)(nil)
	_ service.ConversationStore = (*hConvStore)(nil)
	_ error                     = errors.New("")
)

func TestConversationV3Handler_UpdateSettings(t *testing.T) {
	h, store := newConvHandlerForTest()

	rec := doReq(t, h, http.MethodPatch, "/api/conversations/ch1",
		`{"owner_id":"emp_gates","announcement":{"title":"新公告","path":"docs/x.md"}}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	m := decodeJSON(t, rec)
	assert.Equal(t, "emp_gates", m["owner_id"])
	ann := m["announcement"].(map[string]any)
	assert.Equal(t, "新公告", ann["title"])
	assert.Equal(t, "docs/x.md", ann["path"])
	assert.Equal(t, "emp_gates", store.settings["ch1"].OwnerID)
	assert.Equal(t, "新公告", store.settings["ch1"].Announcement.Title)

	// 只改公告，群主保持不变
	rec = doReq(t, h, http.MethodPatch, "/api/conversations/ch1", `{"announcement":{"title":"再改"}}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "emp_gates", store.settings["ch1"].OwnerID)
	assert.Equal(t, "再改", store.settings["ch1"].Announcement.Title)

	// 非法 body / 频道不存在
	assert.Equal(t, http.StatusBadRequest, doReq(t, h, http.MethodPatch, "/api/conversations/ch1", `xx`).Code)
	assert.Equal(t, http.StatusNotFound, doReq(t, h, http.MethodPatch, "/api/conversations/missing", `{"owner_id":"e"}`).Code)
}
