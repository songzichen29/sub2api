INSERT INTO settings (`key`, value, updated_at)
SELECT 'qqc_site_ranking_config', rules.value, rules.updated_at
FROM settings rules
JOIN settings bot ON bot.`key` = 'qqc_config'
LEFT JOIN settings current_rules ON current_rules.`key` = 'qqc_site_ranking_config'
WHERE rules.`key` = CONCAT('qqc_ranking_config:', JSON_UNQUOTE(JSON_EXTRACT(bot.value, '$.app_id')))
  AND current_rules.`key` IS NULL;

INSERT INTO qqc_ranking_config_versions (app_id, effective_day, config, updated_at)
SELECT '', previous_rules.effective_day, previous_rules.config, previous_rules.updated_at
FROM qqc_ranking_config_versions previous_rules
JOIN settings bot ON bot.`key` = 'qqc_config'
LEFT JOIN qqc_ranking_config_versions current_rules
    ON current_rules.app_id = '' AND current_rules.effective_day = previous_rules.effective_day
WHERE previous_rules.app_id = JSON_UNQUOTE(JSON_EXTRACT(bot.value, '$.app_id'))
  AND previous_rules.app_id <> ''
  AND current_rules.app_id IS NULL;

SET @exists_count = (SELECT COUNT(*) FROM information_schema.statistics
    WHERE table_schema = DATABASE() AND table_name = 'qqc_ranking_claims' AND index_name = 'idx_qqc_ranking_claims_site_user');
SET @ddl = IF(@exists_count = 0,
    'CREATE INDEX idx_qqc_ranking_claims_site_user ON qqc_ranking_claims (user_id, ranking_day DESC, id DESC)', 'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @exists_count = (SELECT COUNT(*) FROM information_schema.statistics
    WHERE table_schema = DATABASE() AND table_name = 'qqc_rewards' AND index_name = 'idx_qqc_rewards_site_budget');
SET @ddl = IF(@exists_count = 0,
    'CREATE INDEX idx_qqc_rewards_site_budget ON qqc_rewards (created_at, amount)', 'SELECT 1');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
