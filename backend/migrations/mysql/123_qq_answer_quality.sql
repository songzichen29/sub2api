CREATE TABLE IF NOT EXISTS qqc_answer_feedback (
    id BIGINT AUTO_INCREMENT PRIMARY KEY,
    app_id VARCHAR(32) NOT NULL,
    group_id VARCHAR(32) NOT NULL,
    turn_id CHAR(64) NOT NULL,
    voter_hash CHAR(64) NOT NULL,
    reason VARCHAR(32) NOT NULL,
    question TEXT NOT NULL,
    answer TEXT NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    UNIQUE KEY uq_qq_feedback (app_id,group_id,turn_id,voter_hash),
    KEY ix_qq_feedback_time (app_id,updated_at)
) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin;

CREATE TABLE IF NOT EXISTS qqc_review_cases (
    id BIGINT AUTO_INCREMENT PRIMARY KEY,
    app_id VARCHAR(32) NOT NULL,
    group_id VARCHAR(32) NOT NULL,
    question TEXT NOT NULL,
    expected VARCHAR(16) NOT NULL,
    keyword VARCHAR(255) NOT NULL DEFAULT '',
    status VARCHAR(16) NOT NULL DEFAULT 'ready',
    run_id VARCHAR(64) NOT NULL DEFAULT '',
    actual VARCHAR(16) NOT NULL DEFAULT '',
    model_route VARCHAR(255) NOT NULL DEFAULT '',
    answer TEXT NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    KEY ix_qq_review_queue (app_id,status,updated_at)
) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin;
