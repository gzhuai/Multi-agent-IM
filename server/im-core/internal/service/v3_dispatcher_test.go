package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/multi-agent-im/im-core/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ── 测试假实现 ────────────────────────────────────────────────────────────────

type fakeDispatchStore struct {
	info      *domain.ChannelRoutingInfo
	employees []domain.Employee
	settings  *domain.ConversationSettings
	messages  []domain.Message
	infoErr   error
}

func (f *fakeDispatchStore) GetChannelRoutingInfo(context.Context, string) (*domain.ChannelRoutingInfo, error) {
	if f.infoErr != nil {
		return nil, f.infoErr
	}
	return f.info, nil
}
func (f *fakeDispatchStore) ListEmployees(context.Context) ([]domain.Employee, error) {
	return f.employees, nil
}
func (f *fakeDispatchStore) GetChannelSettings(context.Context, string) (*domain.ConversationSettings, error) {
	return f.settings, nil
}
func (f *fakeDispatchStore) ListChannelMessages(context.Context, string, int) ([]domain.Message, error) {
	return f.messages, nil
}

type sendCall struct {
	platform  string
	placement map[string]any
	envelope  map[string]any
}

type fakeSender struct {
	calls []sendCall
	err   error
}

func (f *fakeSender) Send(_ context.Context, platform string, placement, envelope map[string]any) error {
	f.calls = append(f.calls, sendCall{platform, placement, envelope})
	return f.err
}

type fakeSink struct{ msgs []*domain.Message }

func (f *fakeSink) BroadcastMessage(m *domain.Message) { f.msgs = append(f.msgs, m) }

type fakeEventSink struct{ events []map[string]any }

func (f *fakeEventSink) BroadcastEvent(channelID string, payload []byte) {
	var m map[string]any
	if json.Unmarshal(payload, &m) == nil {
		m["_channel"] = channelID
		f.events = append(f.events, m)
	}
}

func plc(platform string) *domain.Placement {
	return &domain.Placement{
		ID: "plc_" + platform, Platform: platform, Endpoint: platform + "://local/x",
		Status: domain.PlacementActive, Channels: []string{"内部 IM"}, Config: map[string]any{},
	}
}

func dispatchEmployees() []domain.Employee {
	return []domain.Employee{
		{ID: "emp_cynthia", Name: "辛西亚", Role: "项目经理", Aliases: []string{"辛西亚", "cynthia"}, Platform: domain.PlatformLocalDev, Placement: plc(domain.PlatformLocalDev)},
		{ID: "emp_gates", Name: "盖茨", Role: "技术负责人", Aliases: []string{"盖茨", "gates"}, Platform: domain.PlatformOpenClaw, Placement: plc(domain.PlatformOpenClaw)},
		{ID: "emp_olivia", Name: "奥利维亚", Role: "营销文案", Aliases: []string{"奥利维亚", "olivia"}, Platform: domain.PlatformLocalDev, Placement: plc(domain.PlatformLocalDev)},
		{ID: "emp_stella", Name: "斯特拉", Role: "产品经理", Aliases: []string{"斯特拉", "stella"}, Platform: domain.PlatformLocalDev, Placement: plc(domain.PlatformLocalDev)},
		{ID: "emp_noplace", Name: "无安置", Role: "临时工", Aliases: []string{"无安置"}},
	}
}

func newDispatcherForTest() (*V3Dispatcher, *fakeDispatchStore, *fakeSender, *fakeSink, *fakeEventSink) {
	store := &fakeDispatchStore{
		info: &domain.ChannelRoutingInfo{
			ID: "g_album", Type: "group", OwnerID: "emp_cynthia",
			MemberEmployeeIDs: []string{"emp_cynthia", "emp_gates", "emp_olivia", "emp_stella", "emp_noplace"},
		},
		employees: dispatchEmployees(),
		settings: &domain.ConversationSettings{
			OwnerID:      "emp_cynthia",
			Announcement: domain.Announcement{Title: "绘本相册项目", Path: "docs/keepsake-album/README.md"},
		},
		messages: []domain.Message{
			{ID: "old1", ChannelID: "g_album", SenderType: "human", SenderName: "你", Content: "早上好", CreatedAt: time.Now().Add(-time.Minute)},
		},
	}
	sender := &fakeSender{}
	sink := &fakeSink{}
	events := &fakeEventSink{}
	d := NewV3Dispatcher(store, sender, sink, events)
	return d, store, sender, sink, events
}

