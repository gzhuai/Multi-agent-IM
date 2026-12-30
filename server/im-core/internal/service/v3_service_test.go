package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/multi-agent-im/im-core/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ── 内存假实现 ──────────────────────────────────────────────────────────────

type fakeEmployeeStore struct {
	employees map[string]*domain.Employee
	order     []string
	touched   map[string]time.Time
	offlined  map[string]bool
}

func newFakeEmployeeStore() *fakeEmployeeStore {
	return &fakeEmployeeStore{
		employees: map[string]*domain.Employee{},
		touched:   map[string]time.Time{},
		offlined:  map[string]bool{},
	}
}

func (f *fakeEmployeeStore) ListEmployees(_ context.Context) ([]domain.Employee, error) {
	out := make([]domain.Employee, 0, len(f.order))
	for _, id := range f.order {
		if e, ok := f.employees[id]; ok {
			out = append(out, *e)
		}
	}
	return out, nil
}

func (f *fakeEmployeeStore) GetEmployee(_ context.Context, id string) (*domain.Employee, error) {
	e, ok := f.employees[id]
	if !ok {
		return nil, nil
	}
	cp := *e
	return &cp, nil
}

func (f *fakeEmployeeStore) CreateEmployee(_ context.Context, emp *domain.Employee) error {
	cp := *emp
	f.employees[emp.ID] = &cp
	f.order = append(f.order, emp.ID)
	return nil
}

func (f *fakeEmployeeStore) UpdateEmployee(_ context.Context, emp *domain.Employee) error {
	if _, ok := f.employees[emp.ID]; !ok {
		return errors.New("not found")
	}
	cp := *emp
	f.employees[emp.ID] = &cp
	return nil
}

func (f *fakeEmployeeStore) UpdatePlacement(_ context.Context, agentID string, p *domain.Placement) error {
	if e, ok := f.employees[agentID]; ok && e.Placement != nil && p != nil {
		cp := *p
		e.Placement = &cp
	}
	return nil
}

func (f *fakeEmployeeStore) TouchPlacement(_ context.Context, agentID string, at time.Time) error {
	f.touched[agentID] = at
	return nil
}

func (f *fakeEmployeeStore) OfflineEmployee(_ context.Context, agentID string) error {
	f.offlined[agentID] = true
	return nil
}

type memberCall struct{ channelID, memberID, memberType, role string }

type fakeMemberAdder struct{ calls []memberCall }

func (f *fakeMemberAdder) AddChannelMember(_ context.Context, channelID, memberID, memberType, role string) error {
	f.calls = append(f.calls, memberCall{channelID, memberID, memberType, role})
	return nil
}

type fakeConversationStore struct {
	settings     map[string]*domain.ConversationSettings
	names        map[string]string
	messages     map[string][]domain.Message
	archives     map[string]*domain.Archive
	archiveOrder []string
}

func newFakeConversationStore() *fakeConversationStore {
	return &fakeConversationStore{
		settings: map[string]*domain.ConversationSettings{},
		names:    map[string]string{},
		messages: map[string][]domain.Message{},
		archives: map[string]*domain.Archive{},
	}
}

func (f *fakeConversationStore) GetChannelSettings(_ context.Context, channelID string) (*domain.ConversationSettings, error) {
	st, ok := f.settings[channelID]
	if !ok {
		return nil, nil
	}
	cp := *st
	if st.NudgeLastRun != nil {
		t := *st.NudgeLastRun
		cp.NudgeLastRun = &t
	}
	return &cp, nil
}

func (f *fakeConversationStore) UpdateChannelSettings(_ context.Context, channelID string, st *domain.ConversationSettings) error {
	cp := *st
	f.settings[channelID] = &cp
	return nil
}

func (f *fakeConversationStore) GetChannelName(_ context.Context, channelID string) (string, error) {
	return f.names[channelID], nil
}

func (f *fakeConversationStore) ListChannelMessages(_ context.Context, channelID string, _ int) ([]domain.Message, error) {
	return append([]domain.Message(nil), f.messages[channelID]...), nil
}

func (f *fakeConversationStore) DeleteChannelMessages(_ context.Context, channelID string) error {
	delete(f.messages, channelID)
	return nil
}

