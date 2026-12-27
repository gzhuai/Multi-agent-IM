package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/multi-agent-im/im-core/internal/domain"
	"github.com/multi-agent-im/im-core/internal/repository"
)

type MessageService struct {
	db    *repository.PostgresStore
	redis *repository.RedisStore
}

func NewMessageService(db *repository.PostgresStore, redis *repository.RedisStore) *MessageService {
	return &MessageService{db: db, redis: redis}
}

func (s *MessageService) ValidateAndSend(ctx context.Context, msg *domain.Message) error {
	if msg.Content == "" {
		return errors.New("content cannot be empty")
	}
	if len(msg.Content) > 10000 {
		return errors.New("content too long")
	}
	return s.PersistMessage(ctx, msg)
}

func (s *MessageService) PersistMessage(ctx context.Context, msg *domain.Message) error {
	if s.db == nil {
		return fmt.Errorf("database not available")
	}

	const query = `
		INSERT INTO messages (id, channel_id, sender_id, sender_type, content, reply_to, meta, created_at)
		VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7::jsonb, $8)
	`
	contentJSON := fmt.Sprintf(`{"type":"text","body":%q}`, msg.Content)
	metaJSON := "{}"
	if msg.Meta != nil {
		if b, err := json.Marshal(msg.Meta); err == nil {
			metaJSON = string(b)
		}
	}

	_, err := s.db.Pool().Exec(ctx, query,
		msg.ID, msg.ChannelID, msg.SenderID, msg.SenderType,
		contentJSON, msg.ReplyTo, metaJSON, msg.CreatedAt,
	)
	if err != nil {
		return err
	}
	// 近似累计上下文用量（中文字符≈1 token；每天可读的只是 UI 估算）
	est := len([]rune(msg.Content)) + 8
	_, _ = s.db.Pool().Exec(ctx,
		`UPDATE channels SET context_tokens = LEAST(COALESCE(context_limit,200000), COALESCE(context_tokens,0) + $2)
		 WHERE id = $1::uuid`, msg.ChannelID, est)
	return nil
}

func isEmptyMeta(m *domain.MessageMeta) bool {
	if m == nil {
		return true
	}
	return len(m.Chips) == 0 && m.ChainID == "" && m.Depth == 0 &&
		m.FromEmployeeID == "" && len(m.ToolBlocks) == 0 && !m.Real
}

func (s *MessageService) GetChannelHistory(ctx context.Context, channelID string, limit int) ([]domain.Message, error) {
	if s.db == nil {
		return nil, fmt.Errorf("database not available")
	}

	const query = `
		SELECT id, channel_id, sender_id, sender_type,
		       content->>'body' as body, reply_to, COALESCE(meta, '{}'::jsonb), created_at
		FROM messages
		WHERE channel_id = $1
		ORDER BY created_at DESC
		LIMIT $2
	`
	rows, err := s.db.Pool().Query(ctx, query, channelID, limit)
	if err != nil {
		return nil, fmt.Errorf("query messages: %w", err)
	}
	defer rows.Close()

	var messages []domain.Message
	for rows.Next() {
		var msg domain.Message
		var metaRaw []byte
		if err := rows.Scan(&msg.ID, &msg.ChannelID, &msg.SenderID,
			&msg.SenderType, &msg.Content, &msg.ReplyTo, &metaRaw, &msg.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan message: %w", err)
		}
		if len(metaRaw) > 0 && string(metaRaw) != "{}" {
			var mm domain.MessageMeta
			if json.Unmarshal(metaRaw, &mm) == nil && !isEmptyMeta(&mm) {
				msg.Meta = &mm
			}
		}
		messages = append(messages, msg)
	}
	// Reverse to chronological order
	for i, j := 0, len(messages)-1; i < j; i, j = i+1, j-1 {
		messages[i], messages[j] = messages[j], messages[i]
	}
	return messages, nil
}

// GetOrCreateDirectChannel finds or creates a 1v1 channel between two users.
func (s *MessageService) GetOrCreateDirectChannel(ctx context.Context, orgID, user1, user2 string) (string, error) {
	if s.db == nil {
		return "", fmt.Errorf("database not available")
	}

	// Generate a deterministic channel name for direct messages
	chName := fmt.Sprintf("dm-%s-%s", user1[:8], user2[:8])

	var channelID string
	err := s.db.Pool().QueryRow(ctx,
		`INSERT INTO channels (organization_id, name, type, is_agent_channel, created_by)
		 VALUES ($1, $2, 'direct', false, $3)
		 ON CONFLICT DO NOTHING
		 RETURNING id`,
		orgID, chName, user1,
	).Scan(&channelID)

	if err != nil {
		// Channel already exists, fetch it
		err = s.db.Pool().QueryRow(ctx,
			`SELECT id FROM channels WHERE organization_id=$1 AND name=$2`,
			orgID, chName,
		).Scan(&channelID)
		if err != nil {
			return "", fmt.Errorf("create channel: %w", err)
		}
	}

	// Ensure both users are members
	for _, uid := range []string{user1, user2} {
		_, _ = s.db.Pool().Exec(ctx,
			`INSERT INTO channel_members (channel_id, member_id, member_type, role)
			 VALUES ($1, $2, 'user', 'member')
			 ON CONFLICT DO NOTHING`,
			channelID, uid,
		)
	}

	return channelID, nil
}

