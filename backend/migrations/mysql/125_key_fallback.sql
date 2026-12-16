ALTER TABLE api_keys
    ADD COLUMN fallback_group_id BIGINT NULL,
    ADD COLUMN fallback_subscription_id BIGINT NULL,
    ADD INDEX idx_key_fallback_group (fallback_group_id),
    ADD INDEX idx_key_fallback_subscription (fallback_subscription_id);