func (f *fakeConversationStore) CreateArchive(_ context.Context, a *domain.Archive) error {
	cp := *a
	f.archives[a.ID] = &cp
	f.archiveOrder = append([]string{a.ID}, f.archiveOrder...)
	return nil
}

func (f *fakeConversationStore) ListArchives(_ context.Context, channelID string) ([]domain.Archive, error) {
	out := make([]domain.Archive, 0)
	for _, id := range f.archiveOrder {
		a := f.archives[id]
		if a != nil && a.ChannelID == channelID {
			cp := *a
			cp.Markdown = ""
			out = append(out, cp)
		}
	}
	return out, nil
}

func (f *fakeConversationStore) GetArchive(_ context.Context, id string) (*domain.Archive, error) {
	a, ok := f.archives[id]
	if !ok {
		return nil, nil
	}
	cp := *a
	return &cp, nil
}

var fixedNow = time.Date(2026, 12, 22, 10, 30, 0, 0, time.UTC)

// ── EmployeeService ──────────────────────────────────────────────────────────

func TestEmployeeService_Create_Defaults(t *testing.T) {
	store := newFakeEmployeeStore()
	adder := &fakeMemberAdder{}
	svc := NewEmployeeService(store, adder)
	svc.now = func() time.Time { return fixedNow }

	emp, err := svc.Create(context.Background(), CreateEmployeeRequest{
		Name:      "莉莉",
		Role:      "视觉设计师",
		Team:      "设计团队",
		Soul:      "细节控",
		ChannelID: "ch_album",
	})
	require.NoError(t, err)

	assert.NotEmpty(t, emp.ID)
	assert.Equal(t, "IDLE", emp.Status)
	assert.Equal(t, domain.PlatformOpenClaw, emp.Platform, "platform 缺省为 openclaw")
	assert.False(t, emp.IsRealWorker)
	assert.Equal(t, "🦞", emp.AvatarEmoji, "OpenClaw 默认头像")
	assert.Equal(t, []string{"莉莉"}, emp.Aliases, "别名缺省包含姓名")
	assert.Equal(t, []string{}, emp.Tags)
	assert.Equal(t, []string{}, emp.RoleDocs)

	require.NotNil(t, emp.Placement)
	assert.Equal(t, domain.PlacementActive, emp.Placement.Status)
	assert.True(t, strings.HasPrefix(emp.Placement.Endpoint, "openclaw://local/agent-"))
	assert.Equal(t, []string{"内部 IM"}, emp.Placement.Channels)
	assert.Equal(t, fixedNow, emp.Placement.ProvisionedAt)

	// 已写入存储
	stored, err := svc.Get(context.Background(), emp.ID)
	require.NoError(t, err)
	assert.Equal(t, "莉莉", stored.Name)

	// 给了 channel_id → 尝试拉群
	require.Len(t, adder.calls, 1)
	assert.Equal(t, memberCall{"ch_album", emp.ID, "agent", "member"}, adder.calls[0])
}

func TestEmployeeService_Create_NoChannelNoJoin(t *testing.T) {
	store := newFakeEmployeeStore()
	adder := &fakeMemberAdder{}
	svc := NewEmployeeService(store, adder)
	emp, err := svc.Create(context.Background(), CreateEmployeeRequest{Name: "无群员工"})
	require.NoError(t, err)
	assert.NotEmpty(t, emp.ID)
	assert.Empty(t, adder.calls)
}

func TestEmployeeService_Create_ClaudeCodeWorker(t *testing.T) {
	store := newFakeEmployeeStore()
	svc := NewEmployeeService(store, nil)
	emp, err := svc.Create(context.Background(), CreateEmployeeRequest{
		Name:      "Claude Code",
		Platform:  "claude_code",
		Aliases:   []string{"claude code", "claudecode"},
		RoleDocs:  []string{"角色设定.md"},
		Placement: &PlacementRequest{Workspace: "D:/projects/demo", Channels: []string{"内部 IM", "飞书"}},
	})
	require.NoError(t, err)
	assert.True(t, emp.IsRealWorker)
	assert.Equal(t, "⚡", emp.AvatarEmoji)
	assert.Equal(t, "cli://local/claude-code", emp.Placement.Endpoint)
	assert.Equal(t, "D:/projects/demo", emp.Placement.Workspace)
	assert.Equal(t, []string{"内部 IM", "飞书"}, emp.Placement.Channels)
	assert.Equal(t, []string{"claude code", "claudecode"}, emp.Aliases, "显式 aliases 不被覆盖")
	assert.Equal(t, []string{"角色设定.md"}, emp.RoleDocs)
}

