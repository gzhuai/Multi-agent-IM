package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/multi-agent-im/im-core/internal/domain"
)

// ───────────────────────────────────────────────────────────────────────────
// v3 员工服务（P1-1 / P1-5）：员工名录、身份名片、创建并安置、编辑、重新安置、下线
// ───────────────────────────────────────────────────────────────────────────

// 常见服务层错误（handler 据此映射 HTTP 状态码）。
var (
	ErrEmployeeNotFound = errors.New("employee not found")
	ErrInvalidArgument  = errors.New("invalid argument")
	ErrChannelNotFound  = errors.New("channel not found")
	ErrUnsupportedOp    = errors.New("unsupported context op")
	ErrArchiveNotFound  = errors.New("archive not found")
	ErrEmployeeBusy     = errors.New("employee is busy")
)

// EmployeeStore 是员工 / 安置的持久化接口（由 *repository.PostgresStore 实现，测试可用内存假实现）。
type EmployeeStore interface {
	ListEmployees(ctx context.Context) ([]domain.Employee, error)
	GetEmployee(ctx context.Context, id string) (*domain.Employee, error)
	CreateEmployee(ctx context.Context, emp *domain.Employee) error
	UpdateEmployee(ctx context.Context, emp *domain.Employee) error
	UpdatePlacement(ctx context.Context, agentID string, p *domain.Placement) error
	TouchPlacement(ctx context.Context, agentID string, at time.Time) error
	OfflineEmployee(ctx context.Context, agentID string) error
}

// MemberAdder 把员工加入频道（由 *MessageService 实现）。
type MemberAdder interface {
	AddChannelMember(ctx context.Context, channelID, memberID, memberType, role string) error
}

// EmployeeService 提供员工名录与安置管理。
type EmployeeService struct {
	store       EmployeeStore
	members     MemberAdder
	provisioner Provisioner // 可选：调用 Adapter Host 做真实安置（写工作区 / SOUL.md）
	now         func() time.Time
}

// NewEmployeeService 构造员工服务。members 可为 nil（不自动拉群）；
// provisioners 可选：传入后 Create / Redeploy 会先调用 Adapter Host 的 provision。
func NewEmployeeService(store EmployeeStore, members MemberAdder, provisioners ...Provisioner) *EmployeeService {
	var p Provisioner
	if len(provisioners) > 0 {
		p = provisioners[0]
	}
	return &EmployeeService{store: store, members: members, provisioner: p, now: time.Now}
}

// PlacementRequest 是创建员工时附带的安置参数。
type PlacementRequest struct {
	Endpoint        string         `json:"endpoint"`
	Workspace       string         `json:"workspace"`
	Channels        []string       `json:"channels"`
	ModelTemplateID string         `json:"model_template_id"`
	CredentialRef   string         `json:"credential_ref"`
	Config          map[string]any `json:"config"`
}

// CreateEmployeeRequest 是 POST /api/employees 的请求体。
type CreateEmployeeRequest struct {
	Name        string            `json:"name"`
	EnName      string            `json:"en_name"`
	Handle      string            `json:"handle"`
	Aliases     []string          `json:"aliases"`
	Role        string            `json:"role"`
	Team        string            `json:"team"`
	Platform    string            `json:"platform"`
	Model       string            `json:"model"`
	Soul        string            `json:"soul"`
	AvatarEmoji string            `json:"avatar_emoji"`
	AvatarGrad  string            `json:"avatar_grad"`
	Tags        []string          `json:"tags"`
	RoleDocs    []string          `json:"role_docs"`
	Placement   *PlacementRequest `json:"placement"`
	ChannelID   string            `json:"channel_id"` // 可选：创建后自动拉进该频道
}

// UpdateEmployeeRequest 是 PATCH /api/employees/{id} 的请求体（只更新给出字段）。
type UpdateEmployeeRequest struct {
	Name        *string   `json:"name"`
	EnName      *string   `json:"en_name"`
	Handle      *string   `json:"handle"`
	Aliases     *[]string `json:"aliases"`
	Role        *string   `json:"role"`
	Team        *string   `json:"team"`
	Model       *string   `json:"model"`
	Soul        *string   `json:"soul"`
	AvatarEmoji *string   `json:"avatar_emoji"`
	AvatarGrad  *string   `json:"avatar_grad"`
	Tags        *[]string `json:"tags"`
	RoleDocs    *[]string `json:"role_docs"`
}

