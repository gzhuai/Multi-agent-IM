package service

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/multi-agent-im/im-core/internal/domain"
)

// ───────────────────────────────────────────────────────────────────────────
// v3 督促定时器（P1-3）：IM 侧定时器只唤醒群主，不给所有 Agent 设心跳。
//
// 规则：
//   - 只对 nudge_enabled = true 且配置了 owner 的项目组生效
//   - 到期判定：从未执行过，或 now - last_run >= interval（ListDueNudges 在 SQL 侧筛选）
//   - 每次巡检：nudge_last_run = now、nudge_checks + 1，然后交给 NudgeDispatcher 下发
//   - 手动「立即督促」走 NudgeNow（不要求到期）
// ───────────────────────────────────────────────────────────────────────────

// NudgeStore 是督促定时器所需的持久化接口（*repository.PostgresStore 实现）。
type NudgeStore interface {
	ListDueNudges(ctx context.Context, now time.Time) ([]domain.NudgeTarget, error)
	RecordNudgeRun(ctx context.Context, channelID string, at time.Time) (int, error)
	GetChannelSettings(ctx context.Context, channelID string) (*domain.ConversationSettings, error)
}

// NudgeDispatcher 把一次督促巡检下发给群主。
// P2 接入 Adapter Host 后由信封触发群主；当前默认使用 LogNudgeDispatcher。
type NudgeDispatcher interface {
	DispatchNudge(ctx context.Context, channelID, ownerID string, checks int) error
}

// NudgeDispatcherFunc 让普通函数实现 NudgeDispatcher。
type NudgeDispatcherFunc func(ctx context.Context, channelID, ownerID string, checks int) error

// DispatchNudge 实现 NudgeDispatcher。
func (f NudgeDispatcherFunc) DispatchNudge(ctx context.Context, channelID, ownerID string, checks int) error {
	return f(ctx, channelID, ownerID, checks)
}

// LogNudgeDispatcher 是 Adapter Host 未接入前的占位实现：只打日志。
type LogNudgeDispatcher struct{}

// DispatchNudge 实现 NudgeDispatcher。
func (LogNudgeDispatcher) DispatchNudge(_ context.Context, channelID, ownerID string, checks int) error {
	log.Printf("[nudge] 督促巡检 → channel=%s owner=%s checks=%d", channelID, ownerID, checks)
	return nil
}

// DefaultNudgeTickInterval 是定时器扫描周期。
const DefaultNudgeTickInterval = time.Second

// NudgeScheduler 扫描到期的项目组并触发群主督促巡检。
type NudgeScheduler struct {
	store      NudgeStore
	dispatcher NudgeDispatcher
	interval   time.Duration
	now        func() time.Time
}

// NewNudgeScheduler 构造督促定时器。dispatcher 可为 nil（仅记录巡检计数，不下发）。
func NewNudgeScheduler(store NudgeStore, dispatcher NudgeDispatcher) *NudgeScheduler {
	return &NudgeScheduler{
		store:      store,
		dispatcher: dispatcher,
		interval:   DefaultNudgeTickInterval,
		now:        time.Now,
	}
}

// SetInterval 设置扫描周期（必须 > 0）。
func (s *NudgeScheduler) SetInterval(d time.Duration) {
	if d > 0 {
		s.interval = d
	}
}

// Tick 执行一轮扫描：找出所有到期的项目组并逐一巡检；返回本轮下发的次数。
// 单个项目组失败不会影响其它项目组（错误会继续处理后面的并汇总返回）。
func (s *NudgeScheduler) Tick(ctx context.Context) (int, error) {
	now := s.now()
	targets, err := s.store.ListDueNudges(ctx, now)
	if err != nil {
		return 0, err
	}
	dispatched := 0
	var firstErr error
	for _, t := range targets {
		checks, err := s.store.RecordNudgeRun(ctx, t.ChannelID, now)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if s.dispatcher != nil {
			if err := s.dispatcher.DispatchNudge(ctx, t.ChannelID, t.OwnerID, checks); err != nil {
				log.Printf("[nudge] dispatch failed for channel=%s: %v", t.ChannelID, err)
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
		}
		dispatched++
	}
	return dispatched, firstErr
}

// Start 启动后台定时扫描（非阻塞；ctx 取消后停止）。
func (s *NudgeScheduler) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := s.Tick(ctx); err != nil {
					log.Printf("[nudge] tick error: %v", err)
				}
			}
		}
	}()
}

// NudgeNowResult 是手动「立即督促」的结果。
type NudgeNowResult struct {
	ChannelID  string `json:"channel_id"`
	OwnerID    string `json:"owner_id"`
	Checks     int    `json:"checks"`
	Dispatched bool   `json:"dispatched"`
}

// NudgeNow 立即对指定项目组执行一次督促巡检（不看间隔）。
//   - 频道不存在 → ErrChannelNotFound
//   - 频道没有群主 → ErrInvalidArgument
func (s *NudgeScheduler) NudgeNow(ctx context.Context, channelID string) (*NudgeNowResult, error) {
	if strings.TrimSpace(channelID) == "" {
		return nil, fmt.Errorf("%w: channel id is empty", ErrInvalidArgument)
	}
	st, err := s.store.GetChannelSettings(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, ErrChannelNotFound
	}
	if strings.TrimSpace(st.OwnerID) == "" {
		return nil, fmt.Errorf("%w: channel has no owner", ErrInvalidArgument)
	}
	checks, err := s.store.RecordNudgeRun(ctx, channelID, s.now())
	if err != nil {
		return nil, err
	}
	res := &NudgeNowResult{ChannelID: channelID, OwnerID: st.OwnerID, Checks: checks}
	if s.dispatcher != nil {
		if err := s.dispatcher.DispatchNudge(ctx, channelID, st.OwnerID, checks); err != nil {
			return nil, fmt.Errorf("dispatch nudge: %w", err)
		}
		res.Dispatched = true
	}
	return res, nil
}
