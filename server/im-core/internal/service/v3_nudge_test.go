package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/multi-agent-im/im-core/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ── 督促定时器测试 ────────────────────────────────────────────────────────────

type nudgeRecord struct {
	channelID string
	at        time.Time
}

type fakeNudgeStore struct {
	targets    []domain.NudgeTarget
	settings   map[string]*domain.ConversationSettings
	recordErrs map[string]error
	listErr    error
	records    []nudgeRecord
}

func (f *fakeNudgeStore) ListDueNudges(_ context.Context, _ time.Time) ([]domain.NudgeTarget, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.targets, nil
}

func (f *fakeNudgeStore) RecordNudgeRun(_ context.Context, channelID string, at time.Time) (int, error) {
	if err := f.recordErrs[channelID]; err != nil {
		return 0, err
	}
	f.records = append(f.records, nudgeRecord{channelID, at})
	// 返回该频道的累计次数
	n := 0
	for _, r := range f.records {
		if r.channelID == channelID {
			n++
		}
	}
	return n, nil
}

func (f *fakeNudgeStore) GetChannelSettings(_ context.Context, channelID string) (*domain.ConversationSettings, error) {
	if f.settings == nil {
		return nil, nil
	}
	return f.settings[channelID], nil
}

type dispatchCall struct {
	channelID string
	ownerID   string
	checks    int
}