func humanMsg(content string) *domain.Message {
	return &domain.Message{
		ID: "m_human", ChannelID: "g_album", SenderID: "u1", SenderType: "human",
		SenderName: "你", Content: content, CreatedAt: time.Now(),
	}
}

// ── 人类消息调度 ──────────────────────────────────────────────────────────────

func TestDispatchHumanMessage_AtMention(t *testing.T) {
	d, _, sender, sink, events := newDispatcherForTest()
	msg := humanMsg("@盖茨 看一下技术方案")

	plan := d.DispatchHumanMessage(context.Background(), msg)

	assert.Equal(t, ReasonMention, plan.Reason)
	assert.Contains(t, plan.RouteText, "盖茨")

	require.Len(t, sender.calls, 1)
	call := sender.calls[0]
	assert.Equal(t, domain.PlatformOpenClaw, call.platform)
	assert.Equal(t, "emp_gates", call.placement["agent_id"])
	assert.Equal(t, "盖茨", call.placement["agent_name"])

	env := call.envelope
	assert.Equal(t, "m_human", env["id"])
	assert.Equal(t, "g_album", env["channel_id"])
	assert.Equal(t, "group", env["channel_type"])
	to := env["to_employee"].(map[string]any)
	assert.Equal(t, "emp_gates", to["id"])
	assert.Equal(t, "技术负责人", to["role"])
	from := env["from"].(map[string]any)
	assert.Equal(t, "human", from["type"])
	assert.Equal(t, "u1", from["id"])
	assert.Equal(t, "mention", env["routing"].(map[string]any)["reason"])
	assert.Equal(t, "emp_cynthia", env["routing"].(map[string]any)["group_owner"])
	chain := env["chain"].(map[string]any)
	assert.NotEmpty(t, chain["id"])
	assert.Equal(t, 0, chain["depth"])
	assert.Equal(t, "", chain["from_employee_id"])

	ctxMap := env["context"].(map[string]any)
	ann := ctxMap["announcement"].(map[string]any)
	assert.Equal(t, "绘本相册项目", ann["title"])
	// 最近消息排除了当前触发消息本身
	recent := ctxMap["recent_messages"].([]map[string]any)
	require.Len(t, recent, 1)
	assert.Equal(t, "早上好", recent[0]["text"])

	assert.Empty(t, sink.msgs, "人类消息调度本身不发系统消息")
	require.Len(t, events.events, 1)
	ev := events.events[0]
	assert.Equal(t, "route_info", ev["type"])
	assert.Equal(t, "m_human", ev["message_id"])
	assert.Equal(t, "mention", ev["reason"])
	assert.Equal(t, []any{"emp_gates"}, ev["targets"])
}

func TestDispatchHumanMessage_OwnerFallback(t *testing.T) {
	d, _, sender, _, events := newDispatcherForTest()

	plan := d.DispatchHumanMessage(context.Background(), humanMsg("大家同步一下当前进度"))

	assert.Equal(t, ReasonOwnerFallback, plan.Reason)
	assert.Contains(t, plan.RouteText, "群主兜底")
	require.Len(t, sender.calls, 1)
	assert.Equal(t, "emp_cynthia", sender.calls[0].placement["agent_id"])
	assert.Equal(t, domain.PlatformLocalDev, sender.calls[0].platform)
	assert.Equal(t, "owner_fallback", sender.calls[0].envelope["routing"].(map[string]any)["reason"])
	require.Len(t, events.events, 1)
	assert.Equal(t, "owner_fallback", events.events[0]["reason"])
}

