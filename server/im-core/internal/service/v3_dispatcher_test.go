package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/multi-agent-im/im-core/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ── 测试假实现 ────────────────────────────────────────────────────────────────

type fakeDispatchStore struct {
	info         *domain.ChannelRoutingInfo
	employees    []domain.Employee
	settings     *domain.ConversationSettings
	messages     []domain.Message
	infoErr      error
	nudgeEnabled bool
	nudgeStopped []string
}

// AutoStopNudge 模拟「群主结项汇报 → 自动关闭督促」。仅当 nudgeEnabled 为真时返回 true。
func (f *fakeDispatchStore) AutoStopNudge(_ context.Context, channelID string) (bool, error) {
	if !f.nudgeEnabled {
		return false, nil
	}
	f.nudgeEnabled = false
	f.nudgeStopped = append(f.nudgeStopped, channelID)
	return true, nil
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
	mu      sync.Mutex
	calls   []sendCall
	err     error
	block   chan struct{} // 非 nil 时 Send 会阻塞直到 close（用于验证并发/占用）
	started chan string   // 非 nil 时在阻塞前把 agent_id 发进来
}

func (f *fakeSender) Send(_ context.Context, platform string, placement, envelope map[string]any) error {
	f.mu.Lock()
	f.calls = append(f.calls, sendCall{platform, placement, envelope})
	block, started := f.block, f.started
	f.mu.Unlock()
	if block != nil {
		if started != nil {
			id, _ := placement["agent_id"].(string)
			started <- id
		}
		<-block
	}
	return f.err
}

// snapshot 返回当前调用列表（并发安全副本）。
func (f *fakeSender) snapshot() []sendCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]sendCall, len(f.calls))
	copy(out, f.calls)
	return out
}

// reset 清空调用记录（并发安全）。
func (f *fakeSender) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = nil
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

func TestDispatchHumanMessage_IgnoresSystemSender(t *testing.T) {
	d, _, sender, _, _ := newDispatcherForTest()
	// 系统提示（督促 chip / 防环拦截提示）不是人类消息：不能走「未 @ → 群主兜底」把群主再唤醒一遍
	sysMsg := &domain.Message{
		ID: "sys1", ChannelID: "g_album", SenderID: systemSenderID, SenderType: "system",
		SenderName: "系统", Content: "⛔ 防环保护：接力深度已达上限 8/8，未继续触发 盖茨", CreatedAt: time.Now(),
	}
	plan := d.DispatchHumanMessage(context.Background(), sysMsg)
	assert.Equal(t, ReasonNone, plan.Reason)
	assert.Empty(t, plan.Targets)
	assert.Empty(t, sender.calls)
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

func TestDispatchHumanMessage_MultipleTargetsRunConcurrently(t *testing.T) {
	d, _, sender, _, _ := newDispatcherForTest()
	sender.block = make(chan struct{})
	sender.started = make(chan string, 2)

	done := make(chan struct{})
	go func() {
		d.DispatchHumanMessage(context.Background(), humanMsg("@盖茨 @奥利维亚 你们两个并行处理"))
		close(done)
	}()

	// 两个目标都必须在第一个结束前开始执行（并发而非串行）
	got := map[string]bool{}
	for i := 0; i < 2; i++ {
		select {
		case id := <-sender.started:
			got[id] = true
		case <-time.After(2 * time.Second):
			t.Fatalf("多目标未并发触发，已启动：%v", got)
		}
	}
	assert.True(t, got["emp_gates"] && got["emp_olivia"])
	close(sender.block)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("DispatchHumanMessage 未返回")
	}
}

func TestDispatchNudge_SkipsWhileOwnerBusy(t *testing.T) {
	d, _, sender, sink, _ := newDispatcherForTest()
	sender.block = make(chan struct{})
	sender.started = make(chan string, 1)

	done := make(chan struct{})
	go func() {
		d.DispatchHumanMessage(context.Background(), humanMsg("@辛西亚 先处理这个长任务"))
		close(done)
	}()
	select {
	case <-sender.started:
	case <-time.After(2 * time.Second):
		t.Fatal("群主任务未开始")
	}

	// 群主正在执行时督促巡检到来 → 本次跳过，不能排队叠任务
	err := d.DispatchNudge(context.Background(), "g_album", "emp_cynthia", 5)
	require.NoError(t, err)
	require.Len(t, sender.calls, 1, "忙碌的群主不应收到第二个任务")
	require.Len(t, sink.msgs, 1)
	assert.Contains(t, sink.msgs[0].Content, "跳过")
	assert.Contains(t, sink.msgs[0].Content, "正在执行")

	close(sender.block)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("长任务未结束")
	}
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
	sender.reset()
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
	calls := sender.snapshot()
	sort.Slice(calls, func(i, j int) bool {
		return calls[i].placement["agent_id"].(string) < calls[j].placement["agent_id"].(string)
	})
	first := calls[0]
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

	second := calls[1]
	assert.Equal(t, "emp_olivia", second.placement["agent_id"])
	assert.Equal(t, 1, second.envelope["chain"].(map[string]any)["depth"])
	assert.Empty(t, sink.msgs, "正常接力不产生系统消息")
}

