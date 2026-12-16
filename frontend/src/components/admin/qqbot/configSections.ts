import type { QQBotConfig } from '@/api/qqcommunity'
export const configSections = {
  connection: ['enabled', 'app_id', 'app_secret', 'sandbox', 'clear_app_secret', 'command_reply_format'],
  groups: ['allowed_groups', 'group_policies'],
  chat: ['chat_disabled', 'base_url', 'api_key', 'chat_model', 'scene_models', 'backup_enabled', 'backup_base_url', 'backup_model', 'backup_api_key', 'clear_backup_api_key', 'chat_protocol', 'system_prompt', 'max_output_tokens', 'clear_api_key'],
  'runtime-chat': ['runtime_chat'],
  knowledge: ['site_knowledge'],
  images: ['image_enabled', 'image_base_url', 'image_api_key', 'image_model', 'image_size', 'image_output_format', 'clear_image_api_key'],
  'group-admins': ['group_admins'], moderation: ['moderation'], commands: ['custom_commands'],
  notifications: ['price_notifications', 'health_notifications', 'notification_quiet_hours'],
  limits: ['daily_chat_limit', 'daily_image_limit', 'total_daily_chat_limit', 'total_daily_image_limit', 'cooldown_seconds', 'reward_alert_daily', 'reward_budget_daily']
} as const satisfies Record<string, readonly (keyof QQBotConfig)[]>
export type ConfigSection = keyof typeof configSections
export function pickSection(config: QQBotConfig, section: ConfigSection): Partial<QQBotConfig> {
  return Object.fromEntries(configSections[section].map(key => [key, config[key]]))
}
export function cloneConfig<T>(value: T): T { return JSON.parse(JSON.stringify(value)) as T }
