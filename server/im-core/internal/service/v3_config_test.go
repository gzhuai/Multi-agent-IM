package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/multi-agent-im/im-core/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeConfigStore struct {
	templates  []domain.ConfigTemplate
	core       *domain.CoreConfig
	versions   []domain.CoreConfigVersion
	lastKind   string
	lastLimit  int
	saveCalled bool
	saveErr    error
}

func (f *fakeConfigStore) ListConfigTemplates(_ context.Context, kind string) ([]domain.ConfigTemplate, error) {
	f.lastKind = kind
	if f.templates == nil {
		return nil, nil
	}
	var out []domain.ConfigTemplate
	for _, t := range f.templates {
		if kind == "" || t.Kind == kind {
			out = append(out, t)
		}
	}
	return out, nil
}

func (f *fakeConfigStore) GetCoreConfig(context.Context) (*domain.CoreConfig, error) {
	if f.core == nil {
		return nil, nil
	}
	cp := *f.core
	return &cp, nil
}

func (f *fakeConfigStore) SaveCoreConfig(_ context.Context, body []byte, note string) (*domain.CoreConfig, error) {
	f.saveCalled = true
	if f.saveErr != nil {
		return nil, f.saveErr
	}
	var obj map[string]any
	_ = json.Unmarshal(body, &obj)
	v := 1
	if f.core != nil {
		v = f.core.Version + 1
	}
	f.core = &domain.CoreConfig{Body: obj, Version: v}
	f.versions = append([]domain.CoreConfigVersion{{Version: v, Body: obj, Note: note}}, f.versions...)
	return f.core, nil
}

func (f *fakeConfigStore) ListCoreConfigVersions(_ context.Context, limit int) ([]domain.CoreConfigVersion, error) {
	f.lastLimit = limit
	return f.versions, nil
}

func TestConfigService_ListTemplates(t *testing.T) {
	store := &fakeConfigStore{templates: []domain.ConfigTemplate{
		{ID: "t1", Kind: "model", Name: "DeepSeek Chat"},
		{ID: "t2", Kind: "channel", Name: "飞书"},
	}}
	svc := NewConfigService(store)

	all, err := svc.ListTemplates(context.Background(), "")
	require.NoError(t, err)
	assert.Len(t, all, 2)
	assert.Equal(t, "", store.lastKind)

	models, err := svc.ListTemplates(context.Background(), " MODEL ")
	require.NoError(t, err)
	require.Len(t, models, 1)
	assert.Equal(t, "DeepSeek Chat", models[0].Name)
	assert.Equal(t, "model", store.lastKind)

	_, err = svc.ListTemplates(context.Background(), "unknown")
	assert.True(t, errors.Is(err, ErrInvalidArgument))
}

func TestConfigService_ListTemplates_EmptyIsSlice(t *testing.T) {
	svc := NewConfigService(&fakeConfigStore{})
	list, err := svc.ListTemplates(context.Background(), "model")
	require.NoError(t, err)
	assert.NotNil(t, list)
	assert.Empty(t, list)
}

func TestConfigService_GetCoreConfig_Default(t *testing.T) {
	svc := NewConfigService(&fakeConfigStore{})
	cfg, err := svc.GetCoreConfig(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, cfg.Version)
	assert.NotNil(t, cfg.Body)
	assert.Empty(t, cfg.Body)
}

func TestConfigService_SaveCoreConfig(t *testing.T) {
	store := &fakeConfigStore{}
	svc := NewConfigService(store)

	cfg, err := svc.SaveCoreConfig(context.Background(), []byte(` { "gateway": {"port": 18789}, "channels": ["im"] } `), "  初始配置  ")
	require.NoError(t, err)
	assert.Equal(t, 1, cfg.Version)
	assert.Equal(t, "初始配置", store.versions[0].Note, "note 应 trim")
	var gw map[string]any
	gw, _ = cfg.Body["gateway"].(map[string]any)
	assert.Equal(t, float64(18789), gw["port"])

	// 第二次保存 → v2
	cfg, err = svc.SaveCoreConfig(context.Background(), []byte(`{"gateway":{"port":18800}}`), "")
	require.NoError(t, err)
	assert.Equal(t, 2, cfg.Version)
	assert.Len(t, store.versions, 2)
}

func TestConfigService_SaveCoreConfig_RejectsInvalid(t *testing.T) {
	store := &fakeConfigStore{}
	svc := NewConfigService(store)

	bad := [][]byte{
		[]byte(`not-json`),
		[]byte(`[1,2,3]`),
		[]byte(`"just a string"`),
		[]byte(`null`),
		[]byte(``),
	}
	for _, b := range bad {
		_, err := svc.SaveCoreConfig(context.Background(), b, "")
		assert.True(t, errors.Is(err, ErrInvalidArgument), "body=%q", string(b))
	}
	assert.False(t, store.saveCalled, "非法 body 不应写库")
}

func TestConfigService_SaveCoreConfig_TruncatesNote(t *testing.T) {
	store := &fakeConfigStore{}
	svc := NewConfigService(store)
	longNote := strings.Repeat("长", 250)
	_, err := svc.SaveCoreConfig(context.Background(), []byte(`{"a":1}`), longNote)
	require.NoError(t, err)
	require.Len(t, store.versions, 1)
	assert.Equal(t, MaxCoreConfigNoteRunes, len([]rune(store.versions[0].Note)))
}

func TestConfigService_SaveCoreConfig_PropagatesStoreError(t *testing.T) {
	store := &fakeConfigStore{saveErr: errors.New("db down")}
	svc := NewConfigService(store)
	_, err := svc.SaveCoreConfig(context.Background(), []byte(`{"a":1}`), "")
	assert.Error(t, err)
}

func TestConfigService_ListCoreConfigVersions(t *testing.T) {
	store := &fakeConfigStore{}
	svc := NewConfigService(store)

	list, err := svc.ListCoreConfigVersions(context.Background(), 0)
	require.NoError(t, err)
	assert.NotNil(t, list)
	assert.Empty(t, list)
	assert.Equal(t, 20, store.lastLimit, "limit<=0 时默认 20")

	_, err = svc.ListCoreConfigVersions(context.Background(), 5)
	require.NoError(t, err)
	assert.Equal(t, 5, store.lastLimit)
}
