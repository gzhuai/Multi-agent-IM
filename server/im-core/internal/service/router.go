package service

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/multi-agent-im/im-core/internal/domain"
)

// ───────────────────────────────────────────────────────────────────────────
// v3 路由内核（P1-2）
//
// 职责（纯逻辑，不碰数据库 / 网络，便于单测）：
//   1. 解析 @提及（姓名 / 英文名 / handle / aliases，大小写不敏感，保序去重）
//   2. 人类消息路由：@谁触发谁；未 @ 时项目组由群主兜底；私聊直连对方员工
//   3. 员工回复的路由：只按显式 @ 触发 Agent→Agent 接力，带深度 / 访问过的防环保护
//   4. 督促巡检：只唤醒群主
//   5. 上下文压缩 / 督促到期等纯计算
//
// 参考 docs/POSITIONING-V3.md §5 与 docs/V3-WORK-ORDER.md §5。
// ───────────────────────────────────────────────────────────────────────────

// MaxRelayHops 是 Agent→Agent 接力允许的最大深度。
// 允许「回报派活人」的多轮协作（派活 → 回报 → 修订 → 再回报），所以留出多轮余量；
// 单个链内同一员工仍受 visited 保护（只有派活人可以回环），到顶后由防环拦截。
const MaxRelayHops = 8

// RouteReason 说明一次触发的来源。
type RouteReason string

const (
	ReasonMention       RouteReason = "mention"        // 人类 @ 了某员工
	ReasonOwnerFallback RouteReason = "owner_fallback" // 人类未 @，群主兜底
	ReasonDM            RouteReason = "dm"             // 私聊直连
	ReasonRelay         RouteReason = "relay"          // 员工 @ 员工（接力）
	ReasonNudge         RouteReason = "nudge"          // 群主督促巡检
	ReasonWrapup        RouteReason = "wrapup"         // 结项：请求群主输出结项汇报卡
	ReasonNone          RouteReason = "none"
)

// TriggerTarget 是一个需要被唤醒的员工。
type TriggerTarget struct {
	EmployeeID     string
	Depth          int
	Reason         RouteReason
	FromEmployeeID string // 接力的上游员工（仅 ReasonRelay 时有值）
}

// RoutePlan 是路由结果。
type RoutePlan struct {
	ChainID   string
	Targets   []TriggerTarget
	RouteText string   // 写到消息 meta.chips 的人类可读路由说明
	Blocked   []string // 防环拦截说明（应作为系统消息发出）
	Reason    RouteReason
}

// ConversationView 是路由所需的最小会话视图。
type ConversationView struct {
	ID                string
	Type              string // group | project | department | direct
	OwnerID           string
	MemberEmployeeIDs []string
	PeerEmployeeID    string // 私聊时的对方员工（人类发消息时用）
}

// IsDirect 判断是否私聊。
func (c ConversationView) IsDirect() bool { return c.Type == "direct" }

// IsGroupLike 判断是否群形态（项目组 / 群 / 部门）。
func (c ConversationView) IsGroupLike() bool { return !c.IsDirect() }

// ── @提及解析 ───────────────────────────────────────────────────────────────

// ParseMentions 从文本里解析被 @ 的员工 ID。
// 规则：匹配 @ + 任一名字键（姓名 / 英文名 / handle / aliases，大小写不敏感、忽略空格差异），
// 结果按首次出现位置排序并去重。employees 传入全体员工（调用方再按频道成员过滤）。
func ParseMentions(text string, employees []domain.Employee) []string {
	lower := strings.ToLower(text)
	type hit struct {
		id  string
		pos int
	}
	var hits []hit
	seen := map[string]bool{}
	for _, e := range employees {
		if seen[e.ID] {
			continue
		}
		best := -1
		for _, key := range mentionKeys(e) {
			idx := strings.Index(lower, "@"+key)
			if idx < 0 {
				continue
			}
			if best < 0 || idx < best {
				best = idx
			}
		}
		if best >= 0 {
			seen[e.ID] = true
			hits = append(hits, hit{id: e.ID, pos: best})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].pos < hits[j].pos })
	out := make([]string, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.id)
	}
	return out
}

