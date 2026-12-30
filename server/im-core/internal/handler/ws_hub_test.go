package handler

import (
	"testing"
	"time"

	"github.com/multi-agent-im/im-core/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHubOnlyRoutesHumanMessagesToChannelHandler(t *testing.T) {
	hub := NewHub(nil)
	go hub.Run()
	called := make(chan *domain.Message, 4)
	hub.SetChannelMessageHandler(func(msg *domain.Message) {
		called <- msg
	})

	// 系统消息（督促 chip / 防环提示等）不应触发频道路由（否则「未 @ → 群主兜底」会反复唤醒群主）
	hub.BroadcastMessage(&domain.Message{
		ChannelID: "ch1", SenderID: "sys", SenderType: "system", SenderName: "系统",
		Content: "📋 督促巡检 #1 → 群主 索菲娅", CreatedAt: time.Now(),
	})
	hub.BroadcastMessage(&domain.Message{
		ChannelID: "ch1", SenderID: "emp_a", SenderType: "agent", SenderName: "员工",
		Content: "回复", CreatedAt: time.Now(),
	})
	select {
	case m := <-called:
		t.Fatalf("system/agent message should not be routed, got %s (%s)", m.SenderType, m.Content)
	case <-time.After(150 * time.Millisecond):
	}

	human := &domain.Message{
		ChannelID: "ch1", SenderID: "u1", SenderType: "human", SenderName: "你",
		Content: "@盖茨 看一下", CreatedAt: time.Now(),
	}
	hub.BroadcastMessage(human)
	select {
	case m := <-called:
		require.NotNil(t, m)
		assert.Equal(t, "human", m.SenderType)
		assert.Equal(t, human.ID, m.ID)
	case <-time.After(2 * time.Second):
		t.Fatal("human message should be routed to channel handler")
	}
}