func TestDispatchHumanMessage_NoOwnerNoTargets(t *testing.T) {
	d, store, sender, _, events := newDispatcherForTest()
	store.info.OwnerID = ""

	plan := d.DispatchHumanMessage(context.Background(), humanMsg("大家同步一下"))
	assert.Equal(t, ReasonNone, plan.Reason)
	assert.Empty(t, sender.calls)
	require.Len(t, events.events, 1)
	assert.Equal(t, []any{}, events.events[0]["targets"])
}

func TestDispatchHumanMessage_IgnoresAgentSender(t *testing.T) {
	d, _, sender, _, events := newDispatcherForTest()
	msg := humanMsg("@盖茨 hi")
	msg.SenderType = "agent"
	msg.SenderID = "emp_cynthia"
	plan := d.DispatchHumanMessage(context.Background(), msg)
	assert.Equal(t, ReasonNone, plan.Reason)
	assert.Empty(t, sender.calls)
	assert.Empty(t, events.events)
}

func TestDispatchHumanMessage_SkipsEmployeeWithoutPlacement(t *testing.T) {
	d, _, sender, _, _ := newDispatcherForTest()
	plan := d.DispatchHumanMessage(context.Background(), humanMsg("@无安置 你好"))
	require.Len(t, plan.Targets, 1)
	assert.Equal(t, "emp_noplace", plan.Targets[0].EmployeeID)
	assert.Empty(t, sender.calls, "没有安置的员工无法下发，跳过")
}

func TestDispatchHumanMessage_ChannelNotFound(t *testing.T) {
	d, store, sender, _, events := newDispatcherForTest()
	store.info = nil
	plan := d.DispatchHumanMessage(context.Background(), humanMsg("@盖茨 hi"))
	assert.Equal(t, ReasonNone, plan.Reason)
	assert.Empty(t, sender.calls)
	assert.Empty(t, events.events)
}

func TestDispatchHumanMessage_StoreError(t *testing.T) {
	d, store, sender, _, _ := newDispatcherForTest()
	store.infoErr = errors.New("db down")
	plan := d.DispatchHumanMessage(context.Background(), humanMsg("@盖茨 hi"))
	assert.Equal(t, ReasonNone, plan.Reason)
	assert.Empty(t, sender.calls)
}

func TestDispatchHumanMessage_SenderErrorIsLoggedNotPanic(t *testing.T) {
	d, _, sender, _, _ := newDispatcherForTest()
	sender.err = errors.New("adapter host unreachable")
	plan := d.DispatchHumanMessage(context.Background(), humanMsg("@盖茨 hi"))
	assert.Equal(t, ReasonMention, plan.Reason)
	assert.Len(t, sender.calls, 1)
}

// ── 员工回复：接力 + 防环 ──────────────────────────────────────────────────────

// setupChain：人类消息走群主兜底 → 辛西亚被触发；返回 chainID。
func setupChain(t *testing.T, d *V3Dispatcher, sender *fakeSender) string {
	t.Helper()
	d.DispatchHumanMessage(context.Background(), humanMsg("大家同步一下当前进度"))
	require.Len(t, sender.calls, 1)
	chain := sender.calls[0].envelope["chain"].(map[string]any)
	chainID, _ := chain["id"].(string)
	require.NotEmpty(t, chainID)
	sender.calls = nil
	return chainID
}