func TestEmployeeService_Create_CustomPlacement(t *testing.T) {
	store := newFakeEmployeeStore()
	svc := NewEmployeeService(store, nil)
	emp, err := svc.Create(context.Background(), CreateEmployeeRequest{
		Name:     "斯特拉",
		Platform: "hermes",
		Placement: &PlacementRequest{
			Endpoint: "hermes://local/agent-stella",
			Channels: []string{"内部 IM"},
			Config:   map[string]any{"k": "v"},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, "🔮", emp.AvatarEmoji)
	assert.Equal(t, "hermes://local/agent-stella", emp.Placement.Endpoint)
	assert.Equal(t, "v", emp.Placement.Config["k"])
}

func TestEmployeeService_Create_PlatformCaseInsensitive(t *testing.T) {
	store := newFakeEmployeeStore()
	svc := NewEmployeeService(store, nil)
	emp, err := svc.Create(context.Background(), CreateEmployeeRequest{Name: "A", Platform: "  OpenClaw "})
	require.NoError(t, err)
	assert.Equal(t, domain.PlatformOpenClaw, emp.Platform)
}

func TestEmployeeService_Create_DeepSeekHarnessPlatform(t *testing.T) {
	store := newFakeEmployeeStore()
	svc := NewEmployeeService(store, nil)
	emp, err := svc.Create(context.Background(), CreateEmployeeRequest{
		Name:      "DSH 分析师",
		Platform:  "deepseek_harness",
		Placement: &PlacementRequest{Workspace: "D:/projects/research"},
	})
	require.NoError(t, err)
	assert.Equal(t, "deepseek_harness", emp.Platform)
	assert.Equal(t, "🛰️", emp.AvatarEmoji)
	assert.True(t, emp.IsRealWorker, "deepseek_harness 是真实执行工人")
	assert.Equal(t, "D:/projects/research", emp.Placement.Workspace)

	_, err = svc.Create(context.Background(), CreateEmployeeRequest{Name: "未知平台员工", Platform: "unknown_x"})
	assert.True(t, errors.Is(err, ErrInvalidArgument))
}

func TestEmployeeService_Create_Validation(t *testing.T) {
	svc := NewEmployeeService(newFakeEmployeeStore(), nil)

	_, err := svc.Create(context.Background(), CreateEmployeeRequest{Name: "   "})
	assert.True(t, errors.Is(err, ErrInvalidArgument))

	_, err = svc.Create(context.Background(), CreateEmployeeRequest{Name: "X", Platform: "does-not-exist"})
	assert.True(t, errors.Is(err, ErrInvalidArgument))
}

func TestEmployeeService_Get_NotFound(t *testing.T) {
	svc := NewEmployeeService(newFakeEmployeeStore(), nil)
	_, err := svc.Get(context.Background(), "missing")
	assert.True(t, errors.Is(err, ErrEmployeeNotFound))
}

func TestEmployeeService_Update(t *testing.T) {
	store := newFakeEmployeeStore()
	svc := NewEmployeeService(store, nil)
	created, err := svc.Create(context.Background(), CreateEmployeeRequest{Name: "盖茨", Role: "技术负责人", Tags: []string{"技术"}})
	require.NoError(t, err)

	newName := "盖茨·改"
	newRole := "CTO"
	newSoul := "技术洁癖"
	newTags := []string{"技术", "架构"}
	updated, err := svc.Update(context.Background(), created.ID, UpdateEmployeeRequest{
		Name: &newName, Role: &newRole, Soul: &newSoul, Tags: &newTags,
	})
	require.NoError(t, err)
	assert.Equal(t, "盖茨·改", updated.Name)
	assert.Equal(t, "CTO", updated.Role)
	assert.Equal(t, "技术洁癖", updated.Soul)
	assert.Equal(t, []string{"技术", "架构"}, updated.Tags)
	assert.NotNil(t, updated.Placement, "更新名片不应丢安置信息")

	// 空名字被拒
	empty := "  "
	_, err = svc.Update(context.Background(), created.ID, UpdateEmployeeRequest{Name: &empty})
	assert.True(t, errors.Is(err, ErrInvalidArgument))

	// 不存在的员工
	_, err = svc.Update(context.Background(), "missing", UpdateEmployeeRequest{Role: &newRole})
	assert.True(t, errors.Is(err, ErrEmployeeNotFound))
}

func TestEmployeeService_RedeployAndOffline(t *testing.T) {
	store := newFakeEmployeeStore()
	svc := NewEmployeeService(store, nil)
	svc.now = func() time.Time { return fixedNow }
	created, err := svc.Create(context.Background(), CreateEmployeeRequest{Name: "萨默"})
	require.NoError(t, err)

	emp, err := svc.Redeploy(context.Background(), created.ID)
	require.NoError(t, err)
	assert.Equal(t, fixedNow, store.touched[created.ID])
	assert.NotNil(t, emp.Placement)

	require.NoError(t, svc.Offline(context.Background(), created.ID))
	assert.True(t, store.offlined[created.ID])

	assert.True(t, errors.Is(svc.Offline(context.Background(), "missing"), ErrEmployeeNotFound))
	_, err = svc.Redeploy(context.Background(), "missing")
	assert.True(t, errors.Is(err, ErrEmployeeNotFound))
}

func TestEmployeeService_List(t *testing.T) {
	store := newFakeEmployeeStore()
	svc := NewEmployeeService(store, nil)
	list, err := svc.List(context.Background())
	require.NoError(t, err)
	assert.Empty(t, list)
	assert.NotNil(t, list, "空列表返回 [] 而非 nil")

	_, _ = svc.Create(context.Background(), CreateEmployeeRequest{Name: "A"})
	_, _ = svc.Create(context.Background(), CreateEmployeeRequest{Name: "B"})
	list, err = svc.List(context.Background())
	require.NoError(t, err)
	assert.Len(t, list, 2)
}

// ── ConversationV3Service ────────────────────────────────────────────────────

func seedConversation(channelName string, tokens int) *fakeConversationStore {
	store := newFakeConversationStore()
	store.settings["ch1"] = &domain.ConversationSettings{ContextTokens: tokens, ContextLimit: 200000, NudgeInterval: 30}
	store.names["ch1"] = channelName
	return store
}

func TestConversation_GetSettings_NotFound(t *testing.T) {
	svc := NewConversationV3Service(newFakeConversationStore())
	_, err := svc.GetSettings(context.Background(), "missing")
	assert.True(t, errors.Is(err, ErrChannelNotFound))
}

func TestConversation_GetSettings_NormalizesDefaults(t *testing.T) {
	store := newFakeConversationStore()
	store.settings["ch1"] = &domain.ConversationSettings{} // limit=0 interval=0
	svc := NewConversationV3Service(store)
	st, err := svc.GetSettings(context.Background(), "ch1")
	require.NoError(t, err)
	assert.Equal(t, DefaultContextLimit, st.ContextLimit)
	assert.Equal(t, 30, st.NudgeInterval)
}

func TestConversation_SetNudge_EnableSetsLastRun(t *testing.T) {
	store := seedConversation("绘本相册项目", 1000)
	svc := NewConversationV3Service(store)
	svc.now = func() time.Time { return fixedNow }

	enabled := true
	interval := 60
	st, err := svc.SetNudge(context.Background(), "ch1", &enabled, &interval)
	require.NoError(t, err)
	assert.True(t, st.NudgeEnabled)
	assert.Equal(t, 60, st.NudgeInterval)
	require.NotNil(t, st.NudgeLastRun)
	assert.Equal(t, fixedNow, *st.NudgeLastRun)

	// 只改间隔（已开启）不应重置 lastRun
	later := fixedNow.Add(time.Minute)
	svc.now = func() time.Time { return later }
	i2 := 120
	st, err = svc.SetNudge(context.Background(), "ch1", nil, &i2)
	require.NoError(t, err)
	assert.True(t, st.NudgeEnabled)
	assert.Equal(t, 120, st.NudgeInterval)
	assert.Equal(t, fixedNow, *st.NudgeLastRun)

	// 关闭 → lastRun 清空
	off := false
	st, err = svc.SetNudge(context.Background(), "ch1", &off, nil)
	require.NoError(t, err)
	assert.False(t, st.NudgeEnabled)
	assert.Nil(t, st.NudgeLastRun)

	// 已持久化
	persisted := store.settings["ch1"]
	assert.False(t, persisted.NudgeEnabled)
	assert.Equal(t, 120, persisted.NudgeInterval)
}

func TestConversation_SetNudge_Invalid(t *testing.T) {
	store := seedConversation("X", 0)
	svc := NewConversationV3Service(store)

	bad := 0
	_, err := svc.SetNudge(context.Background(), "ch1", nil, &bad)
	assert.True(t, errors.Is(err, ErrInvalidArgument))

	neg := -5
	_, err = svc.SetNudge(context.Background(), "ch1", nil, &neg)
	assert.True(t, errors.Is(err, ErrInvalidArgument))

	ok := true
	_, err = svc.SetNudge(context.Background(), "missing", &ok, nil)
	assert.True(t, errors.Is(err, ErrChannelNotFound))
}

func TestConversation_ContextOp_Compress(t *testing.T) {
	store := seedConversation("绘本相册项目", 18400)
	svc := NewConversationV3Service(store)

	res, err := svc.ContextOp(context.Background(), "ch1", "compress")
	require.NoError(t, err)
	assert.Equal(t, "compress", res.Op)
	assert.Equal(t, 18400, res.TokensBefore)
	assert.Equal(t, 9200, res.TokensAfter)
	assert.Nil(t, res.Archive)
	assert.Contains(t, res.Message, "压缩")
	assert.Equal(t, 9200, store.settings["ch1"].ContextTokens)
}

func TestConversation_ContextOp_CompressZeroStaysZero(t *testing.T) {
	store := seedConversation("X", 0)
	svc := NewConversationV3Service(store)
	res, err := svc.ContextOp(context.Background(), "ch1", "compress")
	require.NoError(t, err)
	assert.Equal(t, 0, res.TokensAfter)
}

func TestConversation_ContextOp_Archive(t *testing.T) {
	store := seedConversation("绘本相册项目", 18400)
	store.messages["ch1"] = []domain.Message{
		{ID: "m1", ChannelID: "ch1", SenderType: "human", SenderName: "你", Content: "早上好，推进绘本相册项目", CreatedAt: time.Date(2026, 12, 22, 9, 12, 0, 0, time.Local)},
		{ID: "m2", ChannelID: "ch1", SenderType: "agent", SenderID: "emp_cynthia", SenderName: "辛西亚", Content: "收到 ✅ 我来牵头。", CreatedAt: time.Date(2026, 12, 22, 9, 13, 0, 0, time.Local)},
		{ID: "m3", ChannelID: "ch1", SenderType: "system", Content: "📌 群主 辛西亚 是唯一主 R", CreatedAt: time.Date(2026, 12, 22, 9, 14, 0, 0, time.Local)},
	}
	svc := NewConversationV3Service(store)
	svc.now = func() time.Time { return fixedNow }

	res, err := svc.ContextOp(context.Background(), "ch1", "archive")
	require.NoError(t, err)
	assert.Equal(t, "archive", res.Op)
	assert.Equal(t, 18400, res.TokensBefore)
	assert.Equal(t, 0, res.TokensAfter)
	require.NotNil(t, res.Archive)

	arc := res.Archive
	assert.Equal(t, "绘本相册项目_20261222_1030.md", arc.Name)
	assert.Equal(t, 18400, arc.Tokens)
	assert.Equal(t, "ch1", arc.ChannelID)
	assert.Contains(t, arc.Markdown, "# 绘本相册项目 · 会话归档")
	assert.Contains(t, arc.Markdown, "归档前上下文：18.4k tokens")
	assert.Contains(t, arc.Markdown, "**你（人类）** · 09:12")
	assert.Contains(t, arc.Markdown, "早上好，推进绘本相册项目")
	assert.Contains(t, arc.Markdown, "**辛西亚（AI 员工）** · 09:13")
	assert.Contains(t, arc.Markdown, "> 📌 群主 辛西亚 是唯一主 R")

	// 消息已清空，上下文归零
	assert.Empty(t, store.messages["ch1"])
	assert.Equal(t, 0, store.settings["ch1"].ContextTokens)
	// 已落归档
	list, err := svc.ListArchives(context.Background(), "ch1")
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, arc.Name, list[0].Name)
	assert.Empty(t, list[0].Markdown, "列表不返回 markdown 正文")

	got, err := svc.GetArchive(context.Background(), arc.ID)
	require.NoError(t, err)
	assert.Equal(t, arc.Markdown, got.Markdown)
}

func TestConversation_ContextOp_Archive_MissingChannel(t *testing.T) {
	store := newFakeConversationStore()
	svc := NewConversationV3Service(store)
	_, err := svc.ContextOp(context.Background(), "missing", "archive")
	assert.True(t, errors.Is(err, ErrChannelNotFound))
}

func TestConversation_ContextOp_Reset(t *testing.T) {
	store := seedConversation("绘本相册项目", 18400)
	store.messages["ch1"] = []domain.Message{{ID: "m1", SenderType: "human", Content: "hi"}}
	svc := NewConversationV3Service(store)

	res, err := svc.ContextOp(context.Background(), "ch1", "reset")
	require.NoError(t, err)
	assert.Equal(t, "reset", res.Op)
	assert.Equal(t, 0, res.TokensAfter)
	assert.Nil(t, res.Archive)
	assert.Empty(t, store.messages["ch1"])
	assert.Equal(t, 0, store.settings["ch1"].ContextTokens)
	assert.Empty(t, store.archives, "reset 不产生归档")
}

func TestConversation_ContextOp_UnsupportedOp(t *testing.T) {
	store := seedConversation("X", 100)
	svc := NewConversationV3Service(store)
	_, err := svc.ContextOp(context.Background(), "ch1", "explode")
	assert.True(t, errors.Is(err, ErrUnsupportedOp))
}

func TestConversation_GetArchive_NotFound(t *testing.T) {
	svc := NewConversationV3Service(newFakeConversationStore())
	_, err := svc.GetArchive(context.Background(), "missing")
	assert.True(t, errors.Is(err, ErrArchiveNotFound))
}

// ── 纯函数 ───────────────────────────────────────────────────────────────────

func TestArchiveFileName(t *testing.T) {
	assert.Equal(t, "绘本相册项目_20261222_1030.md", ArchiveFileName("绘本相册项目", fixedNow))
	assert.Equal(t, "a_b_c_20261222_1030.md", ArchiveFileName("a/b:c", fixedNow))
	assert.Equal(t, "chat_20261222_1030.md", ArchiveFileName("   ", fixedNow))
	assert.Equal(t, "X_20261222_1030.md", ArchiveFileName(" X ", fixedNow))
}

func TestFormatTokens(t *testing.T) {
	assert.Equal(t, "0", FormatTokens(0))
	assert.Equal(t, "900", FormatTokens(900))
	assert.Equal(t, "1.0k", FormatTokens(1000))
	assert.Equal(t, "18.4k", FormatTokens(18400))
}

func TestBuildArchiveMarkdown_Fallbacks(t *testing.T) {
	msgs := []domain.Message{
		{SenderType: "agent", SenderID: "emp_x", Content: "agent no name", CreatedAt: fixedNow},
		{SenderType: "human", Content: "human no name", CreatedAt: fixedNow},
		{SenderType: "human", SenderName: "你", Content: "   "}, // 空内容跳过
	}
	md := BuildArchiveMarkdown("", msgs, 0, fixedNow)
	assert.Contains(t, md, "# 会话 · 会话归档")
	assert.Contains(t, md, "**emp_x（AI 员工）**")
	assert.Contains(t, md, "**我（人类）**")
	assert.NotContains(t, md, "   ") // 空内容不写
	assert.Equal(t, 2, strings.Count(md, "（人类）")+strings.Count(md, "（AI 员工）"))
}