// mentionKeys 生成一个员工的可匹配名字键（小写；同时包含去空格版本）。
func mentionKeys(e domain.Employee) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		out = append(out, s)
	}
	for _, raw := range e.MentionKeys() {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		add(raw)
		if compact := strings.ReplaceAll(raw, " ", ""); compact != raw {
			add(compact)
		}
		if withDash := strings.ReplaceAll(raw, " ", "-"); withDash != raw {
			add(withDash)
		}
	}
	return out
}

// ── 人类消息路由 ─────────────────────────────────────────────────────────────

// ResolveHumanMessage 决定一条人类消息应该唤醒哪些员工。
//   - 私聊：直连对方员工
//   - 群 / 项目组：@ 了员工 → 只唤醒被 @ 的成员（过滤掉非成员）
//   - 否则 → 群主兜底；没有群主 → 不触发任何人
func ResolveHumanMessage(conv ConversationView, text string, employees []domain.Employee) RoutePlan {
	byID := employeeIndex(employees)

	if conv.IsDirect() {
		peer := conv.PeerEmployeeID
		if peer == "" {
			return RoutePlan{Reason: ReasonNone, RouteText: "私聊对象缺失 → 无人响应"}
		}
		name := employeeName(byID, peer)
		return RoutePlan{
			Reason:    ReasonDM,
			RouteText: fmt.Sprintf("私聊直连：%s", name),
			Targets:   []TriggerTarget{{EmployeeID: peer, Depth: 0, Reason: ReasonDM}},
		}
	}

	mentions := ParseMentions(text, employees)
	members := toSet(conv.MemberEmployeeIDs)
	targets := make([]TriggerTarget, 0, len(mentions))
	var names []string
	for _, id := range mentions {
		if len(members) > 0 && !members[id] {
			continue // 被 @ 的员工不在本群 → 忽略
		}
		targets = append(targets, TriggerTarget{EmployeeID: id, Depth: 0, Reason: ReasonMention})
		names = append(names, employeeName(byID, id))
	}
	if len(targets) > 0 {
		return RoutePlan{
			Reason:    ReasonMention,
			RouteText: fmt.Sprintf("@定向触发：%s（只唤醒被 @ 的员工）", strings.Join(names, "、")),
			Targets:   targets,
		}
	}

	if conv.OwnerID != "" {
		name := employeeName(byID, conv.OwnerID)
		return RoutePlan{
			Reason:    ReasonOwnerFallback,
			RouteText: fmt.Sprintf("未 @ → 群主兜底：%s", name),
			Targets:   []TriggerTarget{{EmployeeID: conv.OwnerID, Depth: 0, Reason: ReasonOwnerFallback}},
		}
	}

	return RoutePlan{Reason: ReasonNone, RouteText: "未 @ 且群组没有群主 → 无人响应"}
}

// ── 督促路由 ─────────────────────────────────────────────────────────────────

// ResolveNudge 返回督促巡检的目标（只有群主）。
func ResolveNudge(conv ConversationView, employees []domain.Employee) RoutePlan {
	if conv.OwnerID == "" {
		return RoutePlan{Reason: ReasonNone, RouteText: "该群没有群主，无法督促"}
	}
	name := employeeName(employeeIndex(employees), conv.OwnerID)
	return RoutePlan{
		Reason:    ReasonNudge,
		RouteText: fmt.Sprintf("督促巡检 → 群主 %s", name),
		Targets:   []TriggerTarget{{EmployeeID: conv.OwnerID, Depth: 0, Reason: ReasonNudge}},
	}
}

// ── Agent → Agent 接力 + 防环 ────────────────────────────────────────────────