func TestDispatchAgentMessage_Relay(t *testing.T) {
	d, _, sender, sink, _ := newDispatcherForTest()
	chainID := setupChain(t, d, sender)

	reply := &domain.Message{
		ID: "a1", ChannelID: "g_album", SenderID: "emp_cynthia", SenderType: "agent", SenderName: "辛西亚",
		Content: "收到，@盖茨 请继续推进。@奥利维亚 准备文案。", CreatedAt: time.Now(),
		Meta: &domain.MessageMeta{ChainID: chainID, Depth: 0},
	}
	d.DispatchAgentMessage(context.Background(), reply)

	require.Len(t, sender.calls, 2)
	first := sender.calls[0]
	assert.Equal(t, "emp_gates", first.placement["agent_id"])
	assert.Equal(t, domain.PlatformOpenClaw, first.platform)
	chain := first.envelope["chain"].(map[string]any)
	assert.Equal(t, chainID, chain["id"])
	assert.Equal(t, 1, chain["depth"])
	assert.Equal(t, "emp_cynthia", chain["from_employee_id"])
	assert.Equal(t, "relay", first.envelope["routing"].(map[string]any)["reason"])
	from := first.envelope["from"].(map[string]any)
	assert.Equal(t, "agent", from["type"])
	assert.Equal(t, "emp_cynthia", from["id"])

	second := sender.calls[1]
	assert.Equal(t, "emp_olivia", second.placement["agent_id"])
	assert.Equal(t, 1, second.envelope["chain"].(map[string]any)["depth"])
	assert.Empty(t, sink.msgs, "正常接力不产生系统消息")
}

func TestDispatchAgentMessage_VisitedEmployeeBlocked(t *testing.T) {
	d, _, sender, sink, _ := newDispatcherForTest()
	chainID := setupChain(t, d, sender)

	// 辛西亚 → 盖茨（depth 1，visited: cynthia, gates）
	d.DispatchAgentMessage(context.Background(), &domain.Message{
		ID: "a1", ChannelID: "g_album", SenderID: "emp_cynthia", SenderType: "agent",
		Content: "收到，@盖茨 请继续推进。",
		Meta:    &domain.MessageMeta{ChainID: chainID, Depth: 0},
	})
	require.Len(t, sender.calls, 1)
	sender.calls = nil

	// 盖茨的回复 @ 回辛西亚 → 已在 visited → 拦截
	d.DispatchAgentMessage(context.Background(), &domain.Message{
		ID: "a2", ChannelID: "g_album", SenderID: "emp_gates", SenderType: "agent",
		Content: "@辛西亚 已经同步过了",
		Meta:    &domain.MessageMeta{ChainID: chainID, Depth: 1, FromEmployeeID: "emp_cynthia"},
	})

	assert.Empty(t, sender.calls)
	require.Len(t, sink.msgs, 1)
	sys := sink.msgs[0]
	assert.Equal(t, "system", sys.SenderType)
	assert.Contains(t, sys.Content, "防环保护")
	assert.Contains(t, sys.Content, "辛西亚")
	require.NotNil(t, sys.Meta)
	assert.Equal(t, "blocked", sys.Meta.Chips[0].Type)
}

func TestDispatchAgentMessage_DepthLimitBlocked(t *testing.T) {
	d, _, sender, sink, _ := newDispatcherForTest()
	chainID := "chain-depth3"
	state := &ChainState{
		ID: chainID, Depth: 3,
		Visited: map[string]bool{"emp_cynthia": true, "emp_gates": true, "emp_olivia": true, "emp_stella": true},
		MaxHops: MaxRelayHops,
	}
	d.Chains().PutForTarget(chainID, "emp_stella", state)

	d.DispatchAgentMessage(context.Background(), &domain.Message{
		ID: "a3", ChannelID: "g_album", SenderID: "emp_stella", SenderType: "agent",
		Content: "@盖茨 再看看",
		Meta:    &domain.MessageMeta{ChainID: chainID, Depth: 3},
	})

	assert.Empty(t, sender.calls)
	require.Len(t, sink.msgs, 1)
	assert.Contains(t, sink.msgs[0].Content, "3/3")
	assert.Contains(t, sink.msgs[0].Content, "盖茨")
}