func TestNudgeScheduler_TickDispatchesDueTargets(t *testing.T) {
	store := &fakeNudgeStore{
		targets: []domain.NudgeTarget{
			{ChannelID: "ch1", OwnerID: "emp_cynthia", IntervalSeconds: 30, Checks: 0},
			{ChannelID: "ch2", OwnerID: "emp_emily", IntervalSeconds: 300, Checks: 2},
		},
	}
	var calls []dispatchCall
	sched := NewNudgeScheduler(store, NudgeDispatcherFunc(
		func(_ context.Context, channelID, ownerID string, checks int) error {
			calls = append(calls, dispatchCall{channelID, ownerID, checks})
			return nil
		}))
	sched.now = func() time.Time { return fixedNow }

	n, err := sched.Tick(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	require.Len(t, store.records, 2)
	assert.Equal(t, "ch1", store.records[0].channelID)
	assert.Equal(t, fixedNow, store.records[0].at)
	require.Len(t, calls, 2)
	assert.Equal(t, "emp_cynthia", calls[0].ownerID)
	assert.Equal(t, 1, calls[0].checks)
	assert.Equal(t, "emp_emily", calls[1].ownerID)
	assert.Equal(t, 1, calls[1].checks) // fake 按频道独立计数
}

func TestNudgeScheduler_TickNoTargets(t *testing.T) {
	store := &fakeNudgeStore{}
	called := false
	sched := NewNudgeScheduler(store, NudgeDispatcherFunc(func(context.Context, string, string, int) error {
		called = true
		return nil
	}))
	n, err := sched.Tick(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, n)
	assert.False(t, called)
}

func TestNudgeScheduler_TickListError(t *testing.T) {
	store := &fakeNudgeStore{listErr: errors.New("db down")}
	sched := NewNudgeScheduler(store, LogNudgeDispatcher{})
	n, err := sched.Tick(context.Background())
	assert.Equal(t, 0, n)
	assert.Error(t, err)
}

func TestNudgeScheduler_TickSingleFailureDoesNotStopOthers(t *testing.T) {
	store := &fakeNudgeStore{
		targets: []domain.NudgeTarget{
			{ChannelID: "bad", OwnerID: "o1"},
			{ChannelID: "good", OwnerID: "o2"},
		},
		recordErrs: map[string]error{"bad": errors.New("boom")},
	}
	var calls []string
	sched := NewNudgeScheduler(store, NudgeDispatcherFunc(
		func(_ context.Context, channelID, _ string, _ int) error {
			calls = append(calls, channelID)
			return nil
		}))
	n, err := sched.Tick(context.Background())
	assert.Equal(t, 1, n, "成功 1 个")
	assert.Error(t, err, "返回第一个错误")
	assert.Equal(t, []string{"good"}, calls)
}

func TestNudgeScheduler_TickDispatchErrorCountedAsError(t *testing.T) {
	store := &fakeNudgeStore{
		targets: []domain.NudgeTarget{
			{ChannelID: "ch1", OwnerID: "o1"},
			{ChannelID: "ch2", OwnerID: "o2"},
		},
	}
	sched := NewNudgeScheduler(store, NudgeDispatcherFunc(
		func(_ context.Context, channelID, _ string, _ int) error {
			if channelID == "ch1" {
				return errors.New("adapter down")
			}
			return nil
		}))
	n, err := sched.Tick(context.Background())
	assert.Equal(t, 1, n)
	assert.Error(t, err)
	assert.Len(t, store.records, 2, "两条都应记录巡检（避免失败后反复轰炸）")
}

func TestNudgeScheduler_TickNilDispatcherStillRecords(t *testing.T) {
	store := &fakeNudgeStore{targets: []domain.NudgeTarget{{ChannelID: "ch1", OwnerID: "o1"}}}
	sched := NewNudgeScheduler(store, nil)
	n, err := sched.Tick(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.Len(t, store.records, 1)
}

func TestNudgeScheduler_NudgeNow(t *testing.T) {
	store := &fakeNudgeStore{
		settings: map[string]*domain.ConversationSettings{
			"ch1": {OwnerID: "emp_cynthia"},
			"ch2": {OwnerID: ""},
		},
	}
	var calls []dispatchCall
	sched := NewNudgeScheduler(store, NudgeDispatcherFunc(
		func(_ context.Context, channelID, ownerID string, checks int) error {
			calls = append(calls, dispatchCall{channelID, ownerID, checks})
			return nil
		}))
	sched.now = func() time.Time { return fixedNow }

	res, err := sched.NudgeNow(context.Background(), "ch1")
	require.NoError(t, err)
	assert.Equal(t, "ch1", res.ChannelID)
	assert.Equal(t, "emp_cynthia", res.OwnerID)
	assert.Equal(t, 1, res.Checks)
	assert.True(t, res.Dispatched)
	require.Len(t, calls, 1)
	assert.Equal(t, "emp_cynthia", calls[0].ownerID)

	// 第二次 checks 递增
	res, err = sched.NudgeNow(context.Background(), "ch1")
	require.NoError(t, err)
	assert.Equal(t, 2, res.Checks)
}

func TestNudgeScheduler_NudgeNow_Errors(t *testing.T) {
	store := &fakeNudgeStore{
		settings: map[string]*domain.ConversationSettings{
			"ch2": {OwnerID: ""},
		},
	}
	sched := NewNudgeScheduler(store, LogNudgeDispatcher{})

	_, err := sched.NudgeNow(context.Background(), "  ")
	assert.True(t, errors.Is(err, ErrInvalidArgument))

	_, err = sched.NudgeNow(context.Background(), "missing")
	assert.True(t, errors.Is(err, ErrChannelNotFound))

	_, err = sched.NudgeNow(context.Background(), "ch2")
	assert.True(t, errors.Is(err, ErrInvalidArgument), "群里没有群主不能督促")

	// dispatcher 失败时返回错误
	store.settings["ch3"] = &domain.ConversationSettings{OwnerID: "emp_x"}
	sched3 := NewNudgeScheduler(store, NudgeDispatcherFunc(func(context.Context, string, string, int) error {
		return errors.New("adapter down")
	}))
	_, err = sched3.NudgeNow(context.Background(), "ch3")
	assert.Error(t, err)
}

func TestNudgeScheduler_SetInterval(t *testing.T) {
	sched := NewNudgeScheduler(&fakeNudgeStore{}, nil)
	assert.Equal(t, DefaultNudgeTickInterval, sched.interval)
	sched.SetInterval(5 * time.Second)
	assert.Equal(t, 5*time.Second, sched.interval)
	sched.SetInterval(0)
	assert.Equal(t, 5*time.Second, sched.interval, "非正数被忽略")
	sched.SetInterval(-time.Second)
	assert.Equal(t, 5*time.Second, sched.interval)
}
