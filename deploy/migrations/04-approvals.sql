-- v3.1: 审批记录持久化（内存 pending futures 仍为实时决策来源；本表用于留存/追溯）
CREATE TABLE IF NOT EXISTS approvals (
    id                 TEXT PRIMARY KEY,
    channel_id         TEXT NOT NULL DEFAULT '',
    agent_id           TEXT NOT NULL DEFAULT '',
    agent_name         TEXT NOT NULL DEFAULT '',
    tool_name          TEXT NOT NULL DEFAULT '',
    action_description TEXT NOT NULL DEFAULT '',
    risk_level         TEXT NOT NULL DEFAULT 'high',
    tool_params        JSONB NOT NULL DEFAULT '{}'::jsonb,
    timeout_seconds    INT NOT NULL DEFAULT 300,
    status             TEXT NOT NULL DEFAULT 'pending', -- pending | approved | denied | timeout
    comment            TEXT NOT NULL DEFAULT '',
    actor              TEXT NOT NULL DEFAULT '',
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at         TIMESTAMPTZ,
    resolved_at        TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_approvals_status_channel
    ON approvals(status, channel_id, created_at DESC);
