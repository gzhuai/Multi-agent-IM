-- v3.1: 频道已读时间（未读数）
CREATE TABLE IF NOT EXISTS channel_reads (
    channel_id   UUID NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    user_id      UUID NOT NULL,
    last_read_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (channel_id, user_id)
);

-- 已有成员默认从当前时间起算未读（避免历史种子消息立刻变成未读）
INSERT INTO channel_reads (channel_id, user_id, last_read_at)
SELECT cm.channel_id, cm.member_id, NOW()
FROM channel_members cm
WHERE cm.member_type = 'user'
ON CONFLICT (channel_id, user_id) DO NOTHING;
