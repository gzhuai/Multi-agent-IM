package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelFromPattern(t *testing.T) {
	assert.Equal(t, "abc", channelFromPattern("channel:abc:events"))
	assert.Equal(t, "", channelFromPattern("agent:emp_1:events"))
	assert.Equal(t, "", channelFromPattern("channel::events"))
	assert.Equal(t, "", channelFromPattern("channel:abc"))
	assert.Equal(t, "", channelFromPattern(""))
}

func TestNormalizeAgentEvent_ChannelFromPayload(t *testing.T) {
	raw := []byte(`{"type":"agent_event","agent_id":"emp_cynthia","agent_name":"辛西亚","event":"thinking","task_id":"","payload":{"channel_id":"g_album","connector":"claude_code_cli"},"ts":1797948895}`)
	cid, payload, ok := NormalizeAgentEvent(raw, "channel:other:events")
	require.True(t, ok)
	assert.Equal(t, "g_album", cid, "payload 里的 channel_id 优先于订阅模式")
	var m map[string]any
	require.NoError(t, json.Unmarshal(payload, &m))
	assert.Equal(t, "agent_event", m["type"])
	assert.Equal(t, "emp_cynthia", m["agent_id"])
	assert.Equal(t, "thinking", m["event"])
	assert.Equal(t, float64(1797948895), m["ts"])
}

func TestNormalizeAgentEvent_FallbackToPatternChannel(t *testing.T) {
	raw := []byte(`{"type":"agent_event","agent_id":"emp_gates","event":"agent_done","payload":{}}`)
	cid, _, ok := NormalizeAgentEvent(raw, "channel:ch_42:events")
	require.True(t, ok)
	assert.Equal(t, "ch_42", cid)

	// agent:*:events 本身不携带频道信息 → 丢弃
	_, _, ok = NormalizeAgentEvent(raw, "agent:emp_gates:events")
	assert.False(t, ok)
}

func TestNormalizeAgentEvent_AddsTypeWhenMissing(t *testing.T) {
	raw := []byte(`{"agent_id":"a","event":"tool_executing","payload":{"channel_id":"c1"}}`)
	cid, payload, ok := NormalizeAgentEvent(raw, "")
	require.True(t, ok)
	assert.Equal(t, "c1", cid)
	assert.Contains(t, string(payload), `"type":"agent_event"`)
}

func TestNormalizeAgentEvent_Rejects(t *testing.T) {
	cases := map[string]string{
		"invalid json":       `not-json`,
		"empty object":       `{}`,
		"other type":         `{"type":"message","payload":{"channel_id":"c1"}}`,
		"other type w/event": `{"type":"message","event":"thinking","payload":{"channel_id":"c1"}}`,
		"no channel":         `{"type":"agent_event","agent_id":"a","event":"thinking","payload":{}}`,
		"blank channel":      `{"type":"agent_event","agent_id":"a","event":"thinking","payload":{"channel_id":"   "}}`,
		"array":              `[1,2,3]`,
	}
	for name, raw := range cases {
		_, _, ok := NormalizeAgentEvent([]byte(raw), "")
		assert.False(t, ok, name)
	}
	// 空 channel 但订阅模式能兜底 → 接受
	cid, _, ok := NormalizeAgentEvent([]byte(`{"type":"agent_event","event":"thinking","payload":{"channel_id":"   "}}`), "channel:c9:events")
	require.True(t, ok)
	assert.Equal(t, "c9", cid)
}

func TestEventBridge_NilSafeAndPatterns(t *testing.T) {
	b := NewEventBridge(nil, nil)
	assert.Equal(t, []string{"agent:*:events", "channel:*:events"}, b.Patterns())

	done := make(chan struct{})
	go func() {
		b.Run(context.Background())
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run should return immediately when redis or sink is nil")
	}
}

// 确保 EventSink 接口签名稳定（编译期检查）
type recordingSink struct{ events [][2]any }

func (r *recordingSink) BroadcastEvent(channelID string, payload []byte) {
	r.events = append(r.events, [2]any{channelID, string(payload)})
}

func TestEventBridge_EventSinkSatisfied(t *testing.T) {
	var sink EventSink = &recordingSink{}
	sink.BroadcastEvent("c1", []byte(`{}`))
}

func TestEventDeduper_SuppressesDuplicateWithinWindow(t *testing.T) {
	d := NewEventDeduper(2 * time.Second)
	payload := []byte(`{"type":"agent_event","agent_id":"emp_h","event":"thinking","ts":1797948895}`)
	now := time.Unix(100, 0)
	assert.True(t, d.Allow(payload, now))
	assert.False(t, d.Allow(payload, now.Add(1*time.Second)), "同一事件 2s 内重复投递应被抑制")
	assert.True(t, d.Allow([]byte(`{"type":"agent_event","agent_id":"emp_h","event":"agent_done","ts":1797948896}`), now.Add(1*time.Second)))
	assert.True(t, d.Allow(payload, now.Add(3*time.Second)), "超过窗口后允许（防内存无限增长）")
}

func TestEventToAgentStatus(t *testing.T) {
	cases := map[string]string{
		"thinking":        "THINKING",
		"tool_executing":  "WORKING",
		"tool_result":     "WORKING",
		"agent_started":   "WORKING",
		"approval_needed": "WAITING",
		"agent_done":      "IDLE",
		"agent_error":     "IDLE",
	}
	for ev, want := range cases {
		agentID, status, ok := EventToAgentStatus([]byte(`{"type":"agent_event","agent_id":"emp_1","event":"` + ev + `"}`))
		assert.True(t, ok, ev)
		assert.Equal(t, "emp_1", agentID)
		assert.Equal(t, want, status, ev)
	}
	_, _, ok := EventToAgentStatus([]byte(`{"type":"agent_event","agent_id":"emp_1","event":"unknown_event"}`))
	assert.False(t, ok)
	_, _, ok = EventToAgentStatus([]byte(`{"type":"agent_event","event":"thinking"}`))
	assert.False(t, ok, "缺少 agent_id 时忽略")
}
