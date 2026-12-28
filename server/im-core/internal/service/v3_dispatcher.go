package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/multi-agent-im/im-core/internal/domain"
)

// ───────────────────────────────────────────────────────────────────────────
// v3 调度接线：把路由内核接到真实世界。
//
//   人类消息 → ResolveHumanMessage → 查员工/安置 → POST {adapter-host}/adapters/{platform}/send
//   员工回复（/api/messages/ingest）→ ResolveAgentReply → 防环系统消息 / 继续接力
//   督促巡检 → DispatchNudge（群主）
//
// Adapter Host 的回复经 POST /api/messages/ingest 回到 im-core，再进入 DispatchAgentMessage。
// ───────────────────────────────────────────────────────────────────────────

// V3DispatchStore 是调度器所需的持久化接口（*repository.PostgresStore 实现）。
type V3DispatchStore interface {
	GetChannelRoutingInfo(ctx context.Context, channelID string) (*domain.ChannelRoutingInfo, error)
	ListEmployees(ctx context.Context) ([]domain.Employee, error)
	GetChannelSettings(ctx context.Context, channelID string) (*domain.ConversationSettings, error)
	ListChannelMessages(ctx context.Context, channelID string, limit int) ([]domain.Message, error)
}

// MessageSink 把消息广播出去（*handler.Hub 实现：落库 + 推送 WS）。
type MessageSink interface {
	BroadcastMessage(msg *domain.Message)
}

// ChannelEventSink 把事件广播到频道（*handler.Hub 实现：WS agent_event / route_info）。
type ChannelEventSink interface {
	BroadcastEvent(channelID string, payload []byte)
}

// AdapterSender 把消息信封送给 Adapter Host（*HTTPAdapterSender 实现；测试可替换）。
type AdapterSender interface {
	Send(ctx context.Context, platform string, placement map[string]any, envelope map[string]any) error
}

// ── HTTP Adapter Sender ──────────────────────────────────────────────────────

// HTTPAdapterSender 通过 HTTP 调用 Adapter Host（agent-runtime）的
// POST /adapters/{platform}/send。
type HTTPAdapterSender struct {
	baseURL string
	client  *http.Client
}

// NewHTTPAdapterSender 构造 HTTP 发送器。超时默认 3600s（长任务/CLI 执行可能很久）。
func NewHTTPAdapterSender(baseURL string, clients ...*http.Client) *HTTPAdapterSender {
	c := &http.Client{Timeout: 3600 * time.Second}
	if len(clients) > 0 && clients[0] != nil {
		c = clients[0]
	}
	return &HTTPAdapterSender{baseURL: strings.TrimRight(baseURL, "/"), client: c}
}

