-- v3.1: 频道级审批模式（always=执行前需人类审批；off=对话模式免审批）
ALTER TABLE channels ADD COLUMN IF NOT EXISTS approval_mode VARCHAR(20) NOT NULL DEFAULT 'always';
