package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/multi-agent-im/im-core/internal/domain"
)

// ───────────────────────────────────────────────────────────────────────────
// v3 会话设置服务（P1-3 / P1-4）：督促开关、上下文三档（压缩 / 归档 / 重置）、归档管理
// ───────────────────────────────────────────────────────────────────────────

// ConversationStore 是频道设置与归档的持久化接口（*repository.PostgresStore 实现）。
type ConversationStore interface {
	GetChannelSettings(ctx context.Context, channelID string) (*domain.ConversationSettings, error)
	UpdateChannelSettings(ctx context.Context, channelID string, st *domain.ConversationSettings) error
	GetChannelName(ctx context.Context, channelID string) (string, error)
	ListChannelMessages(ctx context.Context, channelID string, limit int) ([]domain.Message, error)
	DeleteChannelMessages(ctx context.Context, channelID string) error
	CreateArchive(ctx context.Context, a *domain.Archive) error
	ListArchives(ctx context.Context, channelID string) ([]domain.Archive, error)
	GetArchive(ctx context.Context, id string) (*domain.Archive, error)
}

// ConversationV3Service 提供督促设置与上下文操作。
type ConversationV3Service struct {
	store ConversationStore
	now   func() time.Time
}

// NewConversationV3Service 构造会话 v3 服务。
func NewConversationV3Service(store ConversationStore) *ConversationV3Service {
	return &ConversationV3Service{store: store, now: time.Now}
}

// DefaultContextLimit 是未设置时上下文上限的默认值。
const DefaultContextLimit = 200000

// ContextOpResult 是上下文操作（compress / archive / reset）的结果。
type ContextOpResult struct {
	Op           string          `json:"op"`
	ChannelID    string          `json:"channel_id"`
	TokensBefore int             `json:"tokens_before"`
	TokensAfter  int             `json:"tokens_after"`
	Archive      *domain.Archive `json:"archive,omitempty"`
	Message      string          `json:"message"`
}

// GetSettings 返回频道 v3 设置；频道不存在返回 ErrChannelNotFound。
func (s *ConversationV3Service) GetSettings(ctx context.Context, channelID string) (*domain.ConversationSettings, error) {
	st, err := s.store.GetChannelSettings(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, ErrChannelNotFound
	}
	normalizeSettings(st)
	return st, nil
}

func normalizeSettings(st *domain.ConversationSettings) {
	if st.ContextLimit <= 0 {
		st.ContextLimit = DefaultContextLimit
	}
	if st.NudgeInterval <= 0 {
		st.NudgeInterval = 30
	}
	if st.ApprovalMode != "off" {
		st.ApprovalMode = "always"
	}
}

