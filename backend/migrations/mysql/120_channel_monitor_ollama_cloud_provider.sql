ALTER TABLE `channel_monitors`
    MODIFY COLUMN `provider` ENUM(
        'openai','anthropic','gemini','grok','antigravity','kimi','zhipu','deepseek',
        'minimax','opencode_go','ollama_cloud'
    ) NOT NULL;

ALTER TABLE `channel_monitor_request_templates`
    MODIFY COLUMN `provider` ENUM(
        'openai','anthropic','gemini','grok','antigravity','kimi','zhipu','deepseek',
        'minimax','opencode_go','ollama_cloud'
    ) NOT NULL;