// ── Channel management ──────────────────────────────────────────

// CreateGroupChannel creates a new group channel.
func (s *MessageService) CreateGroupChannel(ctx context.Context, orgID, name, creatorID string) (string, error) {
	if s.db == nil {
		return "", fmt.Errorf("database not available")
	}
	// Use orgID as a fallback creator if creatorID is not a UUID
	creatorUUID := creatorID
	if len(creatorID) != 36 || creatorID[8] != '-' {
		creatorUUID = orgID // fallback to org owner
	}
	var channelID string
	err := s.db.Pool().QueryRow(ctx,
		`INSERT INTO channels (organization_id, name, type, is_agent_channel, created_by)
		 VALUES ($1, $2, 'group', true, $3::uuid) RETURNING id`,
		orgID, name, creatorUUID,
	).Scan(&channelID)
	if err != nil {
		return "", fmt.Errorf("create group channel: %w", err)
	}
	// Add creator as admin member
	_, _ = s.db.Pool().Exec(ctx,
		`INSERT INTO channel_members (channel_id, member_id, member_type, role)
		 VALUES ($1, $2, 'user', 'admin') ON CONFLICT DO NOTHING`,
		channelID, creatorID,
	)
	return channelID, nil
}

// AddChannelMember adds a user or agent to a channel.
func (s *MessageService) AddChannelMember(ctx context.Context, channelID, memberID, memberType, role string) error {
	if s.db == nil {
		return fmt.Errorf("database not available")
	}
	_, err := s.db.Pool().Exec(ctx,
		`INSERT INTO channel_members (channel_id, member_id, member_type, role)
		 VALUES ($1::uuid, $2, $3, $4) ON CONFLICT DO NOTHING`,
		channelID, memberID, memberType, role,
	)
	return err
}

// GetChannelMembers returns all members of a channel.
func (s *MessageService) GetChannelMembers(ctx context.Context, channelID string) ([]domain.ChannelMember, error) {
	if s.db == nil {
		return nil, fmt.Errorf("database not available")
	}
	rows, err := s.db.Pool().Query(ctx,
		`SELECT member_id, member_type, role FROM channel_members WHERE channel_id = $1`,
		channelID,
	)
	if err != nil {
		return nil, fmt.Errorf("query channel members: %w", err)
	}
	defer rows.Close()

	var members []domain.ChannelMember
	for rows.Next() {
		var m domain.ChannelMember
		if err := rows.Scan(&m.MemberID, &m.MemberType, &m.Role); err != nil {
			return nil, fmt.Errorf("scan member: %w", err)
		}
		members = append(members, m)
	}
	return members, nil
}

// ListChannels returns channels the user is a member of.
func (s *MessageService) ListChannels(ctx context.Context, userID string) ([]domain.Channel, error) {
	if s.db == nil {
		return nil, fmt.Errorf("database not available")
	}
	rows, err := s.db.Pool().Query(ctx,
		`SELECT c.id, c.organization_id, c.name, c.type, c.is_agent_channel, c.created_by, c.created_at,
		        (SELECT COUNT(*) FROM messages m
		          WHERE m.channel_id = c.id
		            AND m.sender_type <> 'system'
		            AND m.sender_id <> $1::uuid
		            AND m.created_at > COALESCE(cr.last_read_at, c.created_at))::int AS unread_count,
		        COALESCE(lm.body, '') AS last_message,
		        COALESCE(lm.sender_type, '') AS last_sender_type,
		        COALESCE(lm.sender_id::text, '') AS last_sender_id,
		        COALESCE(lm.created_at, c.created_at) AS last_message_at
		 FROM channels c
		 INNER JOIN channel_members cm ON cm.channel_id = c.id
		 LEFT JOIN channel_reads cr ON cr.channel_id = c.id AND cr.user_id = $1::uuid
		 LEFT JOIN LATERAL (
		     SELECT m.content->>'body' AS body, m.sender_type, m.sender_id, m.created_at
		     FROM messages m
		     WHERE m.channel_id = c.id AND m.sender_type <> 'system'
		     ORDER BY m.created_at DESC LIMIT 1
		 ) lm ON TRUE
		 WHERE cm.member_id = $1
		 ORDER BY COALESCE(lm.created_at, c.created_at) DESC`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list channels: %w", err)
	}
	defer rows.Close()

	var channels []domain.Channel
	for rows.Next() {
		var ch domain.Channel
		if err := rows.Scan(&ch.ID, &ch.OrganizationID, &ch.Name, &ch.Type,
			&ch.IsAgentChannel, &ch.CreatedBy, &ch.CreatedAt, &ch.UnreadCount,
			&ch.LastMessage, &ch.LastMessageSenderType, &ch.LastMessageSenderID, &ch.LastMessageAt); err != nil {
			return nil, fmt.Errorf("scan channel: %w", err)
		}
		channels = append(channels, ch)
	}
	return channels, nil
}