func validPlatform(p string) bool {
	switch p {
	case domain.PlatformOpenClaw, domain.PlatformHermes, domain.PlatformClaudeCode, domain.PlatformCodex, domain.PlatformDeepSeekHarness, domain.PlatformLocalDev:
		return true
	}
	return false
}

func defaultAvatarEmoji(platform string) string {
	switch platform {
	case domain.PlatformHermes:
		return "🔮"
	case domain.PlatformClaudeCode:
		return "⚡"
	case domain.PlatformCodex:
		return "🧠"
	case domain.PlatformDeepSeekHarness:
		return "🛰️"
	case domain.PlatformLocalDev:
		return "🧪"
	default:
		return "🦞"
	}
}

// List 返回全部员工。
func (s *EmployeeService) List(ctx context.Context) ([]domain.Employee, error) {
	list, err := s.store.ListEmployees(ctx)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []domain.Employee{}
	}
	return list, nil
}

// Get 返回单个员工（含安置）；不存在返回 ErrEmployeeNotFound。
func (s *EmployeeService) Get(ctx context.Context, id string) (*domain.Employee, error) {
	emp, err := s.store.GetEmployee(ctx, id)
	if err != nil {
		return nil, err
	}
	if emp == nil {
		return nil, ErrEmployeeNotFound
	}
	return emp, nil
}

// Create 创建员工并登记安置（对应原型的三步向导）。
//   - name 必填；platform 缺省 openclaw（合法值：openclaw / hermes / claude_code / codex / deepseek_harness / local_dev）
//   - claude_code / codex / deepseek_harness 视为真实执行工人（is_real_worker=true），claude_code 默认端点 cli://local/claude-code
//   - 其它平台默认端点 <platform>://local/agent-<id 前 8 位>
//   - 默认通道 ["内部 IM"]；给出 ChannelID 时尝试把员工拉进该频道
func (s *EmployeeService) Create(ctx context.Context, req CreateEmployeeRequest) (*domain.Employee, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, fmt.Errorf("%w: name is required", ErrInvalidArgument)
	}
	platform := strings.ToLower(strings.TrimSpace(req.Platform))
	if platform == "" {
		platform = domain.PlatformOpenClaw
	}
	if !validPlatform(platform) {
		return nil, fmt.Errorf("%w: unknown platform %q", ErrInvalidArgument, platform)
	}

	id := uuid.NewString()
	emp := &domain.Employee{
		ID:           id,
		Name:         name,
		EnName:       strings.TrimSpace(req.EnName),
		Handle:       strings.TrimSpace(req.Handle),
		Aliases:      req.Aliases,
		Role:         strings.TrimSpace(req.Role),
		Team:         strings.TrimSpace(req.Team),
		Platform:     platform,
		Model:        strings.TrimSpace(req.Model),
		Soul:         req.Soul,
		AvatarEmoji:  strings.TrimSpace(req.AvatarEmoji),
		AvatarGrad:   req.AvatarGrad,
		Tags:         req.Tags,
		RoleDocs:     req.RoleDocs,
		IsRealWorker: platform == domain.PlatformClaudeCode || platform == domain.PlatformCodex || platform == domain.PlatformDeepSeekHarness,
		Status:       "IDLE",
	}
	if emp.AvatarEmoji == "" {
		emp.AvatarEmoji = defaultAvatarEmoji(platform)
	}
	if len(emp.Aliases) == 0 {
		emp.Aliases = []string{emp.Name}
		if emp.EnName != "" {
			emp.Aliases = append(emp.Aliases, emp.EnName)
		}
		if emp.Handle != "" {
			emp.Aliases = append(emp.Aliases, emp.Handle)
		}
	}
	if emp.Tags == nil {
		emp.Tags = []string{}
	}
	if emp.RoleDocs == nil {
		emp.RoleDocs = []string{}
	}
	placement := buildPlacement(emp, req.Placement, s.now())
	if s.provisioner != nil {
		res, err := s.provisioner.Provision(ctx, emp.Platform, provisionSpec(emp, placement))
		if err != nil {
			return nil, fmt.Errorf("provision %s: %w", emp.Platform, err)
		}
		applyProvisionResult(placement, res)
	}
	emp.Placement = placement

	if err := s.store.CreateEmployee(ctx, emp); err != nil {
		return nil, err
	}
	if req.ChannelID != "" && s.members != nil {
		// 拉群失败不影响员工创建本身（例如频道不存在）
		_ = s.members.AddChannelMember(ctx, req.ChannelID, emp.ID, "agent", "member")
	}
	return emp, nil
}