// Send 实现 AdapterSender。
func (s *HTTPAdapterSender) Send(ctx context.Context, platform string, placement map[string]any, envelope map[string]any) error {
	body, err := json.Marshal(map[string]any{"placement": placement, "envelope": envelope})
	if err != nil {
		return fmt.Errorf("marshal adapter send body: %w", err)
	}
	u := fmt.Sprintf("%s/adapters/%s/send", s.baseURL, url.PathEscape(platform))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create adapter request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("adapter host unreachable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("adapter host %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

// ── V3Dispatcher ─────────────────────────────────────────────────────────────

// V3Dispatcher 把 v3 路由内核接到 Adapter Host / Hub。
type V3Dispatcher struct {
	store       V3DispatchStore
	sender      AdapterSender
	sink        MessageSink
	events      ChannelEventSink
	chains      *ChainRegistry
	recentLimit int

	// 同一员工同一时刻只跑一轮（不同员工互不阻塞、可并行）；避免同一
	// OpenClaw/Hermes session 被并发写坏，也避免督促巡检在员工执行中叠任务。
	lockMu   sync.Mutex
	empLocks map[string]*sync.Mutex
}

// NewV3Dispatcher 构造调度器。sink/events 可为 nil（仅测试用），chains 可省略（自动新建）。
func NewV3Dispatcher(store V3DispatchStore, sender AdapterSender, sink MessageSink, events ChannelEventSink, chains ...*ChainRegistry) *V3Dispatcher {
	reg := NewChainRegistry()
	if len(chains) > 0 && chains[0] != nil {
		reg = chains[0]
	}
	return &V3Dispatcher{
		store: store, sender: sender, sink: sink, events: events, chains: reg, recentLimit: 10,
		empLocks: make(map[string]*sync.Mutex),
	}
}

// employeeLock 返回某个员工的执行锁（懒创建）。
func (d *V3Dispatcher) employeeLock(employeeID string) *sync.Mutex {
	d.lockMu.Lock()
	defer d.lockMu.Unlock()
	if d.empLocks == nil {
		d.empLocks = make(map[string]*sync.Mutex)
	}
	mu, ok := d.empLocks[employeeID]
	if !ok {
		mu = &sync.Mutex{}
		d.empLocks[employeeID] = mu
	}
	return mu
}

// Chains 返回接力链注册表（测试 / 监控用）。
func (d *V3Dispatcher) Chains() *ChainRegistry { return d.chains }

// DispatchHumanMessage 是人类消息的 v3 入口：解析路由 → 给目标员工发信封。
// 返回值用于日志（plan.RouteText）。只有人类消息会触发路由；system（督促 chip / 防环提示）
// 与 agent 消息都不会走「未 @ → 群主兜底」，否则平台提示会把群主反复唤醒。
func (d *V3Dispatcher) DispatchHumanMessage(ctx context.Context, msg *domain.Message) RoutePlan {
	if d == nil || d.store == nil || msg == nil || msg.SenderType != "human" {
		return RoutePlan{Reason: ReasonNone}
	}
	info, err := d.store.GetChannelRoutingInfo(ctx, msg.ChannelID)
	if err != nil {
		log.Printf("[v3] routing info error for %s: %v", msg.ChannelID, err)
		return RoutePlan{Reason: ReasonNone}
	}
	if info == nil {
		log.Printf("[v3] channel %s not found", msg.ChannelID)
		return RoutePlan{Reason: ReasonNone}
	}
	employees, err := d.store.ListEmployees(ctx)
	if err != nil {
		log.Printf("[v3] list employees error: %v", err)
		return RoutePlan{Reason: ReasonNone}
	}
	conv := conversationFromInfo(info)
	plan := ResolveHumanMessage(conv, msg.Content, employees)
	d.emitRouteInfo(msg, plan)

	// 多个目标并行唤醒：一个员工跑真实 CLI 可能要几分钟，串行会让后面的员工一直空闲。
	var wg sync.WaitGroup
	for _, t := range plan.Targets {
		emp := findEmployee(employees, t.EmployeeID)
		if emp == nil || emp.Placement == nil {
			log.Printf("[v3] target %s has no placement, skipped", t.EmployeeID)
			continue
		}
		chain := NewChain(t.EmployeeID)
		d.chains.PutForTarget(chain.ID, t.EmployeeID, chain)
		wg.Add(1)
		go func(emp *domain.Employee, chain *ChainState) {
			defer wg.Done()
			d.sendEnvelope(ctx, info, msg, emp, plan.Reason, chain, "")
		}(emp, chain)
	}
	wg.Wait()
	return plan
}

// OnAgentMessage 对每条员工回复做平台级观察（在接力路由之前调用）。
// 目前：群主输出【结项汇报】= 目标模式收口 → 自动关闭该频道的督促巡检，避免睡前进的目标模式
// 做完后还一直空转烧 Token。
func (d *V3Dispatcher) OnAgentMessage(ctx context.Context, msg *domain.Message) {
	if d == nil || d.store == nil || msg == nil || msg.SenderType != "agent" {
		return
	}
	if !strings.Contains(msg.Content, "【结项汇报】") {
		return
	}
	info, err := d.store.GetChannelRoutingInfo(ctx, msg.ChannelID)
	if err != nil || info == nil || info.OwnerID == "" || info.OwnerID != msg.SenderID {
		return // 只认群主的结项汇报（员工做子任务也会输出结项汇报，不能误关整个频道的督促）
	}
	stopper, ok := d.store.(interface {
		AutoStopNudge(context.Context, string) (bool, error)
	})
	if !ok {
		return
	}
	stopped, err := stopper.AutoStopNudge(ctx, msg.ChannelID)
	if err != nil {
		log.Printf("[v3] auto stop nudge error for %s: %v", msg.ChannelID, err)
		return
	}
	if stopped {
		d.broadcastSystem(msg.ChannelID, "✅ 已收到群主结项汇报 · 自动关闭督促巡检（目标模式收口）", "wrapup")
	}
}

// DispatchAgentMessage 处理员工回复：根据 @ 提及继续接力，并在防环拦截时发系统消息。
// 回复来自 /api/messages/ingest（adapter 回传），带 meta.chain_id / depth / from_employee_id。
func (d *V3Dispatcher) DispatchAgentMessage(ctx context.Context, msg *domain.Message) {
	if d == nil || d.store == nil || msg == nil || msg.SenderType != "agent" {
		return
	}
	info, err := d.store.GetChannelRoutingInfo(ctx, msg.ChannelID)
	if err != nil {
		log.Printf("[v3] relay routing info error: %v", err)
		return
	}
	if info == nil {
		return
	}
	employees, err := d.store.ListEmployees(ctx)
	if err != nil {
		log.Printf("[v3] relay list employees error: %v", err)
		return
	}
	conv := conversationFromInfo(info)
	chain := d.chainForReply(msg)
	plan := ResolveAgentReply(conv, msg.SenderID, msg.Content, chain, employees)

	for _, note := range plan.Blocked {
		d.broadcastSystem(msg.ChannelID, note, "blocked")
	}
	var wg sync.WaitGroup
	for _, t := range plan.Targets {
		emp := findEmployee(employees, t.EmployeeID)
		if emp == nil || emp.Placement == nil {
			continue
		}
		next := chain.ForReply(msg.SenderID, emp.ID)
		d.chains.PutForTarget(chain.ID, emp.ID, next)
		wg.Add(1)
		go func(emp *domain.Employee, next *ChainState) {
			defer wg.Done()
			d.sendEnvelope(ctx, info, msg, emp, ReasonRelay, next, msg.SenderID)
		}(emp, next)
	}
	wg.Wait()
}

// DispatchNudge 把一次督促巡检真实下发到群主（经 Adapter Host）。
// 群主正在执行上一轮任务时跳过本次（不叠任务）；其余情况异步调用方应避免阻塞定时器。
func (d *V3Dispatcher) DispatchNudge(ctx context.Context, channelID, ownerID string, checks int) error {
	if d == nil || d.store == nil {
		return fmt.Errorf("dispatcher not configured")
	}
	info, err := d.store.GetChannelRoutingInfo(ctx, channelID)
	if err != nil {
		return err
	}
	if info == nil {
		return ErrChannelNotFound
	}
	employees, err := d.store.ListEmployees(ctx)
	if err != nil {
		return err
	}
	owner := findEmployee(employees, ownerID)
	if owner == nil || owner.Placement == nil {
		return fmt.Errorf("owner %s has no placement", ownerID)
	}
	nudgeMsg := &domain.Message{
		ID:         uuid.NewString(),
		ChannelID:  channelID,
		SenderID:   "system",
		SenderType: "system",
		SenderName: "系统",
		Content:    buildNudgeText(info, employees, owner),
		CreatedAt:  time.Now(),
	}
	chain := NewChain(owner.ID)
	d.chains.PutForTarget(chain.ID, owner.ID, chain)

	mu := d.employeeLock(owner.ID)
	if !mu.TryLock() {
		d.broadcastSystem(channelID, fmt.Sprintf("⏳ 督促巡检 #%d 跳过：群主 %s 正在执行中", checks, owner.Name), "nudge")
		return nil
	}
	defer mu.Unlock()
	d.broadcastSystem(channelID, fmt.Sprintf("📋 督促巡检 #%d → 群主 %s", checks, owner.Name), "nudge")
	d.sendEnvelopeLocked(ctx, info, nudgeMsg, owner, ReasonNudge, chain, "")
	return nil
}

// buildNudgeText 组装督促巡检正文：把频道成员的实时状态（IDLE / WORKING / ...）交给群主，
// 避免群主在员工实际空闲时凭"还在截止时间内"回复「无需督促」。
func buildNudgeText(info *domain.ChannelRoutingInfo, employees []domain.Employee, owner *domain.Employee) string {
	var b strings.Builder
	b.WriteString("【督促巡检】请对照下方「频道成员实时状态」逐人核对，并直接推进：\n")
	b.WriteString("· IDLE（空闲）= 此刻没有在跑任务，不等于已完成。空闲且有未交付任务的成员，请在回复里用 @姓名 直接派下一步（可一次 @ 多人，系统会并行唤醒他们）。\n")
	b.WriteString("· THINKING / WORKING / WAITING = 正在干活或等审批/回报，不要重复 @ 打扰。\n")
	b.WriteString("· 只有所有交付物都确认产出时，不要只回复「无需督促」：请按平台约定格式输出【结项汇报】（完成 / 做了什么 / 产出位置 / 待你确认的口径或事项 / 待排版内容），平台会渲染成汇报卡片。\n")
	b.WriteString("· 连续无进展或需要拍板 → 在回复里明确提醒人类介入。\n")
	var lines []string
	for _, id := range info.MemberEmployeeIDs {
		emp := findEmployee(employees, id)
		if emp == nil {
			continue
		}
		line := fmt.Sprintf("- %s", emp.Name)
		if emp.Role != "" {
			line += fmt.Sprintf("（%s）", emp.Role)
		}
		line += "：" + nudgeStatusLabel(emp.Status)
		if owner != nil && emp.ID == owner.ID {
			line += " · 你（群主）"
		}
		lines = append(lines, line)
	}
	if len(lines) > 0 {
		b.WriteString("\n频道成员实时状态：\n")
		b.WriteString(strings.Join(lines, "\n"))
	}
	return b.String()
}

func nudgeStatusLabel(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "THINKING":
		return "THINKING（思考中）"
	case "WORKING":
		return "WORKING（执行中）"
	case "WAITING":
		return "WAITING（等待审批/回报）"
	default:
		return "IDLE（空闲）"
	}
}

// wrapUpPromptText 是「结项汇报」请求正文（发送给群主；平台会解析回复里的【结项汇报】渲染成卡片）。
const wrapUpPromptText = `【结项汇报请求】本频道现在进入结项收尾。请基于当前频道里全部已完成的工作与真实交付物，立即输出一条「结项汇报」（平台会把它渲染成汇报卡片；不要用代码块包围）：

【结项汇报】
完成：<一句话说明完成了什么>
做了什么：
- <关键步骤 / 分工 / 修订过程>
产出位置：
- <文件路径或链接>（对应哪份产出）
待你确认的口径/事项：
- <需要人类拍板的问题；没有就写「无」>
待排版内容：
- <需要人类排版/上屏的内容；没有就写「无」>

只汇报实际已经产出的内容，不要编造；没有的项写「无」。`

// DispatchWrapUp 请求群主输出结项汇报卡（新开一条接力链，reason=wrapup）。
// 群主正在执行上一轮任务时返回 ErrEmployeeBusy（同时发一条系统提示，由调用方提示稍后重试）。
func (d *V3Dispatcher) DispatchWrapUp(ctx context.Context, channelID string) error {
	if d == nil || d.store == nil {
		return fmt.Errorf("dispatcher not configured")
	}
	info, err := d.store.GetChannelRoutingInfo(ctx, channelID)
	if err != nil {
		return err
	}
	if info == nil {
		return ErrChannelNotFound
	}
	if strings.TrimSpace(info.OwnerID) == "" {
		return fmt.Errorf("%w: channel has no owner", ErrInvalidArgument)
	}
	employees, err := d.store.ListEmployees(ctx)
	if err != nil {
		return err
	}
	owner := findEmployee(employees, info.OwnerID)
	if owner == nil || owner.Placement == nil {
		return fmt.Errorf("owner %s has no placement", info.OwnerID)
	}
	msg := &domain.Message{
		ID:         uuid.NewString(),
		ChannelID:  channelID,
		SenderID:   "system",
		SenderType: "system",
		SenderName: "系统",
		Content:    wrapUpPromptText,
		CreatedAt:  time.Now(),
	}
	chain := NewChain(owner.ID)
	d.chains.PutForTarget(chain.ID, owner.ID, chain)

	mu := d.employeeLock(owner.ID)
	if !mu.TryLock() {
		d.broadcastSystem(channelID, fmt.Sprintf("⏳ 群主 %s 正在执行中，请稍后再请求结项汇报", owner.Name), "wrapup")
		return ErrEmployeeBusy
	}
	defer mu.Unlock()
	d.broadcastSystem(channelID, fmt.Sprintf("🧾 已请求群主 %s 输出结项汇报", owner.Name), "wrapup")
	d.sendEnvelopeLocked(ctx, info, msg, owner, ReasonWrapup, chain, "")
	return nil
}

// ── 内部 ─────────────────────────────────────────────────────────────────────

// systemSenderID 是系统消息（防环提示 / 督促等）写入数据库时使用的发送者 UUID
// （messages.sender_id 为 UUID NOT NULL；前端对 sender_type=system 不展示头像/名字）。
const systemSenderID = "00000000-0000-4000-8000-000000000000"

func (d *V3Dispatcher) chainForReply(msg *domain.Message) *ChainState {
	chainID, depth, fromID := "", 0, ""
	if msg.Meta != nil {
		chainID, depth, fromID = msg.Meta.ChainID, msg.Meta.Depth, msg.Meta.FromEmployeeID
	}
	if chainID != "" {
		if c, ok := d.chains.GetForTarget(chainID, msg.SenderID); ok && c.Depth == depth {
			return c
		}
		// 注册表里没有对应快照（重启 / 分支交错）：按 meta 重建（保留深度保护）
		visited := map[string]bool{msg.SenderID: true}
		if fromID != "" {
			visited[fromID] = true
		}
		return &ChainState{ID: chainID, Depth: depth, Visited: visited, MaxHops: MaxRelayHops, RequesterID: fromID}
	}
	return NewChain(msg.SenderID)
}

func (d *V3Dispatcher) sendEnvelope(
	ctx context.Context,
	info *domain.ChannelRoutingInfo,
	msg *domain.Message,
	emp *domain.Employee,
	reason RouteReason,
	chain *ChainState,
	fromEmpID string,
) {
	// 同一员工串行（等前一轮结束），不同员工并行。
	mu := d.employeeLock(emp.ID)
	mu.Lock()
	defer mu.Unlock()
	d.sendEnvelopeLocked(ctx, info, msg, emp, reason, chain, fromEmpID)
}

// sendEnvelopeLocked 要求调用方已持有 employeeLock(emp.ID)。
func (d *V3Dispatcher) sendEnvelopeLocked(
	ctx context.Context,
	info *domain.ChannelRoutingInfo,
	msg *domain.Message,
	emp *domain.Employee,
	reason RouteReason,
	chain *ChainState,
	fromEmpID string,
) {
	if d.sender == nil {
		return
	}
	settings, err := d.store.GetChannelSettings(ctx, msg.ChannelID)
	if err != nil {
		log.Printf("[v3] settings error for %s: %v", msg.ChannelID, err)
	}
	var ann domain.Announcement
	approvalMode := "always"
	if settings != nil {
		ann = settings.Announcement
		if settings.ApprovalMode == "off" {
			approvalMode = "off"
		}
	}
	recent, err := d.store.ListChannelMessages(ctx, msg.ChannelID, d.recentLimit+1)
	if err != nil {
		log.Printf("[v3] recent messages error for %s: %v", msg.ChannelID, err)
	}
	var docs []domain.ChannelDocument
	if lister, ok := d.store.(interface {
		ListChannelDocuments(context.Context, string) ([]domain.ChannelDocument, error)
	}); ok {
		if ds, derr := lister.ListChannelDocuments(ctx, msg.ChannelID); derr == nil {
			docs = ds
		} else {
			log.Printf("[v3] documents error for %s: %v", msg.ChannelID, derr)
		}
	}
	env := BuildDispatchEnvelope(EnvelopeOptions{
		Message: msg, ChannelType: info.Type, Target: emp, OwnerID: info.OwnerID,
		Reason: reason, Announcement: ann, Recent: recent, Documents: docs, Chain: chain,
		FromEmployeeID: fromEmpID, Limit: d.recentLimit,
	})
	if ctxMap, ok := env["context"].(map[string]any); ok {
		ctxMap["approval"] = map[string]any{"mode": approvalMode}
	}
	if err := d.sender.Send(ctx, platformAdapterName(emp.Platform), placementToMap(emp.Placement, emp), env); err != nil {
		log.Printf("[v3] send to %s (%s) failed: %v", emp.ID, emp.Platform, err)
	}
}

func (d *V3Dispatcher) broadcastSystem(channelID, text, chipType string) {
	if d.sink == nil || strings.TrimSpace(text) == "" {
		return
	}
	var meta *domain.MessageMeta
	if chipType != "" {
		meta = &domain.MessageMeta{Chips: []domain.MessageChip{{Type: chipType, Text: text}}}
	}
	d.sink.BroadcastMessage(&domain.Message{
		ID:         uuid.NewString(),
		ChannelID:  channelID,
		SenderID:   systemSenderID,
		SenderType: "system",
		SenderName: "系统",
		Content:    text,
		Meta:       meta,
		CreatedAt:  time.Now(),
	})
}

func (d *V3Dispatcher) emitRouteInfo(msg *domain.Message, plan RoutePlan) {
	if d.events == nil || msg == nil {
		return
	}
	targets := make([]string, 0, len(plan.Targets))
	for _, t := range plan.Targets {
		targets = append(targets, t.EmployeeID)
	}
	payload, err := json.Marshal(map[string]any{
		"type":       "route_info",
		"message_id": msg.ID,
		"channel_id": msg.ChannelID,
		"reason":     string(plan.Reason),
		"route":      plan.RouteText,
		"targets":    targets,
	})
	if err != nil {
		return
	}
	d.events.BroadcastEvent(msg.ChannelID, payload)
}

// ── 纯函数：信封构建 ─────────────────────────────────────────────────────────

// EnvelopeOptions 是 BuildDispatchEnvelope 的输入。
type EnvelopeOptions struct {
	Message        *domain.Message
	ChannelType    string
	Target         *domain.Employee
	OwnerID        string
	Reason         RouteReason
	Announcement   domain.Announcement
	Recent         []domain.Message
	Documents      []domain.ChannelDocument
	Chain          *ChainState
	FromEmployeeID string
	Limit          int
}

// compactDocumentsForEnvelope 把频道文档压缩进信封 context.documents
// （最多 6 份、单文档 2000 字符、总计 8000 字符，避免上下文爆炸）。
func compactDocumentsForEnvelope(docs []domain.ChannelDocument) []map[string]any {
	const maxDocs = 6
	const maxDocRunes = 2000
	const maxTotalRunes = 8000
	out := make([]map[string]any, 0, len(docs))
	total := 0
	for _, d := range docs {
		if len(out) >= maxDocs {
			break
		}
		name := strings.TrimSpace(d.Name)
		if name == "" {
			continue
		}
		content := strings.TrimSpace(d.Content)
		runes := []rune(content)
		if len(runes) > maxDocRunes {
			content = string(runes[:maxDocRunes]) + "…"
			runes = []rune(content)
		}
		if total+len(runes) > maxTotalRunes {
			break
		}
		total += len(runes)
		out = append(out, map[string]any{"name": name, "content": content})
	}
	return out
}

// BuildDispatchEnvelope 构造发送给 Adapter Host 的消息信封（与 adapters 包约定一致）：
//
//	{id, channel_id, channel_type, to_employee{id,name,role,platform},
//	 from{type,id,name}, mentions[], content{type,text},
//	 routing{reason,group_owner}, context{announcement,recent_messages[]},
//	 chain{id,depth,from_employee_id}, created_at}
func BuildDispatchEnvelope(o EnvelopeOptions) map[string]any {
	limit := o.Limit
	if limit <= 0 {
		limit = 10
	}

	// 最近消息：排除触发本条信封的消息自身，保留最后 limit 条
	var recentMsgs []domain.Message
	for _, m := range o.Recent {
		if o.Message != nil && m.ID == o.Message.ID {
			continue
		}
		if strings.TrimSpace(m.Content) == "" {
			continue
		}
		recentMsgs = append(recentMsgs, m)
	}
	if len(recentMsgs) > limit {
		recentMsgs = recentMsgs[len(recentMsgs)-limit:]
	}
	recent := make([]map[string]any, 0, len(recentMsgs))
	for _, m := range recentMsgs {
		from := strings.TrimSpace(m.SenderName)
		if from == "" {
			from = m.SenderID
		}
		recent = append(recent, map[string]any{"from": from, "text": m.Content})
	}

	env := map[string]any{
		"channel_id":   "",
		"channel_type": o.ChannelType,
		"to_employee":  map[string]any{},
		"from":         map[string]any{"type": "system", "id": "system", "name": "系统"},
		"mentions":     []string{},
		"content":      map[string]any{"type": "text", "text": ""},
		"routing":      map[string]any{"reason": string(o.Reason), "group_owner": o.OwnerID},
		"context": map[string]any{
			"announcement": map[string]any{
				"title": o.Announcement.Title,
				"path":  o.Announcement.Path,
			},
			"recent_messages": recent,
			"documents":       compactDocumentsForEnvelope(o.Documents),
		},
		"created_at": time.Now().Format(time.RFC3339),
	}
	if o.Message != nil {
		env["id"] = o.Message.ID
		env["channel_id"] = o.Message.ChannelID
		env["from"] = map[string]any{
			"type": o.Message.SenderType, "id": o.Message.SenderID, "name": o.Message.SenderName,
		}
		env["content"] = map[string]any{"type": "text", "text": o.Message.Content}
		env["created_at"] = o.Message.CreatedAt.Format(time.RFC3339)
	}
	if o.Target != nil {
		env["to_employee"] = map[string]any{
			"id": o.Target.ID, "name": o.Target.Name, "role": o.Target.Role,
			"platform": o.Target.Platform, "soul": o.Target.Soul,
		}
		env["mentions"] = []string{o.Target.ID}
	}
	if o.Chain != nil {
		env["chain"] = map[string]any{
			"id": o.Chain.ID, "depth": o.Chain.Depth, "from_employee_id": o.FromEmployeeID,
		}
	}
	return env
}

// ── helpers ─────────────────────────────────────────────────────────────────

func conversationFromInfo(info *domain.ChannelRoutingInfo) ConversationView {
	conv := ConversationView{
		ID: info.ID, Type: info.Type, OwnerID: info.OwnerID,
		MemberEmployeeIDs: info.MemberEmployeeIDs,
	}
	if conv.IsDirect() && len(info.MemberEmployeeIDs) > 0 {
		conv.PeerEmployeeID = info.MemberEmployeeIDs[0]
	}
	return conv
}

func findEmployee(employees []domain.Employee, id string) *domain.Employee {
	for i := range employees {
		if employees[i].ID == id {
			return &employees[i]
		}
	}
	return nil
}

func platformAdapterName(platform string) string {
	p := strings.ToLower(strings.TrimSpace(platform))
	if p == "" {
		return domain.PlatformLocalDev
	}
	return p
}

func placementToMap(p *domain.Placement, emp *domain.Employee) map[string]any {
	if p == nil {
		p = &domain.Placement{}
	}
	m := map[string]any{
		"id":         p.ID,
		"agent_id":   emp.ID,
		"agent_name": emp.Name,
		"platform":   p.Platform,
		"endpoint":   p.Endpoint,
		"workspace":  p.Workspace,
		"channels":   p.Channels,
		"status":     p.Status,
		"config":     p.Config,
	}
	if p.ModelTemplateID != "" {
		m["model_template_id"] = p.ModelTemplateID
	}
	return m
}