// GetOrCreateDirectWithAgent 获取/创建「人类用户 ↔ AI 员工」的私聊频道（幂等）。
func (s *MessageService) GetOrCreateDirectWithAgent(ctx context.Context, orgID, userID, agentID string) (string, error) {
	if s.db == nil {
		return "", fmt.Errorf("database not available")
	}
	if len(userID) != 36 || len(agentID) != 36 {
		return "", fmt.Errorf("invalid user or agent id")
	}
	var channelID string
	err := s.db.Pool().QueryRow(ctx, `
		SELECT c.id FROM channels c
		JOIN channel_members u ON u.channel_id = c.id AND u.member_id = $1::uuid AND u.member_type = 'user'
		JOIN channel_members a ON a.channel_id = c.id AND a.member_id = $2::uuid AND a.member_type = 'agent'
		WHERE c.type = 'direct' AND c.organization_id = $3::uuid
		ORDER BY c.created_at LIMIT 1`,
		userID, agentID, orgID,
	).Scan(&channelID)
	if err == nil {
		return channelID, nil
	}

	var agentName string
	if err := s.db.Pool().QueryRow(ctx, `SELECT name FROM agents WHERE id = $1::uuid`, agentID).Scan(&agentName); err != nil {
		return "", fmt.Errorf("agent not found: %w", err)
	}
	name := agentName
	if name == "" {
		name = "私聊"
	}
	if err := s.db.Pool().QueryRow(ctx, `
		INSERT INTO channels (organization_id, name, type, is_agent_channel, created_by)
		VALUES ($1::uuid, $2, 'direct', true, $3::uuid)
		RETURNING id`,
		orgID, name, userID,
	).Scan(&channelID); err != nil {
		return "", fmt.Errorf("create direct channel: %w", err)
	}
	_, _ = s.db.Pool().Exec(ctx,
		`INSERT INTO channel_members (channel_id, member_id, member_type, role)
		 VALUES ($1::uuid, $2::uuid, 'user', 'admin') ON CONFLICT DO NOTHING`,
		channelID, userID)
	_, _ = s.db.Pool().Exec(ctx,
		`INSERT INTO channel_members (channel_id, member_id, member_type, role)
		 VALUES ($1::uuid, $2::uuid, 'agent', 'member') ON CONFLICT DO NOTHING`,
		channelID, agentID)
	_, _ = s.db.Pool().Exec(ctx,
		`INSERT INTO channel_reads (channel_id, user_id, last_read_at)
		 VALUES ($1::uuid, $2::uuid, NOW())
		 ON CONFLICT (channel_id, user_id) DO UPDATE SET last_read_at = NOW()`,
		channelID, userID)
	return channelID, nil
}

// MarkChannelRead 把该用户在某频道的已读时间更新为当前时间。
func (s *MessageService) MarkChannelRead(ctx context.Context, channelID, userID string) error {
	if s.db == nil {
		return fmt.Errorf("database not available")
	}
	_, err := s.db.Pool().Exec(ctx, `
		INSERT INTO channel_reads (channel_id, user_id, last_read_at)
		VALUES ($1::uuid, $2::uuid, NOW())
		ON CONFLICT (channel_id, user_id) DO UPDATE SET last_read_at = NOW()`,
		channelID, userID)
	if err != nil {
		return fmt.Errorf("mark channel read: %w", err)
	}
	return nil
}

// GetChannelAgents returns agent IDs that are members of a channel.
func (s *MessageService) GetChannelAgents(ctx context.Context, channelID string) ([]string, error) {
	if s.db == nil {
		return nil, fmt.Errorf("database not available")
	}
	rows, err := s.db.Pool().Query(ctx,
		`SELECT member_id FROM channel_members
		 WHERE channel_id = $1 AND member_type = 'agent'`,
		channelID,
	)
	if err != nil {
		return nil, fmt.Errorf("query channel agents: %w", err)
	}
	defer rows.Close()

	var agentIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan agent id: %w", err)
		}
		agentIDs = append(agentIDs, id)
	}
	return agentIDs, nil
}

// Ensure time import is used (needed by domain model)
var _ = time.Now
