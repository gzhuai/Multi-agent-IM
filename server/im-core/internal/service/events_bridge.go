package service

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"time"

	"github.com/multi-agent-im/im-core/internal/repository"
)

// EventDeduper 抑制短时间内的重复事件。
// Adapter Host 会把同一事件同时发布到 agent:<id>:events 与 channel:<id>:events，
// 事件桥两个模式都会收到 → 用事件 payload 做 key 在窗口内去重。
type EventDeduper struct {
	window time.Duration
	seen   map[string]time.Time
}

func NewEventDeduper(window time.Duration) *EventDeduper {
	return &EventDeduper{window: window, seen: map[string]time.Time{}}
}

func (d *EventDeduper) Allow(payload []byte, now time.Time) bool {
	key := string(payload)
	if last, ok := d.seen[key]; ok && now.Sub(last) < d.window {
		return false
	}
	// 顺手清理过期项，防止内存无限增长
	if len(d.seen) > 256 {
		for k, t := range d.seen {
			if now.Sub(t) >= d.window {
				delete(d.seen, k)
			}
		}
	}
	d.seen[key] = now
	return true
}

// ───────────────────────────────────────────────────────────────────────────
// v3 事件桥（P1-5）：Adapter Host / agent-runtime 的 EventBus（Redis Pub/Sub）
// → im-core WebSocket 的 agent_event 推送。
//
// Python 侧 EventBus 发布规则：
//   channel: channel:<channel_id>:events
//   payload: {"type":"agent_event","agent_id":...,"agent_name":...,"event":...,
//             "task_id":...,"payload":{"channel_id":...},"ts":...}
// 事件桥兼容两种取 channel_id 的方式：
//   1) payload.payload.channel_id
//   2) 订阅模式本身是 channel:<id>:events
// ───────────────────────────────────────────────────────────────────────────

// EventSink 是事件的最终去处（由 *handler.Hub 实现：按频道广播给 WS 客户端）。
type EventSink interface {
	BroadcastEvent(channelID string, payload []byte)
}

// EventBridge 订阅 Redis 事件并转发到 WebSocket。
// AgentStatusUpdater 把员工最新状态持久化到 DB（*repository.PostgresStore 实现）。
type AgentStatusUpdater interface {
	UpdateAgentStatus(ctx context.Context, agentID, status string) error
}

// EventToAgentStatus 把 agent_event 映射为员工状态（THINKING/WORKING/WAITING/IDLE）。
func EventToAgentStatus(payload []byte) (agentID string, status string, ok bool) {
	var ev struct {
		AgentID string `json:"agent_id"`
		Event   string `json:"event"`
	}
	if err := json.Unmarshal(payload, &ev); err != nil || strings.TrimSpace(ev.AgentID) == "" {
		return "", "", false
	}
	switch ev.Event {
	case "thinking":
		return ev.AgentID, "THINKING", true
	case "tool_executing", "tool_result", "agent_started":
		return ev.AgentID, "WORKING", true
	case "approval_needed":
		return ev.AgentID, "WAITING", true
	case "agent_done", "agent_error", "approval_denied", "approval_timeout":
		return ev.AgentID, "IDLE", true
	}
	return "", "", false
}

type EventBridge struct {
	redis  *repository.RedisStore
	sink   EventSink
	status AgentStatusUpdater
}

// NewEventBridge 构造事件桥。statusUpdater 可选：传入后把事件映射为员工状态并持久化。
func NewEventBridge(redis *repository.RedisStore, sink EventSink, updaters ...AgentStatusUpdater) *EventBridge {
	var u AgentStatusUpdater
	if len(updaters) > 0 {
		u = updaters[0]
	}
	return &EventBridge{redis: redis, sink: sink, status: u}
}

// Patterns 返回订阅的 Redis 模式。
func (b *EventBridge) Patterns() []string {
	return []string{"agent:*:events", "channel:*:events"}
}

// channelFromPattern 从 pattern channel（channel:<id>:events）解析频道 ID。
func channelFromPattern(patternChannel string) string {
	const prefix = "channel:"
	const suffix = ":events"
	if strings.HasPrefix(patternChannel, prefix) && strings.HasSuffix(patternChannel, suffix) {
		id := patternChannel[len(prefix) : len(patternChannel)-len(suffix)]
		if id != "" {
			return id
		}
	}
	return ""
}

// NormalizeAgentEvent 解析一条 Redis 消息，返回要推送的频道 ID 与 WS 负载。
//   - 只接受 type=agent_event 的消息（缺 type 但带 event 字段时补上）
//   - channel_id 取 payload.payload.channel_id，缺失时回退到 patternChannel（channel:<id>:events）
//   - 取不到 channel_id 或不合法 → ok=false（丢弃）
func NormalizeAgentEvent(raw []byte, patternChannel string) (channelID string, payload []byte, ok bool) {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return "", nil, false
	}
	typ, _ := obj["type"].(string)
	if typ == "" {
		// 容忍没有 type 但带 event 字段的事件
		if _, hasEvent := obj["event"]; !hasEvent {
			return "", nil, false
		}
		obj["type"] = "agent_event"
	} else if typ != "agent_event" {
		return "", nil, false
	}
	channelID = ""
	if p, isMap := obj["payload"].(map[string]any); isMap {
		if cid, isStr := p["channel_id"].(string); isStr {
			channelID = strings.TrimSpace(cid)
		}
	}
	if channelID == "" {
		channelID = channelFromPattern(patternChannel)
	}
	if channelID == "" {
		return "", nil, false
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return "", nil, false
	}
	return channelID, out, true
}

func (b *EventBridge) persistAgentStatus(agentID, status string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := b.status.UpdateAgentStatus(ctx, agentID, status); err != nil {
		log.Printf("[events-bridge] update agent status %s=%s failed: %v", agentID, status, err)
	}
}

// Run 启动订阅循环（阻塞；ctx 取消后返回）。Redis / sink 缺失时直接返回。
func (b *EventBridge) Run(ctx context.Context) {
	if b == nil || b.redis == nil || b.sink == nil {
		return
	}
	client := b.redis.Client()
	if client == nil {
		return
	}
	pubsub := client.PSubscribe(ctx, b.Patterns()...)
	defer pubsub.Close()
	log.Printf("[events-bridge] subscribed to %v", b.Patterns())

	ch := pubsub.Channel()
	dedupe := NewEventDeduper(2 * time.Second)
	for {
		select {
		case <-ctx.Done():
			return
		case msg, open := <-ch:
			if !open {
				return
			}
			channelID, payload, ok := NormalizeAgentEvent([]byte(msg.Payload), msg.Channel)
			if !ok {
				continue
			}
			if !dedupe.Allow(payload, time.Now()) {
				continue
			}
			b.sink.BroadcastEvent(channelID, payload)
			if b.status != nil {
				if agentID, status, ok := EventToAgentStatus(payload); ok {
					go b.persistAgentStatus(agentID, status)
				}
			}
		}
	}
}