func TestDispatchAgentMessage_NoMetaStartsNewChain(t *testing.T) {
	d, _, sender, _, _ := newDispatcherForTest()
	d.DispatchAgentMessage(context.Background(), &domain.Message{
		ID: "a4", ChannelID: "g_album", SenderID: "emp_cynthia", SenderType: "agent",
		Content: "@盖茨 看一下",
	})
	require.Len(t, sender.calls, 1)
	chain := sender.calls[0].envelope["chain"].(map[string]any)
	assert.Equal(t, 1, chain["depth"])
	assert.Equal(t, "emp_cynthia", chain["from_employee_id"])
}

func TestDispatchAgentMessage_FallbackStateWhenRegistryMisses(t *testing.T) {
	d, _, sender, _, _ := newDispatcherForTest()
	// 注册表里没有这条链（如 im-core 重启）：仍按深度保护重建状态并允许下一跳
	d.DispatchAgentMessage(context.Background(), &domain.Message{
		ID: "a5", ChannelID: "g_album", SenderID: "emp_cynthia", SenderType: "agent",
		Content: "@盖茨 看一下",
		Meta:    &domain.MessageMeta{ChainID: "chain-unknown", Depth: 0},
	})
	require.Len(t, sender.calls, 1)
	chain := sender.calls[0].envelope["chain"].(map[string]any)
	assert.Equal(t, "chain-unknown", chain["id"])
	assert.Equal(t, 1, chain["depth"])
}

func TestDispatchAgentMessage_NoMentionDoesNothing(t *testing.T) {
	d, _, sender, sink, _ := newDispatcherForTest()
	d.DispatchAgentMessage(context.Background(), &domain.Message{
		ID: "a6", ChannelID: "g_album", SenderID: "emp_cynthia", SenderType: "agent",
		Content: "好的，都处理完了。",
	})
	assert.Empty(t, sender.calls)
	assert.Empty(t, sink.msgs)
}

func TestDispatchAgentMessage_IgnoresHumanMessage(t *testing.T) {
	d, _, sender, _, _ := newDispatcherForTest()
	d.DispatchAgentMessage(context.Background(), humanMsg("@盖茨 hi"))
	assert.Empty(t, sender.calls)
}

// ── 督促下发 ──────────────────────────────────────────────────────────────────

func TestDispatchNudge(t *testing.T) {
	d, _, sender, sink, _ := newDispatcherForTest()

	err := d.DispatchNudge(context.Background(), "g_album", "emp_cynthia", 2)
	require.NoError(t, err)

	require.Len(t, sender.calls, 1)
	call := sender.calls[0]
	assert.Equal(t, "emp_cynthia", call.placement["agent_id"])
	assert.Equal(t, domain.PlatformLocalDev, call.platform)
	env := call.envelope
	assert.Equal(t, "nudge", env["routing"].(map[string]any)["reason"])
	assert.Equal(t, "system", env["from"].(map[string]any)["type"])
	assert.Contains(t, env["content"].(map[string]any)["text"], "督促巡检")
	chain := env["chain"].(map[string]any)
	assert.Equal(t, 0, chain["depth"])

	require.Len(t, sink.msgs, 1)
	assert.Contains(t, sink.msgs[0].Content, "督促巡检 #2")
	assert.Contains(t, sink.msgs[0].Content, "辛西亚")
	assert.Equal(t, "nudge", sink.msgs[0].Meta.Chips[0].Type)
}

func TestDispatchNudge_Errors(t *testing.T) {
	d, store, sender, _, _ := newDispatcherForTest()

	err := d.DispatchNudge(context.Background(), "g_album", "emp_noplace", 1)
	assert.Error(t, err, "群主没有安置 → 报错")

	store.info = nil
	err = d.DispatchNudge(context.Background(), "g_missing", "emp_cynthia", 1)
	assert.True(t, errors.Is(err, ErrChannelNotFound))
	assert.Empty(t, sender.calls)
}

// ── 纯函数：信封构建 ──────────────────────────────────────────────────────────

