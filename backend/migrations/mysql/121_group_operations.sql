CREATE TABLE IF NOT EXISTS group_routing_tiers (
    group_id BIGINT PRIMARY KEY,
    enabled BOOLEAN NOT NULL,
    tiers JSON NOT NULL,
    FOREIGN KEY (group_id) REFERENCES `groups`(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS account_model_checks (
    id BIGINT AUTO_INCREMENT PRIMARY KEY,
    group_id BIGINT NOT NULL,
    account_id BIGINT NOT NULL,
    model VARCHAR(191) COLLATE utf8mb4_bin NOT NULL,
    auto_isolate BOOLEAN NOT NULL DEFAULT FALSE,
    interval_minutes INT NOT NULL,
    cooldown_minutes INT NOT NULL,
    recovery_passes INT NOT NULL,
    blocked BOOLEAN NOT NULL DEFAULT FALSE,
    passes INT NOT NULL DEFAULT 0,
    next_run DATETIME(6) NOT NULL,
    lease_until DATETIME(6),
    revision BIGINT NOT NULL DEFAULT 1,
    UNIQUE KEY uq_account_model (account_id, model),
    KEY ix_held_model (blocked, model, account_id),
    KEY ix_quality_due (next_run),
    FOREIGN KEY (group_id) REFERENCES `groups`(id) ON DELETE CASCADE,
    FOREIGN KEY (account_id) REFERENCES accounts(id) ON DELETE CASCADE
) CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS group_probes (
    group_id BIGINT PRIMARY KEY,
    model VARCHAR(191) COLLATE utf8mb4_bin NOT NULL,
    idle_window_minutes INT NOT NULL,
    min_requests INT NOT NULL,
    duration_minutes INT NOT NULL,
    interval_seconds INT NOT NULL,
    round_until DATETIME(6),
    next_run DATETIME(6) NOT NULL,
    lease_until DATETIME(6),
    revision BIGINT NOT NULL DEFAULT 1,
    FOREIGN KEY (group_id) REFERENCES `groups`(id) ON DELETE CASCADE
) CHARACTER SET utf8mb4;

CREATE TABLE IF NOT EXISTS group_check_history (
    id BIGINT AUTO_INCREMENT PRIMARY KEY,
    group_id BIGINT NOT NULL,
    account_id BIGINT NOT NULL,
    model VARCHAR(191) NOT NULL,
    kind VARCHAR(16) NOT NULL,
    verdict VARCHAR(20) NOT NULL,
    detail VARCHAR(512) NOT NULL,
    latency_ms BIGINT NOT NULL,
    created_at DATETIME(6) NOT NULL,
    KEY ix_group_history (group_id, id)
) CHARACTER SET utf8mb4;
