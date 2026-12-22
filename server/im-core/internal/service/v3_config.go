package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/multi-agent-im/im-core/internal/domain"
)

// ───────────────────────────────────────────────────────────────────────────
// v3 配置服务（P1-6）：配置模板库（模型 / 渠道）+ 核心配置（版本化 + 校验）
// ───────────────────────────────────────────────────────────────────────────

// ConfigStore 是配置模板 / 核心配置的持久化接口（*repository.PostgresStore 实现）。
type ConfigStore interface {
	ListConfigTemplates(ctx context.Context, kind string) ([]domain.ConfigTemplate, error)
	GetCoreConfig(ctx context.Context) (*domain.CoreConfig, error)
	SaveCoreConfig(ctx context.Context, body []byte, note string) (*domain.CoreConfig, error)
	ListCoreConfigVersions(ctx context.Context, limit int) ([]domain.CoreConfigVersion, error)
}

// ConfigService 提供模板库与核心配置读写。
type ConfigService struct {
	store ConfigStore
}

// NewConfigService 构造配置服务。
func NewConfigService(store ConfigStore) *ConfigService {
	return &ConfigService{store: store}
}

// ListTemplates 列出配置模板；kind 为空返回全部，否则只能是 model / channel。
func (s *ConfigService) ListTemplates(ctx context.Context, kind string) ([]domain.ConfigTemplate, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind != "" && kind != "model" && kind != "channel" {
		return nil, fmt.Errorf("%w: unknown kind %q (want model or channel)", ErrInvalidArgument, kind)
	}
	list, err := s.store.ListConfigTemplates(ctx, kind)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []domain.ConfigTemplate{}
	}
	return list, nil
}

// GetCoreConfig 返回当前核心配置；从未保存过时返回默认为空的 v0 配置。
func (s *ConfigService) GetCoreConfig(ctx context.Context) (*domain.CoreConfig, error) {
	cfg, err := s.store.GetCoreConfig(ctx)
	if err != nil {
		return nil, err
	}
	if cfg == nil {
		return &domain.CoreConfig{Body: map[string]any{}, Version: 0}, nil
	}
	if cfg.Body == nil {
		cfg.Body = map[string]any{}
	}
	return cfg, nil
}

// MaxCoreConfigNoteRunes 是版本备注的最大长度（按字符数）。
const MaxCoreConfigNoteRunes = 200

// SaveCoreConfig 校验并保存核心配置（版本 +1，写入版本历史）。
// rawBody 必须是合法的 JSON 对象；空对象 / 数组 / 标量一律拒绝。
func (s *ConfigService) SaveCoreConfig(ctx context.Context, rawBody []byte, note string) (*domain.CoreConfig, error) {
	var obj map[string]any
	if err := json.Unmarshal(rawBody, &obj); err != nil || obj == nil {
		return nil, fmt.Errorf("%w: body must be a JSON object", ErrInvalidArgument)
	}
	// 规范化（去掉多余空白）
	normalized, err := json.Marshal(obj)
	if err != nil {
		return nil, fmt.Errorf("%w: body cannot be encoded", ErrInvalidArgument)
	}
	note = strings.TrimSpace(note)
	if runes := []rune(note); len(runes) > MaxCoreConfigNoteRunes {
		note = string(runes[:MaxCoreConfigNoteRunes])
	}
	return s.store.SaveCoreConfig(ctx, normalized, note)
}

// ListCoreConfigVersions 列出历史版本（按版本倒序）。
func (s *ConfigService) ListCoreConfigVersions(ctx context.Context, limit int) ([]domain.CoreConfigVersion, error) {
	if limit <= 0 {
		limit = 20
	}
	list, err := s.store.ListCoreConfigVersions(ctx, limit)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []domain.CoreConfigVersion{}
	}
	return list, nil
}
