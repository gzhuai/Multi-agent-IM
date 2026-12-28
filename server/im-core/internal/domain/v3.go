package domain

import "time"

// ───────────────────────────────────────────────────────────────────────────
// v3.0 领域模型：AI 版飞书 —— 员工名片 / 安置 / 项目组设置 / 消息元数据
// 依据 docs/POSITIONING-V3.md (v3.1) 与 docs/V3-WORK-ORDER.md
// ───────────────────────────────────────────────────────────────────────────

// 员工所属的平台（安置目标）。
const (
	PlatformOpenClaw        = "openclaw"
	PlatformHermes          = "hermes"
	PlatformClaudeCode      = "claude_code"
	PlatformCodex           = "codex"
	PlatformDeepSeekHarness = "deepseek_harness"
	PlatformLocalDev        = "local_dev" // OpenClaw 未安装时的本地调试适配器
)

// 安置状态。
const (
	PlacementActive  = "active"
	PlacementOffline = "offline"
	PlacementError   = "error"
)

// Employee 是数字员工在 IM 侧的身份名片。大脑与记忆住在所属平台（Placement）。
type Employee struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	EnName       string     `json:"en_name,omitempty"`
	Handle       string     `json:"handle,omitempty"`
	Aliases      []string   `json:"aliases,omitempty"`
	Role         string     `json:"role"`
	Team         string     `json:"team,omitempty"`
	Platform     string     `json:"platform"`
	Model        string     `json:"model,omitempty"`
	Soul         string     `json:"soul,omitempty"`
	AvatarEmoji  string     `json:"avatar_emoji,omitempty"`
	AvatarGrad   string     `json:"avatar_grad,omitempty"`
	Tags         []string   `json:"tags,omitempty"`
	RoleDocs     []string   `json:"role_docs,omitempty"`
	IsRealWorker bool       `json:"is_real_worker,omitempty"`
	Status       string     `json:"status,omitempty"`
	ActiveSince  int64      `json:"active_since,omitempty"`
	Placement    *Placement `json:"placement,omitempty"`
}

// MentionKeys 返回可用于 @提及匹配的名字集合（姓名 / 英文名 / handle / aliases）。
func (e Employee) MentionKeys() []string {
	raw := make([]string, 0, 3+len(e.Aliases))
	raw = append(raw, e.Name, e.EnName, e.Handle)
	raw = append(raw, e.Aliases...)
	return raw
}

// Placement 表示一个员工与外部 Agent 实例（或本地调试实例 / CLI 工人）的绑定关系。
type Placement struct {
	ID              string         `json:"id"`
	AgentID         string         `json:"agent_id"`
	Platform        string         `json:"platform"`
	Endpoint        string         `json:"endpoint"`
	Workspace       string         `json:"workspace,omitempty"`
	Channels        []string       `json:"channels,omitempty"`
	ModelTemplateID string         `json:"model_template_id,omitempty"`
	CredentialRef   string         `json:"credential_ref,omitempty"`
	Status          string         `json:"status,omitempty"` // active | offline | error
	Config          map[string]any `json:"config,omitempty"`
	ProvisionedAt   time.Time      `json:"provisioned_at,omitempty"`
}

// Announcement 是项目组「群公告 / 共享工作区」：所有 Agent 的共同事实来源。
type Announcement struct {
	Title string            `json:"title,omitempty"`
	Path  string            `json:"path,omitempty"`
	Docs  []AnnouncementDoc `json:"docs,omitempty"`
}

// AnnouncementDoc 是群公告中的一份文档引用。
type AnnouncementDoc struct {
	Name    string `json:"name"`
	Size    string `json:"size,omitempty"`
	Content string `json:"content,omitempty"`
}

// ConversationSettings 是项目组 / 私聊的 v3 设置（对应 channels 扩展列）。
type ConversationSettings struct {
	OwnerID       string       `json:"owner_id,omitempty"` // 群主 / 主 R（唯一）
	Announcement  Announcement `json:"announcement,omitempty"`
	ContextTokens int          `json:"context_tokens"`
	ContextLimit  int          `json:"context_limit"`
	NudgeEnabled  bool         `json:"nudge_enabled"`
	NudgeInterval int          `json:"nudge_interval"` // 秒
	NudgeChecks   int          `json:"nudge_checks"`
	NudgeLastRun  *time.Time   `json:"nudge_last_run,omitempty"`
	ApprovalMode  string       `json:"approval_mode"` // always（执行前审批）| off（对话模式免审批）
}

