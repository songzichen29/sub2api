CREATE TABLE coupon_wallet (
    coupon_id BIGINT PRIMARY KEY,
    user_id BIGINT NOT NULL,
    template_id BIGINT NOT NULL,
    source VARCHAR(24) NOT NULL,
    event_key VARCHAR(191) NOT NULL,
    issued_at DATETIME(6) NOT NULL,
    UNIQUE KEY uq_wallet_event(source,event_key,user_id,template_id),
    KEY idx_wallet_owner(user_id,issued_at)
);
CREATE TABLE qq_coupon_rules (
    scene VARCHAR(24) PRIMARY KEY,
    template_id BIGINT NOT NULL,
    valid_days INT NOT NULL
);
