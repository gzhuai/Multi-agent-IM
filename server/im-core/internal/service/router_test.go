package service

import (
	"strings"
	"testing"
	"time"

	"github.com/multi-agent-im/im-core/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 测试用员工名录（对应原型 / 种子数据）。
func testEmployees() []domain.Employee {
	return []domain.Employee{
		{ID: "emp_cynthia", Name: "辛西亚", EnName: "Cynthia", Handle: "cynthia", Aliases: []string{"辛西亚", "cynthia"}, Platform: domain.PlatformOpenClaw},
		{ID: "emp_stella", Name: "斯特拉", EnName: "Stella", Handle: "stella", Aliases: []string{"斯特拉", "stella"}, Platform: domain.PlatformHermes},
		{ID: "emp_gates", Name: "盖茨", EnName: "Gates", Handle: "gates", Aliases: []string{"盖茨", "gates"}, Platform: domain.PlatformOpenClaw},
		{ID: "emp_summer", Name: "萨默", EnName: "Summer", Handle: "summer", Aliases: []string{"萨默", "summer"}, Platform: domain.PlatformHermes},
		{ID: "emp_olivia", Name: "奥利维亚", EnName: "Olivia", Handle: "olivia", Aliases: []string{"奥利维亚", "olivia"}, Platform: domain.PlatformOpenClaw},
		{ID: "emp_claude", Name: "Claude Code", EnName: "Claude Code", Handle: "claude", Aliases: []string{"claude code", "claudecode", "claude", "claude-code"}, Platform: domain.PlatformClaudeCode, IsRealWorker: true},
	}
}

func testGroup() ConversationView {
	return ConversationView{
		ID:                "g_album",
		Type:              "group",
		OwnerID:           "emp_cynthia",
		MemberEmployeeIDs: []string{"emp_cynthia", "emp_stella", "emp_gates", "emp_summer", "emp_olivia", "emp_claude"},
	}
}

// ── @提及解析 ───────────────────────────────────────────────────────────────

func TestParseMentions_ChineseName(t *testing.T) {
	ids := ParseMentions("@斯特拉 需求还有什么风险？", testEmployees())
	assert.Equal(t, []string{"emp_stella"}, ids)
}

func TestParseMentions_EnglishAndHandleCaseInsensitive(t *testing.T) {
	assert.Equal(t, []string{"emp_gates"}, ParseMentions("@Gates 技术方案有结论了吗", testEmployees()))
	assert.Equal(t, []string{"emp_gates"}, ParseMentions("@gates hi", testEmployees()))
	assert.Equal(t, []string{"emp_olivia"}, ParseMentions("请 @OLIVIA 出文案", testEmployees()))
}

func TestParseMentions_ClaudeCodeVariants(t *testing.T) {
	emps := testEmployees()
	for _, text := range []string{
		"@ClaudeCode 用一句话介绍你自己",
		"@claude code 看一下目录",
		"@claude-code run tests",
		"@CLAUDE please help",
	} {
		assert.Equal(t, []string{"emp_claude"}, ParseMentions(text, emps), "text=%q", text)
	}
}

func TestParseMentions_MultipleInTextOrder(t *testing.T) {
	ids := ParseMentions("先 @盖茨 再看 @斯特拉 和 @盖茨 的意见", testEmployees())
	assert.Equal(t, []string{"emp_gates", "emp_stella"}, ids, "按首次出现位置排序并去重")
}

func TestParseMentions_None(t *testing.T) {
	assert.Empty(t, ParseMentions("大家同步一下当前进度", testEmployees()))
	assert.Empty(t, ParseMentions("@不存在的人 你好", testEmployees()))
	// 没有 @ 前缀的裸名字不算提及
	assert.Empty(t, ParseMentions("斯特拉和盖茨", testEmployees()))
}

func TestParseMentions_MentionInsideSentenceWithPunctuation(t *testing.T) {
	ids := ParseMentions("收到 ✅ 我来同步：@盖茨，请继续推进。\n\n@奥利维亚 文案可以准备起来了。", testEmployees())
	assert.Equal(t, []string{"emp_gates", "emp_olivia"}, ids)
}

// ── 人类消息路由 ─────────────────────────────────────────────────────────────

func TestResolveHumanMessage_MentionOnlyTargetsMentioned(t *testing.T) {
	plan := ResolveHumanMessage(testGroup(), "@斯特拉 需求还有什么风险？", testEmployees())
	require.Len(t, plan.Targets, 1)
	assert.Equal(t, "emp_stella", plan.Targets[0].EmployeeID)
	assert.Equal(t, 0, plan.Targets[0].Depth)
	assert.Equal(t, ReasonMention, plan.Targets[0].Reason)
	assert.Equal(t, ReasonMention, plan.Reason)
	assert.Contains(t, plan.RouteText, "斯特拉")
	assert.Contains(t, plan.RouteText, "@定向触发")
}

func TestResolveHumanMessage_MultipleMentions(t *testing.T) {
	plan := ResolveHumanMessage(testGroup(), "@盖茨 @奥利维亚 同步一下", testEmployees())
	require.Len(t, plan.Targets, 2)
	assert.Equal(t, "emp_gates", plan.Targets[0].EmployeeID)
	assert.Equal(t, "emp_olivia", plan.Targets[1].EmployeeID)
	assert.Contains(t, plan.RouteText, "盖茨、奥利维亚")
}

func TestResolveHumanMessage_NoMentionFallsBackToOwner(t *testing.T) {
	plan := ResolveHumanMessage(testGroup(), "大家同步一下当前进度", testEmployees())
	require.Len(t, plan.Targets, 1)
	assert.Equal(t, "emp_cynthia", plan.Targets[0].EmployeeID)
	assert.Equal(t, ReasonOwnerFallback, plan.Targets[0].Reason)
	assert.Contains(t, plan.RouteText, "群主兜底")
	assert.Contains(t, plan.RouteText, "辛西亚")
}

func TestResolveHumanMessage_MentionOutsideChannelFallsBackToOwner(t *testing.T) {
	conv := testGroup()
	conv.MemberEmployeeIDs = []string{"emp_cynthia", "emp_gates"} // 斯特拉不在本群
	plan := ResolveHumanMessage(conv, "@斯特拉 来一下", testEmployees())
	require.Len(t, plan.Targets, 1)
	assert.Equal(t, "emp_cynthia", plan.Targets[0].EmployeeID, "被 @ 的人不在群内 → 忽略，改群主兜底")
	assert.Equal(t, ReasonOwnerFallback, plan.Reason)
}

func TestResolveHumanMessage_NoOwnerNoTargets(t *testing.T) {
	conv := testGroup()
	conv.OwnerID = ""
	plan := ResolveHumanMessage(conv, "大家同步一下", testEmployees())
	assert.Empty(t, plan.Targets)
	assert.Equal(t, ReasonNone, plan.Reason)
}

func TestResolveHumanMessage_DirectMessage(t *testing.T) {
	conv := ConversationView{ID: "dm_emp_claude", Type: "direct", PeerEmployeeID: "emp_claude"}
	plan := ResolveHumanMessage(conv, "看看工作目录里有什么文件", testEmployees())
	require.Len(t, plan.Targets, 1)
	assert.Equal(t, "emp_claude", plan.Targets[0].EmployeeID)
	assert.Equal(t, ReasonDM, plan.Targets[0].Reason)
	assert.Contains(t, plan.RouteText, "私聊直连")
}

func TestResolveNudge_OnlyOwner(t *testing.T) {
	plan := ResolveNudge(testGroup(), testEmployees())
	require.Len(t, plan.Targets, 1)
	assert.Equal(t, "emp_cynthia", plan.Targets[0].EmployeeID)
	assert.Equal(t, ReasonNudge, plan.Targets[0].Reason)
	assert.Contains(t, plan.RouteText, "督促巡检")

	conv := testGroup()
	conv.OwnerID = ""
	plan = ResolveNudge(conv, testEmployees())
	assert.Empty(t, plan.Targets)
}

// ── Agent → Agent 接力 + 防环 ────────────────────────────────────────────────

func TestResolveAgentReply_RelayDepthOne(t *testing.T) {
	emps := testEmployees()
	chain := NewChain("emp_cynthia")
	plan := ResolveAgentReply(testGroup(), "emp_cynthia", "收到。@盖茨 请继续推进技术方案。", chain, emps)
	require.Len(t, plan.Targets, 1)
	assert.Equal(t, "emp_gates", plan.Targets[0].EmployeeID)
	assert.Equal(t, 1, plan.Targets[0].Depth)
	assert.Equal(t, ReasonRelay, plan.Targets[0].Reason)
	assert.Equal(t, "emp_cynthia", plan.Targets[0].FromEmployeeID)
	assert.Equal(t, chain.ID, plan.ChainID)
	assert.Empty(t, plan.Blocked)
}

func TestResolveAgentReply_NoMentionNoRelay(t *testing.T) {
	plan := ResolveAgentReply(testGroup(), "emp_gates", "技术方案已经定了。", NewChain("emp_gates"), testEmployees())
	assert.Empty(t, plan.Targets)
	assert.Empty(t, plan.Blocked)
	assert.Equal(t, ReasonNone, plan.Reason)
}

func TestResolveAgentReply_IgnoresSelfAllowsCrossGroupMention(t *testing.T) {
	conv := testGroup()
	conv.MemberEmployeeIDs = []string{"emp_cynthia", "emp_gates"}
	// 盖茨（本群）@自己 → 忽略；@斯特拉（不在本群）→ 群内允许跨群协作，照常接力
	plan := ResolveAgentReply(conv, "emp_gates", "@盖茨 自言自语 @斯特拉 请同步给 COO", NewChain("emp_gates"), testEmployees())
	require.Len(t, plan.Targets, 1)
	assert.Equal(t, "emp_stella", plan.Targets[0].EmployeeID)
	assert.Equal(t, 1, plan.Targets[0].Depth)
	assert.Equal(t, "emp_gates", plan.Targets[0].FromEmployeeID)
	assert.Empty(t, plan.Blocked)
}

func TestResolveAgentReply_DirectChannelOnlyMembers(t *testing.T) {
	conv := ConversationView{ID: "dm1", Type: "direct", MemberEmployeeIDs: []string{"emp_gates"}}
	// 私聊里 @ 非本会话员工不触发（避免把第三人员工拉进私聊）
	plan := ResolveAgentReply(conv, "emp_gates", "@斯特拉 来帮个忙", NewChain("emp_gates"), testEmployees())
	assert.Empty(t, plan.Targets)
	assert.Empty(t, plan.Blocked)
}

func TestResolveAgentReply_VisitedSkipped(t *testing.T) {
	emps := testEmployees()
	// 链：辛西亚(0) → 盖茨(1)；盖茨回复里 @ 回首任 辛西亚 → 已在 visited，跳过
	child := NewChain("emp_cynthia").ForTarget("emp_gates")
	require.Equal(t, 1, child.Depth)
	require.True(t, child.Visited["emp_cynthia"])
	require.True(t, child.Visited["emp_gates"])

	plan := ResolveAgentReply(testGroup(), "emp_gates", "@辛西亚 已经同步过了", child, emps)
	assert.Empty(t, plan.Targets)
	require.Len(t, plan.Blocked, 1)
	assert.Contains(t, plan.Blocked[0], "防环保护")
	assert.Contains(t, plan.Blocked[0], "辛西亚")
}

func TestResolveAgentReply_RequesterCallbackAllowed(t *testing.T) {
	emps := testEmployees()
	// 链：辛西亚(0) → 盖茨(1)。盖茨的回复 @ 回派活人辛西亚 → 属于正常回报，应放行。
	child := NewChain("emp_cynthia").ForReply("emp_cynthia", "emp_gates")
	require.Equal(t, 1, child.Depth)
	require.Equal(t, "emp_cynthia", child.RequesterID)

	plan := ResolveAgentReply(testGroup(), "emp_gates", "@辛西亚 技术方案已完成", child, emps)
	require.Len(t, plan.Targets, 1)
	assert.Equal(t, "emp_cynthia", plan.Targets[0].EmployeeID)
	assert.Equal(t, 2, plan.Targets[0].Depth)
	assert.Equal(t, "emp_gates", plan.Targets[0].FromEmployeeID)
	assert.Empty(t, plan.Blocked)
}

func TestResolveAgentReply_VisitedNonRequesterStillBlocked(t *testing.T) {
	emps := testEmployees()
	// 链：辛西亚(0) → 盖茨(1) → 奥利维亚(2)；奥利维亚 @ 回首跳的辛西亚（不是自己的派活人）→ 防环拦截。
	chain := NewChain("emp_cynthia").
		ForReply("emp_cynthia", "emp_gates").
		ForReply("emp_gates", "emp_olivia")
	require.Equal(t, 2, chain.Depth)
	require.Equal(t, "emp_gates", chain.RequesterID)

	plan := ResolveAgentReply(testGroup(), "emp_olivia", "@辛西亚 文案已出", chain, emps)
	assert.Empty(t, plan.Targets)
	require.Len(t, plan.Blocked, 1)
	assert.Contains(t, plan.Blocked[0], "防环保护")
	assert.Contains(t, plan.Blocked[0], "辛西亚")
}

func TestResolveAgentReply_DepthLimitBlocks(t *testing.T) {
	emps := testEmployees()
	// 深度 3 的回复再 @ 新员工 → 超过 MaxHops(3)，拦截
	chain := &ChainState{
		ID:      "chain-test",
		Depth:   3,
		Visited: map[string]bool{"emp_cynthia": true, "emp_gates": true, "emp_olivia": true, "emp_summer": true},
		MaxHops: 3,
	}
	plan := ResolveAgentReply(testGroup(), "emp_summer", "@斯特拉 帮我核对 PRD", chain, emps)
	assert.Empty(t, plan.Targets)
	require.Len(t, plan.Blocked, 1)
	assert.Contains(t, plan.Blocked[0], "3/3")
	assert.Contains(t, plan.Blocked[0], "斯特拉")
}

func TestResolveAgentReply_RequesterCallbackStillDepthLimited(t *testing.T) {
	emps := testEmployees()
	// 即使 @ 的是派活人，深度到顶也必须拦截（防止 A↔B 无限互 @）。
	chain := &ChainState{
		ID:          "chain-test",
		Depth:       3,
		Visited:     map[string]bool{"emp_cynthia": true, "emp_gates": true},
		RequesterID: "emp_cynthia",
		MaxHops:     3,
	}
	plan := ResolveAgentReply(testGroup(), "emp_gates", "@辛西亚 回报", chain, emps)
	assert.Empty(t, plan.Targets)
	require.Len(t, plan.Blocked, 1)
	assert.Contains(t, plan.Blocked[0], "3/3")
}

func TestChainState_ForReplySetsRequester(t *testing.T) {
	child := NewChain("emp_cynthia").ForReply("emp_cynthia", "emp_gates")
	assert.Equal(t, "emp_cynthia", child.RequesterID)
	grand := child.ForReply("emp_gates", "emp_olivia")
	assert.Equal(t, "emp_gates", grand.RequesterID)
	assert.Equal(t, "emp_cynthia", child.RequesterID, "父链不应被修改")
}

// TestRelayScenario_FullChain 模拟原型里的完整接力：
// 人类不 @（群主兜底）→ 辛西亚(0) @盖茨 → 盖茨(1) @奥利维亚 → 奥利维亚(2) @萨默 → 萨默(3) @斯特拉 被防环拦下。
func TestRelayScenario_FullChain(t *testing.T) {
	emps := testEmployees()
	conv := testGroup()

	// 人类消息：不 @ → 群主兜底
	humanPlan := ResolveHumanMessage(conv, "大家同步一下当前进度", emps)
	require.Len(t, humanPlan.Targets, 1)
	owner := humanPlan.Targets[0].EmployeeID
	assert.Equal(t, "emp_cynthia", owner)
	assert.Equal(t, ReasonOwnerFallback, humanPlan.Reason)

	step := func(from, text string, chain *ChainState) RoutePlan {
		p := ResolveAgentReply(conv, from, text, chain, emps)
		return p
	}

	// ① 辛西亚（depth 0）→ @盖茨（本场景固定 MaxHops=3，验证深度上限本身）
	chain0 := NewChain(owner)
	chain0.MaxHops = 3
	p1 := step("emp_cynthia", "收到，@盖茨 请继续推进。", chain0)
	require.Len(t, p1.Targets, 1)
	assert.Equal(t, "emp_gates", p1.Targets[0].EmployeeID)
	assert.Equal(t, 1, p1.Targets[0].Depth)

	// ② 盖茨（depth 1）→ @奥利维亚
	chain1 := chain0.ForTarget("emp_gates")
	require.Equal(t, 1, chain1.Depth)
	p2 := step("emp_gates", "技术方案定了。@奥利维亚 文案可以先准备。", chain1)
	require.Len(t, p2.Targets, 1)
	assert.Equal(t, "emp_olivia", p2.Targets[0].EmployeeID)
	assert.Equal(t, 2, p2.Targets[0].Depth)

	// ③ 奥利维亚（depth 2）→ @萨默
	chain2 := chain1.ForTarget("emp_olivia")
	require.Equal(t, 2, chain2.Depth)
	p3 := step("emp_olivia", "文案方向给到。@萨默 视觉这边麻烦确认。", chain2)
	require.Len(t, p3.Targets, 1)
	assert.Equal(t, "emp_summer", p3.Targets[0].EmployeeID)
	assert.Equal(t, 3, p3.Targets[0].Depth)

	// ④ 萨默（depth 3）→ @斯特拉：超过上限，被拦截
	chain3 := chain2.ForTarget("emp_summer")
	require.Equal(t, 3, chain3.Depth)
	p4 := step("emp_summer", "视觉规范如下。@斯特拉 帮我核对 PRD。", chain3)
	assert.Empty(t, p4.Targets)
	require.Len(t, p4.Blocked, 1)
	assert.True(t, strings.Contains(p4.Blocked[0], "3/3"))
	assert.True(t, strings.Contains(p4.Blocked[0], "斯特拉"))
	assert.Equal(t, chain0.ID, chain1.ID)
	assert.Equal(t, chain0.ID, chain2.ID)
	assert.Equal(t, chain0.ID, chain3.ID, "整条接力链共享同一个链 ID")
}

func TestChainState_ForTargetDoesNotMutateParent(t *testing.T) {
	root := NewChain("emp_cynthia")
	child := root.ForTarget("emp_gates")
	assert.Equal(t, 0, root.Depth)
	assert.False(t, root.Visited["emp_gates"], "父链不应被修改")
	assert.Equal(t, 1, child.Depth)
	assert.True(t, child.Visited["emp_gates"])
	assert.True(t, child.Visited["emp_cynthia"])
	assert.Equal(t, root.ID, child.ID)
}

func TestChainState_NilForTargetStartsNewChain(t *testing.T) {
	var c *ChainState
	child := c.ForTarget("emp_gates")
	require.NotNil(t, child)
	assert.Equal(t, 0, child.Depth)
	assert.True(t, child.Visited["emp_gates"])
	assert.NotEmpty(t, child.ID)
}

// ── 督促到期 & 上下文压缩 ─────────────────────────────────────────────────────

func TestNudgeDue(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	last := now.Add(-20 * time.Second)

	assert.False(t, NudgeDue(false, nil, 30, now), "未开启不督促")
	assert.False(t, NudgeDue(true, nil, 0, now), "间隔非法不督促")
	assert.True(t, NudgeDue(true, nil, 30, now), "从未执行过 → 立即到期")
	assert.False(t, NudgeDue(true, &last, 30, now), "20s < 30s 未到期")
	assert.True(t, NudgeDue(true, &last, 20, now), "20s >= 20s 到期")
	zero := time.Time{}
	assert.True(t, NudgeDue(true, &zero, 30, now), "零值 lastRun 视为从未执行")
}

func TestCompressTokens(t *testing.T) {
	assert.Equal(t, 0, CompressTokens(0))
	assert.Equal(t, 0, CompressTokens(-10))
	assert.Equal(t, 9200, CompressTokens(18400))
	assert.Equal(t, MinCompressedTokens, CompressTokens(1000), "不足下限按下限")
	assert.Equal(t, 900, CompressTokens(900))
}

// ── 接力链注册表 ─────────────────────────────────────────────────────────────

func TestChainRegistry_PutGetDelete(t *testing.T) {
	reg := NewChainRegistry()
	assert.Equal(t, 0, reg.Len())
	c := NewChain("emp_cynthia")
	reg.Put(c)
	assert.Equal(t, 1, reg.Len())
	got, ok := reg.Get(c.ID)
	require.True(t, ok)
	assert.Equal(t, c.ID, got.ID)
	reg.Delete(c.ID)
	assert.Equal(t, 0, reg.Len())
	_, ok = reg.Get(c.ID)
	assert.False(t, ok)
	// nil 安全
	reg.Put(nil)
	assert.Equal(t, 0, reg.Len())
}
