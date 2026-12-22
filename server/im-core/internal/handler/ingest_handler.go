package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/multi-agent-im/im-core/internal/domain"
)

// MessageBroadcaster 把消息广播出去（*Hub 实现：落库 + 推送 WS + 触发渠道回调）。
type MessageBroadcaster interface {
	BroadcastMessage(msg *domain.Message)
}

// IngestHandler 接收 Adapter Host / 外部员工回传的消息（v3）：
//
//	POST /api/messages/ingest
//	{
//	  "channel_id": "...", "sender_id": "emp_...", "sender_type": "agent",
//	  "sender_name": "辛西亚", "content": "...", "mentions": [...],
//	  "meta": {"chips": [...], "chain_id": "...", "depth": 1,
//	           "from_employee_id": "...", "tool_blocks": [...], "real": true}
//	}
//
// BroadcastMessage 会经 Hub 的 onMessage 回调落库（含 meta），并推送给频道订阅者；
// sender_type=agent 的消息不会触发全频道自动派发（防死循环）。
// AgentFollowup 在员工回复落库后继续处理接力（*service.V3Dispatcher 实现）。
type AgentFollowup interface {
	DispatchAgentMessage(ctx context.Context, msg *domain.Message)
}

type IngestHandler struct {
	broadcaster MessageBroadcaster
	followup    AgentFollowup
}

// NewIngestHandler 构造回传 handler。followups 可选：传入后员工回复会异步触发接力路由。
func NewIngestHandler(b MessageBroadcaster, followups ...AgentFollowup) *IngestHandler {
	var f AgentFollowup
	if len(followups) > 0 {
		f = followups[0]
	}
	return &IngestHandler{broadcaster: b, followup: f}
}

type ingestRequest struct {
	ChannelID  string              `json:"channel_id"`
	SenderID   string              `json:"sender_id"`
	SenderType string              `json:"sender_type"`
	SenderName string              `json:"sender_name"`
	Content    string              `json:"content"`
	Mentions   []string            `json:"mentions,omitempty"`
	Meta       *domain.MessageMeta `json:"meta,omitempty"`
}

// ServeHTTP 处理 POST /api/messages/ingest。
func (h *IngestHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req ingestRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErrorJSON(w, http.StatusBadRequest, "invalid body")
		return
	}
	req.ChannelID = strings.TrimSpace(req.ChannelID)
	req.SenderID = strings.TrimSpace(req.SenderID)
	req.SenderName = strings.TrimSpace(req.SenderName)
	if req.ChannelID == "" || req.SenderID == "" || strings.TrimSpace(req.Content) == "" {
		writeErrorJSON(w, http.StatusBadRequest, "channel_id, sender_id and content are required")
		return
	}
	senderType := strings.ToLower(strings.TrimSpace(req.SenderType))
	if senderType == "" {
		senderType = "agent"
	}
	switch senderType {
	case "agent", "system", "human":
	default:
		writeErrorJSON(w, http.StatusBadRequest, "invalid sender_type (want agent / system / human)")
		return
	}

	msg := &domain.Message{
		ID:         uuid.NewString(),
		ChannelID:  req.ChannelID,
		SenderID:   req.SenderID,
		SenderType: senderType,
		SenderName: req.SenderName,
		Content:    req.Content,
		Mentions:   req.Mentions,
		Meta:       req.Meta,
		CreatedAt:  time.Now(),
	}
	if h.broadcaster != nil {
		h.broadcaster.BroadcastMessage(msg)
	}
	if senderType == "agent" && h.followup != nil {
		go h.followup.DispatchAgentMessage(context.Background(), msg)
	}
	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"ok":          true,
		"id":          msg.ID,
		"channel_id":  msg.ChannelID,
		"sender_type": msg.SenderType,
	})
}