// MessageChip 是消息上的一枚小标签（路由说明 / 接力深度 / 防环拦截 / 督促）。
// type: route | relay | blocked | nudge | alert
type MessageChip struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// MessageMeta 是 v3 消息元数据（存 messages.meta）：路由标签、工具卡、真实 CLI 信息等。
type MessageMeta struct {
	Chips          []MessageChip    `json:"chips,omitempty"`
	ChainID        string           `json:"chain_id,omitempty"`
	Depth          int              `json:"depth,omitempty"`
	FromEmployeeID string           `json:"from_employee_id,omitempty"`
	ToolBlocks     []map[string]any `json:"tool_blocks,omitempty"`
	Real           bool             `json:"real,omitempty"`
}

// DocumentVersion 是文档库的一次版本快照（评审工作流冻结用）。
type DocumentVersion struct {
	ID         string    `json:"id,omitempty"`
	DocumentID string    `json:"document_id"`
	Version    int       `json:"version"`
	Content    string    `json:"content,omitempty"`
	SizeBytes  int       `json:"size_bytes"`
	CreatedBy  string    `json:"created_by,omitempty"`
	Note       string    `json:"note,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// ReviewWorkflow 是一轮「方案评审」工作流（作者→评审官→改稿→复审→通过/升级）。
type ReviewWorkflow struct {
	ID             string           `json:"id"`
	ChannelID      string           `json:"channel_id"`
	DocumentID     string           `json:"document_id"`
	DocumentName   string           `json:"document_name"`
	AuthorID       string           `json:"author_id"`
	ReviewerID     string           `json:"reviewer_id"`
	Status         string           `json:"status"` // reviewing | revising | passed | escalated | cancelled
	Round          int              `json:"round"`
	MaxRounds      int              `json:"max_rounds"`
	CurrentVersion int              `json:"current_version"`
	CreatedBy      string           `json:"created_by,omitempty"`
	CreatedAt      time.Time        `json:"created_at"`
	UpdatedAt      time.Time        `json:"updated_at"`
	Reviews        []DocumentReview `json:"reviews,omitempty"`
}

// DocumentReview 是一次评审记录（评审官对某一版文档的结论）。
type DocumentReview struct {
	ID         string    `json:"id,omitempty"`
	WorkflowID string    `json:"workflow_id"`
	DocumentID string    `json:"document_id"`
	Version    int       `json:"version"`
	ReviewerID string    `json:"reviewer_id"`
	Verdict    string    `json:"verdict"` // pass | revise | unknown
	MustFix    []string  `json:"must_fix"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"created_at"`
}

// QuickPrompt 是「常见指令」快捷 prompt 模板。
type QuickPrompt struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	Sort      int       `json:"sort"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ChannelDocument 是项目组文档库 / 共享工作区里的一份文档（群公告文档真实内容）。
type ChannelDocument struct {
	ID        string    `json:"id"`
	ChannelID string    `json:"channel_id"`
	Name      string    `json:"name"`
	Content   string    `json:"content,omitempty"`
	SizeBytes int       `json:"size_bytes"`
	CreatedBy string    `json:"created_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Archive 是一次上下文归档（归档即资产：可下载、可复盘）。
type Archive struct {
	ID        string    `json:"id"`
	ChannelID string    `json:"channel_id"`
	Name      string    `json:"name"`
	Markdown  string    `json:"markdown,omitempty"`
	Tokens    int       `json:"tokens"`
	CreatedAt time.Time `json:"created_at"`
}

// ChannelRoutingInfo 是 v3 路由所需的频道信息快照：类型 / 群主 / 员工成员列表。
type ChannelRoutingInfo struct {
	ID                string   `json:"id"`
	Type              string   `json:"type"` // group | project | department | direct
	OwnerID           string   `json:"owner_id,omitempty"`
	MemberEmployeeIDs []string `json:"member_employee_ids"`
}

// NudgeTarget 是一个到期需要督促巡检的项目组（由 im-core 定时器扫描出来）。
type NudgeTarget struct {
	ChannelID       string `json:"channel_id"`
	OwnerID         string `json:"owner_id"`
	IntervalSeconds int    `json:"interval_seconds"`
	Checks          int    `json:"checks"`
}

// ConfigTemplate 是配置模板库条目（kind=model|channel；平台只存配置，不下场推理）。
type ConfigTemplate struct {
	ID        string         `json:"id"`
	Kind      string         `json:"kind"`
	Name      string         `json:"name"`
	Provider  string         `json:"provider,omitempty"`
	Model     string         `json:"model,omitempty"`
	Note      string         `json:"note,omitempty"`
	Config    map[string]any `json:"config,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

// CoreConfig 是核心配置（单例行 + 版本号）。
type CoreConfig struct {
	Body      map[string]any `json:"body"`
	Version   int            `json:"version"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// CoreConfigVersion 是核心配置的历史版本。
type CoreConfigVersion struct {
	Version   int            `json:"version"`
	Body      map[string]any `json:"body"`
	Note      string         `json:"note,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}