// buildPlacement 根据请求为员工生成安置信息（默认值 / 端点推导 / 渠道）。
func buildPlacement(emp *domain.Employee, pr *PlacementRequest, at time.Time) *domain.Placement {
	channels := []string{"内部 IM"}
	workspace, endpoint, modelTpl, credRef := "", "", "", ""
	cfg := map[string]any{}
	if pr != nil {
		if len(pr.Channels) > 0 {
			channels = pr.Channels
		}
		workspace = pr.Workspace
		modelTpl = pr.ModelTemplateID
		credRef = pr.CredentialRef
		endpoint = pr.Endpoint
		if pr.Config != nil {
			cfg = pr.Config
		}
	}
	if endpoint == "" {
		if emp.Platform == domain.PlatformClaudeCode {
			endpoint = "cli://local/claude-code"
		} else if emp.Platform == domain.PlatformCodex {
			endpoint = "cli://local/codex"
		} else {
			short := emp.ID
			if len(short) > 8 {
				short = short[:8]
			}
			endpoint = fmt.Sprintf("%s://local/agent-%s", emp.Platform, short)
		}
	}
	return &domain.Placement{
		ID:              uuid.NewString(),
		AgentID:         emp.ID,
		Platform:        emp.Platform,
		Endpoint:        endpoint,
		Workspace:       workspace,
		Channels:        channels,
		ModelTemplateID: modelTpl,
		CredentialRef:   credRef,
		Status:          domain.PlacementActive,
		Config:          cfg,
		ProvisionedAt:   at,
	}
}

// Update 局部更新员工名片字段；返回更新后的员工。
func (s *EmployeeService) Update(ctx context.Context, id string, req UpdateEmployeeRequest) (*domain.Employee, error) {
	emp, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return nil, fmt.Errorf("%w: name cannot be empty", ErrInvalidArgument)
		}
		emp.Name = name
	}
	if req.EnName != nil {
		emp.EnName = strings.TrimSpace(*req.EnName)
	}
	if req.Handle != nil {
		emp.Handle = strings.TrimSpace(*req.Handle)
	}
	if req.Aliases != nil {
		emp.Aliases = *req.Aliases
	}
	if req.Role != nil {
		emp.Role = strings.TrimSpace(*req.Role)
	}
	if req.Team != nil {
		emp.Team = strings.TrimSpace(*req.Team)
	}
	if req.Model != nil {
		emp.Model = strings.TrimSpace(*req.Model)
	}
	if req.Soul != nil {
		emp.Soul = *req.Soul
	}
	if req.AvatarEmoji != nil {
		emp.AvatarEmoji = *req.AvatarEmoji
	}
	if req.AvatarGrad != nil {
		emp.AvatarGrad = *req.AvatarGrad
	}
	if req.Tags != nil {
		emp.Tags = *req.Tags
	}
	if req.RoleDocs != nil {
		emp.RoleDocs = *req.RoleDocs
	}
	if err := s.store.UpdateEmployee(ctx, emp); err != nil {
		return nil, err
	}
	return emp, nil
}

// Redeploy 重新安置：先调用 Adapter Host 重新 provision（如有），再刷新安置时间并置回 active。
func (s *EmployeeService) Redeploy(ctx context.Context, id string) (*domain.Employee, error) {
	emp, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if s.provisioner != nil && emp.Placement != nil {
		res, err := s.provisioner.Provision(ctx, emp.Platform, provisionSpec(emp, emp.Placement))
		if err != nil {
			return nil, fmt.Errorf("provision %s: %w", emp.Platform, err)
		}
		applyProvisionResult(emp.Placement, res)
		if err := s.store.UpdatePlacement(ctx, id, emp.Placement); err != nil {
			return nil, err
		}
	}
	if err := s.store.TouchPlacement(ctx, id, s.now()); err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// Offline 下线：安置置 offline，员工状态置 OFFLINE。
func (s *EmployeeService) Offline(ctx context.Context, id string) error {
	if _, err := s.Get(ctx, id); err != nil {
		return err
	}
	return s.store.OfflineEmployee(ctx, id)
}
