ALTER TABLE account_model_checks ADD COLUMN bank MEDIUMTEXT NULL, ADD COLUMN streak INT NOT NULL DEFAULT 0;
ALTER TABLE group_check_history ADD COLUMN answers MEDIUMTEXT NULL, ADD COLUMN tokens BIGINT NOT NULL DEFAULT 0;
CREATE TABLE quality_budget_config (
    id INT PRIMARY KEY, version BIGINT NOT NULL, config JSON NULL
);
INSERT INTO quality_budget_config(id,version) VALUES(1,1);
CREATE TABLE quality_budget_daily (
    day_key DATE NOT NULL,
    judge TINYINT NOT NULL,
    account_id BIGINT NOT NULL,
    requests BIGINT NOT NULL DEFAULT 0,
    tokens BIGINT NOT NULL DEFAULT 0,
    unknown_requests BIGINT NOT NULL DEFAULT 0,
    estimated_usd DECIMAL(24,10) NOT NULL DEFAULT 0,
    unpriced_requests BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY(day_key, judge, account_id)
);
CREATE TABLE quality_human_reviews (
    run_id VARCHAR(128) PRIMARY KEY,
    reviewer BIGINT NOT NULL,
    verdict VARCHAR(20) NOT NULL,
    reason VARCHAR(500) NOT NULL,
    reviewed_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