// ChainState 是一条接力链的状态快照。
//   - ID：链 ID（同一轮接力共享）
//   - Depth：当前这条回复的触发深度（人类直接触发 = 0）
//   - Visited：本轮接力中已经被触发过的员工（含当前回复者）
//   - MaxHops：允许的最大接力深度（默认 MaxRelayHops）
//   - RequesterID：触发当前回复者的上游员工；回复里 @ 回 TA 属于「回报」，允许回环
type ChainState struct {
	ID          string
	Depth       int
	Visited     map[string]bool
	MaxHops     int
	RequesterID string
}

// NewChain 为一次人类触发的首个员工创建接力链。
func NewChain(firstEmployeeID string) *ChainState {
	return &ChainState{
		ID:      "chain-" + uuid.NewString()[:8],
		Depth:   0,
		Visited: map[string]bool{firstEmployeeID: true},
		MaxHops: MaxRelayHops,
	}
}

// ForTarget 返回「被该员工接力触发」时应携带的子链状态（深度 +1，visited 追加该员工）。
func (c *ChainState) ForTarget(targetID string) *ChainState {
	if c == nil {
		return NewChain(targetID)
	}
	max := c.MaxHops
	if max <= 0 {
		max = MaxRelayHops
	}
	visited := make(map[string]bool, len(c.Visited)+1)
	for k, v := range c.Visited {
		visited[k] = v
	}
	visited[targetID] = true
	return &ChainState{ID: c.ID, Depth: c.Depth + 1, Visited: visited, MaxHops: max}
}

// ForReply 返回「senderID 的回复触发 targetID」的子链状态：RequesterID 记下派活人，
// 供 targetID 回复时判断「@ 回派活人」是正常回报（放行）还是回环（拦截）。
func (c *ChainState) ForReply(senderID, targetID string) *ChainState {
	next := c.ForTarget(targetID)
	next.RequesterID = senderID
	return next
}

// ResolveAgentReply 根据员工回复文本里的 @，决定是否继续触发其他员工（接力）。
// 规则：
//   - 不 @ 自己；群 / 项目组里可以 @ 不在本群的同事（跨群协作，如员工 @COO 同步待办），
//     私聊里仍只允许本会话成员（避免把第三人员工拉进私聊）
//   - nextDepth = chain.Depth + 1
//   - nextDepth > maxHops → 拦截（写入 Blocked）
//   - 目标已在 Visited 中：若目标是当前回复者的派活人（chain.RequesterID）→ 视为回报，放行；
//     否则 → 跳过（写入 Blocked）
//   - 否则 → Targets（Reason=relay，FromEmployeeID=from）
//
// 调用方对每个 target 使用 chain.ForReply(from, target.EmployeeID) 作为下一跳的链状态。
func ResolveAgentReply(conv ConversationView, fromEmployeeID, text string, chain *ChainState, employees []domain.Employee) RoutePlan {
	if chain == nil {
		chain = NewChain(fromEmployeeID)
	}
	maxHops := chain.MaxHops
	if maxHops <= 0 {
		maxHops = MaxRelayHops
	}
	byID := employeeIndex(employees)

	mentions := ParseMentions(text, employees)
	members := toSet(conv.MemberEmployeeIDs)

	plan := RoutePlan{ChainID: chain.ID, Reason: ReasonNone}
	nextDepth := chain.Depth + 1
	for _, id := range mentions {
		if id == fromEmployeeID {
			continue
		}
		// 群 / 项目组允许跨群 @（员工可以直接同步给不在本群的同事，比如 @COO）；
		// 私聊仍只允许触发本会话成员。
		if !conv.IsGroupLike() && len(members) > 0 && !members[id] {
			continue
		}
		name := employeeName(byID, id)
		if nextDepth > maxHops {
			plan.Blocked = append(plan.Blocked, fmt.Sprintf(
				"⛔ 防环保护：本轮接力深度已达上限 %d/%d，未继续触发 %s（如仍需协作，请人类重新 @ 或发起督促开启新一轮）", maxHops, maxHops, name))
			continue
		}
		if chain.Visited[id] && id != chain.RequesterID {
			plan.Blocked = append(plan.Blocked, fmt.Sprintf(
				"⛔ 防环保护：%s 已在本轮接力中出现过，跳过重复触发", name))
			continue
		}
		plan.Targets = append(plan.Targets, TriggerTarget{
			EmployeeID: id, Depth: nextDepth, Reason: ReasonRelay, FromEmployeeID: fromEmployeeID,
		})
	}
	if len(plan.Targets) > 0 {
		plan.Reason = ReasonRelay
	}
	return plan
}