// SetNudge 修改督促开关 / 间隔（只更新给出的字段）。
//   - interval 必须 > 0，否则 ErrInvalidArgument
//   - 从未执行过且本次开启时，把 nudge_last_run 设为当前时间（从现在起算一个间隔）
func (s *ConversationV3Service) SetNudge(ctx context.Context, channelID string, enabled *bool, interval *int) (*domain.ConversationSettings, error) {
	st, err := s.GetSettings(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if interval != nil {
		if *interval <= 0 {
			return nil, fmt.Errorf("%w: interval must be > 0", ErrInvalidArgument)
		}
		st.NudgeInterval = *interval
	}
	if enabled != nil {
		was := st.NudgeEnabled
		st.NudgeEnabled = *enabled
		if *enabled && !was && (st.NudgeLastRun == nil || st.NudgeLastRun.IsZero()) {
			t := s.now()
			st.NudgeLastRun = &t
		}
		if !*enabled {
			st.NudgeLastRun = nil
		}
	}
	normalizeSettings(st)
	if err := s.store.UpdateChannelSettings(ctx, channelID, st); err != nil {
		return nil, err
	}
	return st, nil
}

// SetApprovalMode 修改频道审批模式：always=执行前需人类审批；off=对话模式免审批。
func (s *ConversationV3Service) SetApprovalMode(ctx context.Context, channelID, mode string) (*domain.ConversationSettings, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "always" && mode != "off" {
		return nil, fmt.Errorf("%w: approval mode must be always or off", ErrInvalidArgument)
	}
	st, err := s.GetSettings(ctx, channelID)
	if err != nil {
		return nil, err
	}
	st.ApprovalMode = mode
	if err := s.store.UpdateChannelSettings(ctx, channelID, st); err != nil {
		return nil, err
	}
	return st, nil
}

// UpdateSettings 修改项目组设置（群主 / 群公告）；未给出的字段保持不变。
func (s *ConversationV3Service) UpdateSettings(ctx context.Context, channelID string, ownerID *string, announcement *domain.Announcement) (*domain.ConversationSettings, error) {
	st, err := s.GetSettings(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if ownerID != nil {
		st.OwnerID = strings.TrimSpace(*ownerID)
	}
	if announcement != nil {
		st.Announcement = *announcement
	}
	normalizeSettings(st)
	if err := s.store.UpdateChannelSettings(ctx, channelID, st); err != nil {
		return nil, err
	}
	return st, nil
}

// ContextOp 执行上下文操作。
//   - compress：上下文估算减半（消息保留）
//   - archive：生成 markdown 归档 + 清空消息 + 上下文归零
//   - reset：清空消息 + 上下文归零（不归档）
func (s *ConversationV3Service) ContextOp(ctx context.Context, channelID, op string) (*ContextOpResult, error) {
	op = strings.ToLower(strings.TrimSpace(op))
	switch op {
	case "compress", "archive", "reset":
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedOp, op)
	}

	st, err := s.GetSettings(ctx, channelID)
	if err != nil {
		return nil, err
	}
	normalizeSettings(st)

	res := &ContextOpResult{Op: op, ChannelID: channelID, TokensBefore: st.ContextTokens}

	switch op {
	case "compress":
		st.ContextTokens = CompressTokens(st.ContextTokens)
		res.TokensAfter = st.ContextTokens
		res.Message = fmt.Sprintf("上下文已压缩：%d → %d tokens（消息不丢，仅压缩摘要）", res.TokensBefore, res.TokensAfter)

	case "archive":
		name, err := s.store.GetChannelName(ctx, channelID)
		if err != nil {
			return nil, err
		}
		if name == "" {
			return nil, ErrChannelNotFound
		}
		msgs, err := s.store.ListChannelMessages(ctx, channelID, 2000)
		if err != nil {
			return nil, err
		}
		at := s.now()
		arc := &domain.Archive{
			ID:        uuid.NewString(),
			ChannelID: channelID,
			Name:      ArchiveFileName(name, at),
			Markdown:  BuildArchiveMarkdown(name, msgs, res.TokensBefore, at),
			Tokens:    res.TokensBefore,
			CreatedAt: at,
		}
		if err := s.store.CreateArchive(ctx, arc); err != nil {
			return nil, err
		}
		if err := s.store.DeleteChannelMessages(ctx, channelID); err != nil {
			return nil, err
		}
		st.ContextTokens = 0
		res.TokensAfter = 0
		res.Archive = arc
		res.Message = fmt.Sprintf("已归档为 markdown：%s（归档前 %d tokens），当前 Session 已清空重置", arc.Name, res.TokensBefore)

	case "reset":
		if err := s.store.DeleteChannelMessages(ctx, channelID); err != nil {
			return nil, err
		}
		st.ContextTokens = 0
		res.TokensAfter = 0
		res.Message = "Session 已重置，上下文从零开始"
	}

	if err := s.store.UpdateChannelSettings(ctx, channelID, st); err != nil {
		return nil, err
	}
	return res, nil
}

// ListArchives 列出频道归档（不含 markdown 正文）。
func (s *ConversationV3Service) ListArchives(ctx context.Context, channelID string) ([]domain.Archive, error) {
	list, err := s.store.ListArchives(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []domain.Archive{}
	}
	return list, nil
}

// GetArchive 取单条归档（含 markdown）；不存在返回 ErrArchiveNotFound。
func (s *ConversationV3Service) GetArchive(ctx context.Context, id string) (*domain.Archive, error) {
	a, err := s.store.GetArchive(ctx, id)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, ErrArchiveNotFound
	}
	return a, nil
}

// ── 纯函数：归档文件名 / markdown 生成 / token 展示 ───────────────────────────

var archiveNameReplacer = strings.NewReplacer(
	"/", "_", "\\", "_", ":", "_", "*", "_", "?", "_",
	"\"", "_", "<", "_", ">", "_", "|", "_",
)

// ArchiveFileName 生成归档文件名：<频道名>_<YYYYMMDD_HHMM>.md（非法字符替换为下划线）。
func ArchiveFileName(channelName string, at time.Time) string {
	name := strings.TrimSpace(archiveNameReplacer.Replace(channelName))
	if name == "" {
		name = "chat"
	}
	return fmt.Sprintf("%s_%s.md", name, at.Format("20060102_1504"))
}

// FormatTokens 把 token 数格式化为可读文本（与原型一致：18.4k / 900）。
func FormatTokens(n int) string {
	if n >= 1000 {
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprintf("%d", n)
}

// BuildArchiveMarkdown 把消息列表渲染为归档 markdown。
// 消息 SenderName 为空时：agent 用 SenderID 兜底，human 用「我」兜底。
func BuildArchiveMarkdown(channelName string, msgs []domain.Message, tokens int, at time.Time) string {
	var b strings.Builder
	if strings.TrimSpace(channelName) == "" {
		channelName = "会话"
	}
	fmt.Fprintf(&b, "# %s · 会话归档\n\n", channelName)
	fmt.Fprintf(&b, "- 归档时间：%s\n", at.Format("2006-01-02 15:04:05"))
	fmt.Fprintf(&b, "- 归档前上下文：%s tokens\n\n---\n\n", FormatTokens(tokens))

	for _, m := range msgs {
		text := strings.TrimSpace(m.Content)
		if text == "" {
			continue
		}
		ts := ""
		if !m.CreatedAt.IsZero() {
			ts = " · " + m.CreatedAt.Format("15:04")
		}
		switch m.SenderType {
		case "system":
			fmt.Fprintf(&b, "> %s\n\n", text)
		case "agent":
			name := strings.TrimSpace(m.SenderName)
			if name == "" {
				name = m.SenderID
			}
			fmt.Fprintf(&b, "**%s（AI 员工）**%s\n\n%s\n\n", name, ts, text)
		default:
			name := strings.TrimSpace(m.SenderName)
			if name == "" {
				name = "我"
			}
			fmt.Fprintf(&b, "**%s（人类）**%s\n\n%s\n\n", name, ts, text)
		}
	}
	return b.String()
}
