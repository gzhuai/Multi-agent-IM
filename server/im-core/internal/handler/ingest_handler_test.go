package handler

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/multi-agent-im/im-core/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeBroadcaster struct{ msgs []*domain.Message }

func (f *fakeBroadcaster) BroadcastMessage(msg *domain.Message) {
	f.msgs = append(f.msgs, msg)
}

func TestIngestHandler_Success(t *testing.T) {
	b := &fakeBroadcaster{}
	h := NewIngestHandler(b)
	body := `{"channel_id":"g_album","sender_id":"emp_claude","sender_type":"agent","sender_name":"Claude Code","content":"真实执行结果","mentions":["emp_gates"],"meta":{"chain_id":"chain-1","depth":2,"from_employee_id":"emp_cynthia","real":true,"tool_blocks":[{"type":"tool","name":"claude -p"}],"chips":[{"type":"relay","text":"深度 2/3"}]}}`
	rec := doReq(t, h, http.MethodPost, "/api/messages/ingest", body)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	m := decodeJSON(t, rec)
	assert.Equal(t, true, m["ok"])
	assert.NotEmpty(t, m["id"])
	assert.Equal(t, "g_album", m["channel_id"])
	assert.Equal(t, "agent", m["sender_type"])

	require.Len(t, b.msgs, 1)
	msg := b.msgs[0]
	assert.Equal(t, "g_album", msg.ChannelID)
	assert.Equal(t, "emp_claude", msg.SenderID)
	assert.Equal(t, "agent", msg.SenderType)
	assert.Equal(t, "Claude Code", msg.SenderName)
	assert.Equal(t, "真实执行结果", msg.Content)
	assert.Equal(t, []string{"emp_gates"}, msg.Mentions)
	require.NotNil(t, msg.Meta)
	assert.Equal(t, "chain-1", msg.Meta.ChainID)
	assert.Equal(t, 2, msg.Meta.Depth)
	assert.Equal(t, "emp_cynthia", msg.Meta.FromEmployeeID)
	assert.True(t, msg.Meta.Real)
	require.Len(t, msg.Meta.ToolBlocks, 1)
	assert.Equal(t, "claude -p", msg.Meta.ToolBlocks[0]["name"])
	require.Len(t, msg.Meta.Chips, 1)
	assert.Equal(t, "relay", msg.Meta.Chips[0].Type)
	assert.NotZero(t, msg.CreatedAt)
}

func TestIngestHandler_DefaultsSenderTypeToAgent(t *testing.T) {
	b := &fakeBroadcaster{}
	h := NewIngestHandler(b)
	rec := doReq(t, h, http.MethodPost, "/api/messages/ingest", `{"channel_id":"c1","sender_id":"e1","content":"hi"}`)
	require.Equal(t, http.StatusCreated, rec.Code)
	require.Len(t, b.msgs, 1)
	assert.Equal(t, "agent", b.msgs[0].SenderType)
	assert.Nil(t, b.msgs[0].Meta)
}

func TestIngestHandler_SystemSender(t *testing.T) {
	b := &fakeBroadcaster{}
	h := NewIngestHandler(b)
	rec := doReq(t, h, http.MethodPost, "/api/messages/ingest", `{"channel_id":"c1","sender_id":"system","sender_type":"system","content":"系统提示"}`)
	require.Equal(t, http.StatusCreated, rec.Code)
	require.Len(t, b.msgs, 1)
	assert.Equal(t, "system", b.msgs[0].SenderType)
}

func TestIngestHandler_Errors(t *testing.T) {
	h := NewIngestHandler(&fakeBroadcaster{})
	assert.Equal(t, http.StatusMethodNotAllowed, doReq(t, h, http.MethodGet, "/api/messages/ingest", "").Code)
	assert.Equal(t, http.StatusBadRequest, doReq(t, h, http.MethodPost, "/api/messages/ingest", `not-json`).Code)
	assert.Equal(t, http.StatusBadRequest, doReq(t, h, http.MethodPost, "/api/messages/ingest", `{"sender_id":"e","content":"x"}`).Code)
	assert.Equal(t, http.StatusBadRequest, doReq(t, h, http.MethodPost, "/api/messages/ingest", `{"channel_id":"c","content":"x"}`).Code)
	assert.Equal(t, http.StatusBadRequest, doReq(t, h, http.MethodPost, "/api/messages/ingest", `{"channel_id":"c","sender_id":"e","content":"  "}`).Code)
	assert.Equal(t, http.StatusBadRequest, doReq(t, h, http.MethodPost, "/api/messages/ingest", `{"channel_id":"c","sender_id":"e","content":"x","sender_type":"robot"}`).Code)
}

func TestIngestHandler_NilBroadcasterNoPanic(t *testing.T) {
	h := NewIngestHandler(nil)
	rec := doReq(t, h, http.MethodPost, "/api/messages/ingest", `{"channel_id":"c","sender_id":"e","content":"x"}`)
	require.Equal(t, http.StatusCreated, rec.Code)
}

type fakeFollowup struct{ got chan *domain.Message }

func (f *fakeFollowup) DispatchAgentMessage(_ context.Context, msg *domain.Message) {
	select {
	case f.got <- msg:
	default:
	}
}

func TestIngestHandler_TriggersAgentFollowup(t *testing.T) {
	b := &fakeBroadcaster{}
	f := &fakeFollowup{got: make(chan *domain.Message, 1)}
	h := NewIngestHandler(b, f)

	// 人类消息不触发接力
	rec := doReq(t, h, http.MethodPost, "/api/messages/ingest", `{"channel_id":"c1","sender_id":"u1","sender_type":"human","content":"hi"}`)
	require.Equal(t, http.StatusCreated, rec.Code)

	// 员工回复（带 meta）→ 异步触发 followup
	rec = doReq(t, h, http.MethodPost, "/api/messages/ingest", `{"channel_id":"c1","sender_id":"emp_cynthia","sender_type":"agent","content":"@盖茨 继续","meta":{"chain_id":"chain-1","depth":0}}`)
	require.Equal(t, http.StatusCreated, rec.Code)

	select {
	case msg := <-f.got:
		assert.Equal(t, "emp_cynthia", msg.SenderID)
		assert.Contains(t, msg.Content, "@盖茨")
		require.NotNil(t, msg.Meta)
		assert.Equal(t, "chain-1", msg.Meta.ChainID)
	case <-time.After(time.Second):
		t.Fatal("expected followup to be triggered for agent reply")
	}
	select {
	case extra := <-f.got:
		t.Fatalf("human message should not trigger followup: %+v", extra)
	default:
	}
}