func TestDispatchAgentMessage_RequesterCallbackRelays(t *testing.T) {
	d, _, sender, sink, _ := newDispatcherForTest()
	chainID := setupChain(t, d, sender)

	// 辛西亚(0) → @盖茨(1)
	d.DispatchAgentMessage(context.Background(), &domain.Message{
		ID: "a1", ChannelID: "g_album", SenderID: "emp_cynthia", SenderType: "agent",
		Content: "收到，@盖茨 请继续推进。",
		Meta:    &domain.MessageMeta{ChainID: chainID, Depth: 0},
	})
	require.Len(t, sender.calls, 1)
	sender.reset()

	// 盖茨(1) 完成后 @ 回派活人辛西亚回报 → 必须放行（不然群主收不到回报、不会继续推进）
	d.DispatchAgentMessage(context.Background(), &domain.Message{
		ID: "a2", ChannelID: "g_album", SenderID: "emp_gates", SenderType: "agent",
		Content: "@辛西亚 技术方案已完成，请查收。",
		Meta:    &domain.MessageMeta{ChainID: chainID, Depth: 1, FromEmployeeID: "emp_cynthia"},
	})

	require.Len(t, sender.calls, 1)
	env := sender.calls[0].envelope
	assert.Equal(t, "emp_cynthia", sender.calls[0].placement["agent_id"])
	chain := env["chain"].(map[string]any)
	assert.Equal(t, 2, chain["depth"])
	assert.Equal(t, "emp_gates", chain["from_employee_id"])
	assert.Empty(t, sink.msgs, "回报给派活人是正常接力，不应触发防环提示")
}