func TestBuildDispatchEnvelope_Fields(t *testing.T) {
	created := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	msg := &domain.Message{
		ID: "m1", ChannelID: "g1", SenderID: "u1", SenderType: "human", SenderName: "你",
		Content: "hi @盖茨", CreatedAt: created,
	}
	target := &domain.Employee{ID: "emp_gates", Name: "盖茨", Role: "技术负责人", Platform: domain.PlatformOpenClaw, Soul: "技术洁癖：先给方案再给风险"}
	chain := &ChainState{ID: "chain-1", Depth: 2, Visited: map[string]bool{}}
	recent := []domain.Message{
		{ID: "old", SenderType: "agent", SenderID: "e0", SenderName: "辛西亚", Content: "早"},
		{ID: "m1", SenderType: "human", SenderID: "u1", SenderName: "你", Content: "hi @盖茨"}, // 触发消息自身，应被排除
		{ID: "empty", SenderType: "human", SenderID: "u1", Content: "   "},
	}
	env := BuildDispatchEnvelope(EnvelopeOptions{
		Message: msg, ChannelType: "group", Target: target, OwnerID: "emp_cynthia",
		Reason: ReasonRelay, Announcement: domain.Announcement{Title: "T", Path: "docs/x.md"},
		Recent: recent, Chain: chain, FromEmployeeID: "emp_x", Limit: 5,
	})

	assert.Equal(t, "m1", env["id"])
	assert.Equal(t, "g1", env["channel_id"])
	assert.Equal(t, "group", env["channel_type"])
	assert.Equal(t, created.Format(time.RFC3339), env["created_at"])

	to := env["to_employee"].(map[string]any)
	assert.Equal(t, "emp_gates", to["id"])
	assert.Equal(t, "盖茨", to["name"])
	assert.Equal(t, "技术负责人", to["role"])
	assert.Equal(t, "openclaw", to["platform"])
	assert.Equal(t, "技术洁癖：先给方案再给风险", to["soul"])

	from := env["from"].(map[string]any)
	assert.Equal(t, "human", from["type"])
	assert.Equal(t, "u1", from["id"])
	assert.Equal(t, "你", from["name"])

	assert.Equal(t, []string{"emp_gates"}, env["mentions"])
	assert.Equal(t, map[string]any{"type": "text", "text": "hi @盖茨"}, env["content"])
	routing := env["routing"].(map[string]any)
	assert.Equal(t, "relay", routing["reason"])
	assert.Equal(t, "emp_cynthia", routing["group_owner"])

	ctxMap := env["context"].(map[string]any)
	assert.Equal(t, map[string]any{"title": "T", "path": "docs/x.md"}, ctxMap["announcement"])
	recentOut := ctxMap["recent_messages"].([]map[string]any)
	require.Len(t, recentOut, 1, "触发消息与空消息应被排除")
	assert.Equal(t, "辛西亚", recentOut[0]["from"])
	assert.Equal(t, "早", recentOut[0]["text"])

	chainOut := env["chain"].(map[string]any)
	assert.Equal(t, "chain-1", chainOut["id"])
	assert.Equal(t, 2, chainOut["depth"])
	assert.Equal(t, "emp_x", chainOut["from_employee_id"])
}

