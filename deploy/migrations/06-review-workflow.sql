-- v3.1: 评审工作流（文档版本 + 评审工作流 + 评审记录）
CREATE TABLE IF NOT EXISTS document_versions (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    document_id UUID NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    version     INT NOT NULL,
    content     TEXT NOT NULL,
    size_bytes  INT NOT NULL DEFAULT 0,
    created_by  UUID,
    note        VARCHAR(300) NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (document_id, version)
);

CREATE TABLE IF NOT EXISTS review_workflows (
    id              UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    channel_id      UUID NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    document_id     UUID NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    document_name   VARCHAR(300) NOT NULL DEFAULT '',
    author_id       UUID NOT NULL REFERENCES agents(id),
    reviewer_id     UUID NOT NULL REFERENCES agents(id),
    status          VARCHAR(30) NOT NULL DEFAULT 'reviewing', -- reviewing | revising | passed | escalated | cancelled
    round           INT NOT NULL DEFAULT 1,
    max_rounds      INT NOT NULL DEFAULT 2,
    current_version INT NOT NULL DEFAULT 1,
    created_by      UUID,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (author_id <> reviewer_id)
);
CREATE INDEX IF NOT EXISTS idx_review_workflows_channel ON review_workflows(channel_id, created_at DESC);

CREATE TABLE IF NOT EXISTS document_reviews (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    workflow_id UUID NOT NULL REFERENCES review_workflows(id) ON DELETE CASCADE,
    document_id UUID NOT NULL,
    version     INT NOT NULL,
    reviewer_id UUID NOT NULL,
    verdict     VARCHAR(20) NOT NULL DEFAULT 'unknown', -- pass | revise | unknown
    must_fix    JSONB NOT NULL DEFAULT '[]'::jsonb,
    body        TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_document_reviews_workflow ON document_reviews(workflow_id, created_at);