func TestDispatchAgentMessage_VisitedNonRequesterBlocked(t *testing.T) {
	d, _, sender, sink, _ := newDispatcherForTest()
	chainID := setupChain(t, d, sender)

	// 辛西亚(0) → 盖茨(1)
	d.DispatchAgentMessage(context.Background(), &domain.Message{
		ID: "a1", ChannelID: "g_album", SenderID: "emp_cynthia", SenderType: "agent",
		Content: "收到，@盖茨 请继续推进。",
		Meta:    &domain.MessageMeta{ChainID: chainID, Depth: 0},
	})
	require.Len(t, sender.calls, 1)
	sender.reset()

	// 盖茨(1) → 奥利维亚(2)
	d.DispatchAgentMessage(context.Background(), &domain.Message{
		ID: "a2", ChannelID: "g_album", SenderID: "emp_gates", SenderType: "agent",
		Content: "@奥利维亚 文案准备一下。",
		Meta:    &domain.MessageMeta{ChainID: chainID, Depth: 1, FromEmployeeID: "emp_cynthia"},
	})
	require.Len(t, sender.calls, 1)
	sender.reset()

	// 奥利维亚(2) @ 回首跳的辛西亚（不是自己的派活人盖茨）→ 仍在 visited → 拦截
	d.DispatchAgentMessage(context.Background(), &domain.Message{
		ID: "a3", ChannelID: "g_album", SenderID: "emp_olivia", SenderType: "agent",
		Content: "@辛西亚 文案已出",
		Meta:    &domain.MessageMeta{ChainID: chainID, Depth: 2, FromEmployeeID: "emp_gates"},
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
		MaxHops: 3,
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

func TestDispatchAgentMessage_CrossChannelMention(t *testing.T) {
	d, store, sender, sink, _ := newDispatcherForTest()
	// 本群成员里没有盖茨（模拟：资料室只有知识库检索员，@索菲娅 同步待办）
	store.info.MemberEmployeeIDs = []string{"emp_cynthia", "emp_olivia"}
	chainID := setupChain(t, d, sender)

	d.DispatchAgentMessage(context.Background(), &domain.Message{
		ID: "a_cross", ChannelID: "g_album", SenderID: "emp_cynthia", SenderType: "agent",
		Content: "@盖茨 郜老师交办一件待办，请同步到你的清单",
		Meta:    &domain.MessageMeta{ChainID: chainID, Depth: 0},
	})

	require.Len(t, sender.calls, 1, "群/项目组内 @ 不在本群的员工也要投递，不能静默丢弃")
	assert.Equal(t, "emp_gates", sender.calls[0].placement["agent_id"])
	assert.Empty(t, sink.msgs, "正常跨群接力不产生系统消息")
}

func TestOnAgentMessage_WrapUpAutoStopsNudge(t *testing.T) {
	d, store, _, sink, _ := newDispatcherForTest()
	store.nudgeEnabled = true

	// 非群主发【结项汇报】（子任务收尾）→ 不能误关整个频道的督促
	d.OnAgentMessage(context.Background(), &domain.Message{
		ID: "w1", ChannelID: "g_album", SenderID: "emp_gates", SenderType: "agent",
		Content: "【结项汇报】\n完成：子任务完成",
	})
	assert.Empty(t, store.nudgeStopped)
	assert.Empty(t, sink.msgs)

	// 群主发【结项汇报】→ 自动关闭督促 + 系统提示
	d.OnAgentMessage(context.Background(), &domain.Message{
		ID: "w2", ChannelID: "g_album", SenderID: "emp_cynthia", SenderType: "agent",
		Content: "【结项汇报】\n完成：项目全部交付",
	})
	assert.Equal(t, []string{"g_album"}, store.nudgeStopped)
	require.Len(t, sink.msgs, 1)
	assert.Contains(t, sink.msgs[0].Content, "自动关闭督促")
	assert.Equal(t, "wrapup", sink.msgs[0].Meta.Chips[0].Type)
}

func TestOnAgentMessage_NoStopWhenNudgeAlreadyOff(t *testing.T) {
	d, store, _, sink, _ := newDispatcherForTest()
	store.nudgeEnabled = false
	d.OnAgentMessage(context.Background(), &domain.Message{
		ID: "w3", ChannelID: "g_album", SenderID: "emp_cynthia", SenderType: "agent",
		Content: "【结项汇报】\n完成：交付",
	})
	assert.Empty(t, store.nudgeStopped)
	assert.Empty(t, sink.msgs, "督促本来就没开，不需要再广播")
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

func TestDispatchNudge_IncludesLiveStatuses(t *testing.T) {
	d, store, sender, _, _ := newDispatcherForTest()
	store.employees[0].Status = "IDLE"    // 辛西亚（群主）
	store.employees[1].Status = "IDLE"    // 盖茨
	store.employees[2].Status = "WORKING" // 奥利维亚

	err := d.DispatchNudge(context.Background(), "g_album", "emp_cynthia", 3)
	require.NoError(t, err)

	require.Len(t, sender.calls, 1)
	text := sender.calls[0].envelope["content"].(map[string]any)["text"].(string)
	assert.Contains(t, text, "督促巡检")
	assert.Contains(t, text, "盖茨")
	assert.Contains(t, text, "IDLE")
	assert.Contains(t, text, "奥利维亚")
	assert.Contains(t, text, "WORKING")
	assert.Contains(t, text, "不要重复 @", "正在工作的员工不应被打扰")
	assert.Contains(t, text, "未交付任务", "空闲员工要派活")
	assert.Contains(t, text, "结项汇报", "全部交付后应输出结项汇报卡")
}

// ── 结项汇报 ──────────────────────────────────────────────────────────────────

func TestDispatchWrapUp(t *testing.T) {
	d, _, sender, sink, _ := newDispatcherForTest()

	err := d.DispatchWrapUp(context.Background(), "g_album")
	require.NoError(t, err)

	require.Len(t, sender.calls, 1)
	call := sender.calls[0]
	assert.Equal(t, "emp_cynthia", call.placement["agent_id"])
	assert.Equal(t, "wrapup", call.envelope["routing"].(map[string]any)["reason"])
	text := call.envelope["content"].(map[string]any)["text"].(string)
	for _, sec := range []string{"结项汇报", "完成：", "做了什么", "产出位置", "待你确认的口径/事项", "待排版内容"} {
		assert.Contains(t, text, sec)
	}
	chain := call.envelope["chain"].(map[string]any)
	assert.Equal(t, 0, chain["depth"])

	require.Len(t, sink.msgs, 1)
	assert.Contains(t, sink.msgs[0].Content, "结项汇报")
	assert.Equal(t, "wrapup", sink.msgs[0].Meta.Chips[0].Type)
}

func TestDispatchWrapUp_Errors(t *testing.T) {
	d, store, sender, _, _ := newDispatcherForTest()

	store.info = nil
	assert.True(t, errors.Is(d.DispatchWrapUp(context.Background(), "g_missing"), ErrChannelNotFound))

	store.info = &domain.ChannelRoutingInfo{ID: "g_album", Type: "group"}
	err := d.DispatchWrapUp(context.Background(), "g_album")
	assert.True(t, errors.Is(err, ErrInvalidArgument), "无群主 → 参数错误")

	store.info = &domain.ChannelRoutingInfo{ID: "g_album", Type: "group", OwnerID: "emp_noplace"}
	err = d.DispatchWrapUp(context.Background(), "g_album")
	assert.Error(t, err, "群主没有安置 → 报错")
	assert.Empty(t, sender.calls)
}

func TestDispatchWrapUp_BusyOwner(t *testing.T) {
	d, _, sender, sink, _ := newDispatcherForTest()
	sender.block = make(chan struct{})
	sender.started = make(chan string, 1)

	done := make(chan struct{})
	go func() {
		d.DispatchHumanMessage(context.Background(), humanMsg("@辛西亚 先处理这个长任务"))
		close(done)
	}()
	select {
	case <-sender.started:
	case <-time.After(2 * time.Second):
		t.Fatal("群主任务未开始")
	}

	err := d.DispatchWrapUp(context.Background(), "g_album")
	assert.True(t, errors.Is(err, ErrEmployeeBusy))
	require.Len(t, sender.calls, 1, "忙碌的群主不应收到第二个任务")
	require.Len(t, sink.msgs, 1)
	assert.Contains(t, sink.msgs[0].Content, "稍后再请求")

	close(sender.block)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("长任务未结束")
	}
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