func TestBuildDispatchEnvelope_Documents(t *testing.T) {
	env := BuildDispatchEnvelope(EnvelopeOptions{
		ChannelType: "group",
		Documents: []domain.ChannelDocument{
			{Name: "PRD.md", Content: "# PRD 内容"},
			{Name: "方案.md", Content: "方案内容"},
		},
	})
	ctxMap := env["context"].(map[string]any)
	docs := ctxMap["documents"].([]map[string]any)
	require.Len(t, docs, 2)
	assert.Equal(t, "PRD.md", docs[0]["name"])
	assert.Equal(t, "# PRD 内容", docs[0]["content"])
	// 空文档集合仍返回空数组
	env2 := BuildDispatchEnvelope(EnvelopeOptions{ChannelType: "group"})
	docs2 := env2["context"].(map[string]any)["documents"].([]map[string]any)
	assert.Len(t, docs2, 0)

	// 超长内容按单文档上限截断
	long := make([]rune, 5000)
	for i := range long {
		long[i] = '字'
	}
	env3 := BuildDispatchEnvelope(EnvelopeOptions{ChannelType: "group", Documents: []domain.ChannelDocument{{Name: "long.md", Content: string(long)}}})
	d3 := env3["context"].(map[string]any)["documents"].([]map[string]any)
	c3 := []rune(d3[0]["content"].(string))
	assert.LessOrEqual(t, len(c3), 2001)
}

func TestBuildDispatchEnvelope_NilMessageSafe(t *testing.T) {
	env := BuildDispatchEnvelope(EnvelopeOptions{ChannelType: "group"})
	assert.Equal(t, "", env["channel_id"])
	assert.Equal(t, map[string]any{}, env["to_employee"])
	assert.NotContains(t, env, "chain")
	assert.Equal(t, map[string]any{"type": "text", "text": ""}, env["content"])
}

// ── HTTPAdapterSender ─────────────────────────────────────────────────────────

func TestHTTPAdapterSender_Success(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"dispatched":true}`))
	}))
	defer srv.Close()

	sender := NewHTTPAdapterSender(srv.URL)
	err := sender.Send(context.Background(), "local_dev",
		map[string]any{"agent_id": "e1"},
		map[string]any{"channel_id": "c1"})
	require.NoError(t, err)

	assert.Equal(t, "/adapters/local_dev/send", gotPath)
	placement := gotBody["placement"].(map[string]any)
	envelope := gotBody["envelope"].(map[string]any)
	assert.Equal(t, "e1", placement["agent_id"])
	assert.Equal(t, "c1", envelope["channel_id"])
}

func TestHTTPAdapterSender_ErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"openclaw unavailable"}`))
	}))
	defer srv.Close()

	sender := NewHTTPAdapterSender(srv.URL)
	err := sender.Send(context.Background(), "openclaw", map[string]any{}, map[string]any{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "503")
	assert.Contains(t, err.Error(), "unavailable")
}

func TestHTTPAdapterSender_Unreachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close() // 立即关闭 → 连接失败

	sender := NewHTTPAdapterSender(url)
	err := sender.Send(context.Background(), "local_dev", map[string]any{}, map[string]any{})
	require.Error(t, err)
	assert.True(t, strings.Contains(err.Error(), "unreachable") || strings.Contains(err.Error(), "connect"))
}

// ── ChainRegistry.GetForTarget / PutForTarget ─────────────────────────────────

func TestChainRegistry_PutGetForTarget(t *testing.T) {
	reg := NewChainRegistry()
	root := NewChain("emp_cynthia")
	gates := root.ForTarget("emp_gates")
	olivia := root.ForTarget("emp_olivia")
	reg.PutForTarget(root.ID, "emp_cynthia", root)
	reg.PutForTarget(root.ID, "emp_gates", gates)
	reg.PutForTarget(root.ID, "emp_olivia", olivia)

	got, ok := reg.GetForTarget(root.ID, "emp_gates")
	require.True(t, ok)
	assert.Equal(t, 1, got.Depth)
	assert.True(t, got.Visited["emp_gates"])

	_, ok = reg.GetForTarget(root.ID, "emp_nobody")
	assert.False(t, ok)
	_, ok = reg.GetForTarget("chain-missing", "emp_gates")
	assert.False(t, ok)

	// 空参数被忽略
	reg.PutForTarget("", "x", root)
	reg.PutForTarget(root.ID, "", root)
	reg.PutForTarget(root.ID, "y", nil)
	_, ok = reg.GetForTarget(root.ID, "y")
	assert.False(t, ok)
}
