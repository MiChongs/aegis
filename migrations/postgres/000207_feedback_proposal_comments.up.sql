-- 新功能提议的评论（docs/feedback-proposals.md「评论」）：同一应用的用户在提议下补充想法、点赞，
-- 处理人以官方身份发评论。投票中与待做阶段可以发，已上线与不再公开的只能看。
CREATE TABLE IF NOT EXISTS feedback_proposal_comments (
    id BIGSERIAL PRIMARY KEY,
    ticket_id BIGINT NOT NULL REFERENCES feedback_proposals(ticket_id) ON DELETE CASCADE,
    appid BIGINT NOT NULL,
    -- user 应用用户；admin 处理人以官方身份发的
    author_type VARCHAR(8) NOT NULL CHECK (author_type IN ('user', 'admin')),
    user_id BIGINT NULL REFERENCES users(id) ON DELETE CASCADE,
    admin_id BIGINT NULL,
    content TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_feedback_proposal_comments_author CHECK (
        (author_type = 'user' AND user_id IS NOT NULL) OR (author_type = 'admin' AND admin_id IS NOT NULL))
);
CREATE INDEX IF NOT EXISTS idx_feedback_proposal_comments_ticket ON feedback_proposal_comments (ticket_id, created_at DESC, id DESC);
-- 发评论频率按人数库
CREATE INDEX IF NOT EXISTS idx_feedback_proposal_comments_user ON feedback_proposal_comments (user_id, created_at DESC) WHERE user_id IS NOT NULL;

-- 每人每条评论一个赞；赞数直接从这里数，账号注销时赞随之删除
CREATE TABLE IF NOT EXISTS feedback_proposal_comment_likes (
    comment_id BIGINT NOT NULL REFERENCES feedback_proposal_comments(id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (comment_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_feedback_proposal_comment_likes_user ON feedback_proposal_comment_likes (user_id);

-- 举报：每人每条评论一次，处理人在控制台按举报数看
CREATE TABLE IF NOT EXISTS feedback_proposal_comment_reports (
    comment_id BIGINT NOT NULL REFERENCES feedback_proposal_comments(id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    reason VARCHAR(200) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (comment_id, user_id)
);

-- 评论配图沿用反馈附件的上传通道：上传时三个归属都为空，发评论时挂到 comment_id 上
ALTER TABLE ticket_attachments ADD COLUMN IF NOT EXISTS comment_id BIGINT NULL
    REFERENCES feedback_proposal_comments(id) ON DELETE CASCADE;
CREATE INDEX IF NOT EXISTS idx_ticket_attachments_comment ON ticket_attachments (comment_id) WHERE comment_id IS NOT NULL;