// ── 催促 / 上下文 纯计算 ─────────────────────────────────────────────────────

// NudgeDue 判断某个项目组在 now 时刻是否该执行督促巡检。
func NudgeDue(enabled bool, lastRun *time.Time, intervalSeconds int, now time.Time) bool {
	if !enabled || intervalSeconds <= 0 {
		return false
	}
	if lastRun == nil || lastRun.IsZero() {
		return true
	}
	return now.Sub(*lastRun) >= time.Duration(intervalSeconds)*time.Second
}

// MinCompressedTokens 是上下文压缩后的最小估算用量，防止压到 0。
const MinCompressedTokens = 900

// CompressTokens 返回上下文压缩后的 token 估算值（约减半，下限 MinCompressedTokens；0 仍为 0）。
func CompressTokens(tokens int) int {
	if tokens <= 0 {
		return 0
	}
	out := tokens / 2
	if out < MinCompressedTokens {
		out = MinCompressedTokens
	}
	return out
}

// ── 接力链注册表（进程内） ───────────────────────────────────────────────────

// ChainRegistry 保存进行中的接力链（单实例 im-core 的内存注册表；完整审计走 audit_logs）。
type ChainRegistry struct {
	mu      sync.Mutex
	chains  map[string]*ChainState            // chainID → 最新链状态
	targets map[string]map[string]*ChainState // chainID → targetEmployeeID → 触发该员工时的链状态
}

// NewChainRegistry 创建接力链注册表。
func NewChainRegistry() *ChainRegistry {
	return &ChainRegistry{
		chains:  make(map[string]*ChainState),
		targets: make(map[string]map[string]*ChainState),
	}
}

// PutForTarget 记录「某条链触发某个员工时」的链状态快照（供该员工回复时做防环判断）。
func (r *ChainRegistry) PutForTarget(chainID, targetEmployeeID string, c *ChainState) {
	if chainID == "" || targetEmployeeID == "" || c == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.targets[chainID] == nil {
		r.targets[chainID] = make(map[string]*ChainState)
	}
	r.targets[chainID][targetEmployeeID] = c
	r.chains[chainID] = c
}

// GetForTarget 取回「某条链触发某个员工时」的链状态快照。
func (r *ChainRegistry) GetForTarget(chainID, targetEmployeeID string) (*ChainState, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	byEmp, ok := r.targets[chainID]
	if !ok {
		return nil, false
	}
	c, ok := byEmp[targetEmployeeID]
	return c, ok
}

// Put 记录链状态（以链 ID 为键）。
func (r *ChainRegistry) Put(c *ChainState) {
	if c == nil || c.ID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.chains[c.ID] = c
}

// Get 取回链状态。
func (r *ChainRegistry) Get(id string) (*ChainState, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.chains[id]
	return c, ok
}

// Delete 移除链状态。
func (r *ChainRegistry) Delete(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.chains, id)
}

// Len 返回当前登记的链数量（用于测试 / 监控）。
func (r *ChainRegistry) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.chains)
}

// ── helpers ─────────────────────────────────────────────────────────────────

func employeeIndex(employees []domain.Employee) map[string]domain.Employee {
	idx := make(map[string]domain.Employee, len(employees))
	for _, e := range employees {
		idx[e.ID] = e
	}
	return idx
}

func employeeName(idx map[string]domain.Employee, id string) string {
	if e, ok := idx[id]; ok && e.Name != "" {
		return e.Name
	}
	return id
}

func toSet(ids []string) map[string]bool {
	if len(ids) == 0 {
		return nil
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set
}
