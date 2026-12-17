CREATE TABLE IF NOT EXISTS account_channel_tags (
    id BIGINT AUTO_INCREMENT PRIMARY KEY,
    name VARCHAR(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_as_ci NOT NULL UNIQUE,
    color VARCHAR(7) NOT NULL,
    archived BOOLEAN NOT NULL DEFAULT FALSE,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

SET @exists_count = (SELECT COUNT(*) FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'accounts' AND column_name = 'channel_tag_id');
SET @ddl = IF(@exists_count = 0,
    'ALTER TABLE accounts ADD COLUMN channel_tag_id BIGINT NULL', 'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @exists_count = (SELECT COUNT(*) FROM information_schema.statistics
    WHERE table_schema = DATABASE() AND table_name = 'accounts' AND index_name = 'accounts_channel_tag_live_idx');
SET @ddl = IF(@exists_count = 0,
    'CREATE INDEX accounts_channel_tag_live_idx ON accounts (channel_tag_id, deleted_at)', 'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @exists_count = (SELECT COUNT(*) FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'usage_logs' AND column_name = 'channel_tag_id');
SET @ddl = IF(@exists_count = 0,
    'ALTER TABLE usage_logs ADD COLUMN channel_tag_id BIGINT NULL', 'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @exists_count = (SELECT COUNT(*) FROM information_schema.columns
    WHERE table_schema = DATABASE() AND table_name = 'batch_image_jobs' AND column_name = 'channel_tag_id');
SET @ddl = IF(@exists_count = 0,
    'ALTER TABLE batch_image_jobs ADD COLUMN channel_tag_id BIGINT NULL', 'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

CREATE TABLE IF NOT EXISTS usage_channel_tag_backfills (
    id BIGINT AUTO_INCREMENT PRIMARY KEY,
    channel_tag_id BIGINT NOT NULL,
    account_ids JSON NOT NULL,
    start_at DATETIME(6) NOT NULL,
    end_at DATETIME(6) NOT NULL,
    timezone VARCHAR(128) NOT NULL,
    requests BIGINT NOT NULL,
    created_by BIGINT NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    revoked_by BIGINT,
    revoked_at DATETIME(6),
    FOREIGN KEY (channel_tag_id) REFERENCES account_channel_tags(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS usage_channel_tag_scopes (
    batch_id BIGINT NOT NULL,
    account_id BIGINT NOT NULL,
    PRIMARY KEY (batch_id, account_id),
    INDEX usage_channel_tag_scopes_account_idx (account_id, batch_id),
    FOREIGN KEY (batch_id) REFERENCES usage_channel_tag_backfills(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS usage_channel_tag_members (
    batch_id BIGINT NOT NULL,
    usage_log_id BIGINT NOT NULL,
    PRIMARY KEY (batch_id, usage_log_id),
    INDEX usage_channel_tag_members_log_idx (usage_log_id, batch_id),
    FOREIGN KEY (batch_id) REFERENCES usage_channel_tag_backfills(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
