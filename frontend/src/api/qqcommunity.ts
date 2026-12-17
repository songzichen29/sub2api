import { apiClient } from './client'
function versions(headers: Record<string, unknown>) {
 const extra: { _version?: string; _sections?: Record<string, string> } = { _version: (headers?.['x-qqbot-config-version'] || headers?.etag) as string | undefined }
 if (headers?.['x-qqbot-checkin-version']) extra._sections = Object.fromEntries(['checkin', 'tasks', 'periodic_tasks'].map(key => [key, headers[`x-qqbot-${key}-version`] as string]))
 return extra
}
async function versionedGet<T>(path: string): Promise<T> { const r = await apiClient.get<T>(path); return { ...r.data, ...versions(r.headers) } }
async function versionedPut<T extends { _version?: string; _section?: string }>(path: string, value: T): Promise<T> { const r = await apiClient.put<T>(path, value, { headers: { 'If-Match': value._version || '', 'X-QQBot-Section': value._section || '' } }); return { ...r.data, ...versions(r.headers) } }


export interface QQBotCustomCommand { command: string; reply: string; enabled: boolean }
export interface QQSiteKnowledgeEntry { id: string; title: string; category: string; content: string; url: string; keywords: string[]; enabled: boolean; updated_at: string }
export interface QQSiteKnowledgeConfig { enabled: boolean; content: string; entries?: QQSiteKnowledgeEntry[] }
export function defaultSiteKnowledgeConfig(): QQSiteKnowledgeConfig {
  return { enabled: false, content: '' }
}
export interface QQGroupAdmin { app_id: string; group_id: string; member_id: string; nickname: string }
export interface QQModerationConfig {
  enabled: boolean; groups: string[]; repeat_window_seconds: number; repeat_count: number
  burst_window_seconds: number; burst_count: number; mute_minutes: number
  repeat_offense_minutes: number; escalated_mute_minutes: number
  report_enabled: boolean; report_mute_minutes: number
  exemptions: { group_id: string; member_id: string; nickname?: string }[]
}
export function defaultModerationConfig(): QQModerationConfig {
  return { enabled: false, groups: [], repeat_window_seconds: 15, repeat_count: 4,
    burst_window_seconds: 10, burst_count: 10, mute_minutes: 5,
    repeat_offense_minutes: 30, escalated_mute_minutes: 30,
    report_enabled: false, report_mute_minutes: 5, exemptions: [] }
}
export interface QQModerationRecord {
  id: string; group_id: string; member_id: string; reason: string; mute_seconds: number
  created_at: string; mute_status: string; recall_total: number; recall_succeeded: number; pending: number; error: string
}
export interface QQAutonomousConfig {
  enabled: boolean; groups: string[]; names: string[]; topics: string[]
  sample_percent: number; cooldown_seconds: number; min_messages: number
  member_cooldown_seconds: number; hourly_replies: number; daily_replies: number; daily_calls: number
  start_hour: number; end_hour: number; followup_seconds: number; max_chars: number; mention_user: boolean
  media_enabled: boolean; media_sample_percent: number; media_daily_calls: number
}
export function defaultAutonomousConfig(): QQAutonomousConfig {
  return { enabled: false, groups: [], names: ['CTAV'], topics: [], sample_percent: 15, cooldown_seconds: 120,
    min_messages: 6, member_cooldown_seconds: 600, hourly_replies: 3, daily_replies: 20, daily_calls: 40,
    start_hour: 9, end_hour: 23, followup_seconds: 60, max_chars: 100, mention_user: false,
    media_enabled: false, media_sample_percent: 10, media_daily_calls: 100 }
}
export interface QQHealthNotificationConfig {
	heartbeat_enabled?: boolean; heartbeat_group?: string; heartbeat_minutes?: number
  enabled: boolean; groups: string[]; minimum_samples: number; error_percent: number
  recovery_percent: number; ttft_seconds: number; failure_minutes: number; recovery_minutes: number; cooldown_minutes: number
}
export function defaultHealthNotificationConfig(): QQHealthNotificationConfig {
  return { enabled: false, groups: [], minimum_samples: 50, error_percent: 20, recovery_percent: 5,
    ttft_seconds: 10, failure_minutes: 3, recovery_minutes: 2, cooldown_minutes: 30,
    heartbeat_enabled: false, heartbeat_group: '', heartbeat_minutes: 5 }
}
export interface QQGroupPolicy {
  group_id: string; label: string; disable_chat: boolean; disable_images: boolean
  disable_activities: boolean; disable_notifications: boolean; chat_daily_limit: number | null; image_daily_limit: number | null
}
export interface QQReplyRule {
  mode?: 'text' | 'voice'
  voice?: string
  prompt?: string
}
export interface QQReplySettings {
  revision?: number
  group_defaults?: QQReplyRule
  groups?: Record<string, QQReplyRule>
  private_users?: Record<string, QQReplyRule>
}
export interface QQRuntimeChatConfig {
  private_chat_enabled: boolean; private_users: string[]
  analysis: { owner: string }
  enabled: boolean; names: string[]; ambient_enabled: boolean; ambient_groups: string[]
  sample_percent: number; start_hour: number; end_hour: number
  daily_calls: number; hourly_replies: number; daily_replies: number
  image_input_enabled: boolean; media_daily_calls: number
  web_enabled: boolean; memes_enabled: boolean; collect_memes: boolean
  context_window_tokens: number; welcome_enabled: boolean; welcome_message: string
  proactive_enabled: boolean; proactive_groups: string[]; proactive_times: string[]; proactive_idle_minutes: number
}
export function defaultRuntimeChatConfig(): QQRuntimeChatConfig {
  return { enabled: true, private_chat_enabled: false, private_users: [], analysis: { owner: '' }, names: ['小碗', '大碗'], ambient_enabled: false, ambient_groups: [],
    sample_percent: 100, start_hour: 8, end_hour: 2, daily_calls: 1800, hourly_replies: 100, daily_replies: 1000,
    image_input_enabled: true, web_enabled: true, memes_enabled: true, collect_memes: true,
    media_daily_calls: 100, context_window_tokens: 65536,
    proactive_enabled: false, proactive_groups: [], proactive_times: ['12:00', '14:00', '18:00', '21:00'], proactive_idle_minutes: 10,
    welcome_enabled: true, welcome_message: '欢迎 {name} 加入本群！我是小碗，可以陪大家聊天，也能查询余额和今日用量。发送“帮助”查看功能，账户查询需要先绑定。' }
}
export interface QQChatRuntimeStatus {
  enabled: boolean; connected: boolean; revision: string; expected_revision: string; last_seen_at?: string
  sessions: number; messages: number; summaries: number
  day?: string; daily_calls?: number; daily_sent?: number; daily_failed?: number; unconfirmed?: number
  queued?: number; active?: number; metrics_available?: boolean; recent?: QQChatRuntimeRecord[]
}
export interface QQChatRuntimeRecord {
  id: string; scope: string; sender: string; message_id: string; status: string; reason: string
  created: number; updated: number
}
export interface QQBotConfig {
	runtime_chat?: QQRuntimeChatConfig
  reply_settings?: QQReplySettings
	command_reply_format?: 'image' | 'text'
  _version?: string
  notification_quiet_hours?: { enabled: boolean; start_hour: number; end_hour: number }
  section_versions?: Record<string, string>
  chat_disabled?: boolean
  meme_enabled?: boolean
  group_policies?: QQGroupPolicy[]
  reward_alert_daily?: number
  reward_budget_daily?: number | null
  moderation?: QQModerationConfig
  health_notifications?: QQHealthNotificationConfig
  autonomous?: QQAutonomousConfig
  enabled: boolean; app_id: string; app_secret: string; app_secret_set: boolean; sandbox: boolean
  allowed_groups: string[]; base_url: string; api_key: string; api_key_set: boolean
  custom_commands: QQBotCustomCommand[]
  site_knowledge?: QQSiteKnowledgeConfig
  group_admins?: QQGroupAdmin[]
  price_notifications?: { enabled: boolean; scheduled: boolean; groups: string[] }
  scene_models: Record<string, string>
  backup_enabled: boolean; backup_base_url: string; backup_model: string
  backup_api_key: string; backup_api_key_set: boolean; clear_backup_api_key?: boolean
  chat_model: string; chat_protocol: 'chat_completions' | 'responses'
  image_enabled: boolean; image_base_url: string; image_api_key: string; image_api_key_set: boolean
  image_model: string; image_size: string; system_prompt: string; max_output_tokens: number
  image_output_format?: '' | 'png' | 'jpeg' | 'webp' | 'gif'
  history_messages?: number; daily_chat_limit: number; daily_image_limit: number
  total_daily_chat_limit: number; total_daily_image_limit: number; cooldown_seconds: number
  checkin_reward: number; invite_reward: number; invite_daily_limit: number
  invite_min_recharge_total?: number; invite_min_recharge_30d?: number; invite_recharge_window_days?: number
  clear_app_secret?: boolean; clear_api_key?: boolean; clear_image_api_key?: boolean
}
export interface QQRecentMember {
  group_id: string; member_id: string; nickname: string; email: string
  message_preview: string; last_seen_at: string
}
export interface QQMemberOption extends QQRecentMember { group_label: string }
export interface QQMemberPage { app_id: string; items: QQMemberOption[]; total: number; page: number; page_size: number }
export type QQSiteQueryKind = 'model_price' | 'channel_status' | 'activity_rules' | 'account_balance' | 'today_usage' | 'lottery_chances'
export type QQSiteQueryStatus = 'succeeded' | 'not_found' | 'unavailable' | 'failed'
export interface QQSiteQueryDecision {
  kind: QQSiteQueryKind; model: string; activity: string; page: number
  status: QQSiteQueryStatus; error_code: string; duration_ms: number
}
export interface QQChatExecution {
  attempts: number
  retries: number
  usage_complete: boolean
  last_error_code?: string
}
export interface QQChatPreviewRequest { group_id: string; member_id?: string; question: string }
export interface QQChatPreviewResult {
  text: string; action: string; input_tokens: number; output_tokens: number; duration_ms: number
  knowledge_sources: { id: string; title: string; url: string; updated_at: string }[]
  query?: QQSiteQueryDecision
  chat_execution?: QQChatExecution
}
export interface QQBotRuntime {
  chat_runtime?: QQChatRuntimeStatus
  recent_members?: QQRecentMember[]
  moderation_records?: QQModerationRecord[]
  autonomous_stats?: { group_id: string; reason: string; count: number }[]
  encryption_ready: boolean; bindings: number
  groups: { id: string; last_event: string; last_seen_at: string }[]
  jobs: { site_query?: QQSiteQueryDecision; chat_execution?: QQChatExecution; image_decision?: { tool?: string; review?: string; basis?: string; reason?: string; execution?: string; message_ref?: string; plan_ref?: string }; trigger_reason?: string; decision_reason?: string; id: string; group_id: string; member_id: string; kind: string; status: string; error: string; input_tokens: number; output_tokens: number; created_at: string }[]
  rewards: { id: number; user_id: number; kind: string; amount: number; created_at: string }[]
}
export interface QQBindingRequest { code?: string; member_id: string; group_id: string; nickname: string; expires_at: string }
export interface QQEmailBindingPreview { member_id: string; group_id: string; nickname: string; expires_at: string }
export interface QQAdminBinding {
  app_id: string; member_id: string; user_id: number; nickname: string; group_id: string
  created_at: string; email: string; user_status: string; user_deleted: boolean
}
export interface QQAdminBindingsPage { items: QQAdminBinding[]; total: number; page: number; page_size: number }
export interface QQBindingState {
  enabled: boolean
  binding: { member_id: string; group_id: string; nickname: string; created_at: string } | null
  pending: QQBindingRequest | null
}
export type QQGrowthTaskKind = 'usage_amount_days' | 'usage_amount_streak' | 'recharge_days' | 'recharge_streak' | 'binding' | 'usage_count' | 'checkin_total' | 'checkin_streak' | 'recharge_total' | 'usage_tokens' | 'usage_amount'
export interface QQGrowthReward {
  type: QQRewardType; amount: number; quantity: number; prize_name: string; claim_instructions: string
}
export interface QQGrowthTask {
  period?: 'once' | 'daily' | 'weekly'
  daily_amount?: number
  reward: QQGrowthReward
  id: string; name: string; kind: QQGrowthTaskKind; target: number; chances: number; enabled: boolean
}
export interface QQRankingPrize { rank: number; reward: QQGrowthReward }
export interface QQRankingConfig {
  _version?: string
  enabled: boolean; rewards_enabled: boolean; effective_day: string
  token_rewards: QQRankingPrize[]; amount_rewards: QQRankingPrize[]
}
export type QQCheckinConditionKind = 'usage_count_24h' | 'usage_amount_24h' | 'usage_tokens_24h' | 'usage_amount' | 'usage_tokens' | 'usage_count' | 'recharge_total' | 'recharge_recent' | 'usage_amount_days' | 'usage_amount_streak' | 'recharge_days' | 'recharge_streak'
export type QQCheckinOperator = 'and' | 'or'
export interface QQCheckinCondition {
  kind: QQCheckinConditionKind; target: number; daily_amount?: number; window_days?: number
}
export interface QQCheckinEligibility {
  operator: QQCheckinOperator
  groups: { operator: QQCheckinOperator; conditions: QQCheckinCondition[] }[]
}
export interface QQCheckinConfig {
  reward_tiers?: { min_amount: number; max_amount: number; eligibility: QQCheckinEligibility }[]
  eligibility?: QQCheckinEligibility
  counting_eligibility?: QQCheckinEligibility
  _sections?: Record<string, string>
  _section?: string
  _version?: string
  streak_reward: QQGrowthReward
  streak_days: number
  streak_chances: number
  growth: { binding_chances: number; first_usage_chances: number; checkin_30_chances: number; tasks: QQGrowthTask[]; periodic_tasks: QQGrowthTask[] }
  enabled: boolean; min_amount: number; max_amount: number
  min_recharge_total: number; min_recharge_30d: number; recharge_window_days: number
}
export interface QQInviteConfig {
  _version?: string
  invite_reward: number; invite_daily_limit: number
  min_recharge_total: number; min_recharge_30d: number; recharge_window_days: number
}
export interface QQTransferConfig {
  _version?: string
  transfer_enabled: boolean; transfer_fee_percent: number
  transfer_min_amount: number; transfer_max_amount: number
}
export interface QQTransferPreview {
  from_email: string; to_email: string; amount: string; fee: string
  net_amount: string; expires_at: string
}
export interface QQLotteryPrize { id?: string; name: string; amount: number; probability_bps: number; stock_limit?: number | null; allocated?: number }
export interface QQLotteryConfig {
  public_groups?: QQLotteryPublicGroup[]
  token_tiers?: QQCampaignTokenTier[]
  _version?: string
  enabled: boolean; title: string; recharge_step: number; chances_per_step: number; prizes: QQLotteryPrize[]
  guarantee_enabled: boolean; guarantee_every: number; guarantee_prizes: QQLotteryPrize[]
}
export interface QQLotteryPublicGroup { group_id: string; name: string; join_url: string }
// recharge_total and next_recharge are actual CNY principal; prize amounts remain USD.
export interface QQLotteryState {
  user_id: number; recharge_total: number; earned: number; bonus_chances?: number; used: number; remaining: number
  recharge_earned?: number; recharge_used?: number; recharge_remaining?: number
  bonus_used?: number; bonus_remaining?: number; legacy_used?: number
  next_recharge: number; guarantee_every: number; draws_until_guarantee: number
}
export interface QQLotteryDraw { id: number; user_id: number; email: string; member_id: string; prize_name: string; amount: number; remaining: number; created_at: string; is_guaranteed: boolean }
export interface QQLotteryDrawsPage { items: QQLotteryDraw[]; total: number; page: number; page_size: number }
export type QQActivityKind = 'checkin' | 'lottery' | 'invite'
export interface QQActivityParticipant {
  member_id: string; user_id: number; email: string; nickname: string
  bound: boolean; user_status: string; user_deleted: boolean
}
export interface QQActivityRecord {
  id: string; group_id: string; participant: QQActivityParticipant; inviter?: QQActivityParticipant
  status: string; amount: number; prize_name: string; is_guaranteed?: boolean; remaining?: number; created_at: string
  invited_at?: string; joined_at?: string; left_at?: string; rewarded_at?: string
  reward_user_id: number; reward_email: string
}
export interface QQActivityRecordsPage { items: QQActivityRecord[]; total: number; page: number; page_size: number }
export type QQRewardType = 'balance' | 'chances' | 'physical' | 'other'
export interface QQRewardCode {
  batch_name: string; reward_type: QQRewardType; amount: number; quantity: number
  prize_name: string; claim_instructions: string; target_user_id: number | null; expires_at: string | null
  source_kind?: 'code' | 'growth' | 'streak' | 'ranking'
  id: number; app_id: string; code_hint: string; status: 'unused' | 'disabled' | 'expired' | 'pending' | 'fulfilled'
  user_id: number | null; email: string; member_id: string; redeemed_at: string | null
  fulfilled_at: string | null; fulfillment_note: string; created_at: string
}
export interface QQRewardCodesPage { items: QQRewardCode[]; total: number; page: number; page_size: number }
export interface QQDiagnosticCheck { code: string; ok: boolean; message: string }
export interface QQOverview {
  chat_runtime?: QQChatRuntimeStatus
  day: string; last_event: string | null; queued: number; running: number; failed: number
  chat_used: number; image_used: number; chat_remaining: number; image_remaining: number
  reward_amount: number; pending_rewards: number; reward_alert: boolean; checks: QQDiagnosticCheck[]
}
export interface QQJobPage { items: QQBotRuntime['jobs']; total: number; page: number; page_size: number }
export interface QQConfigChange { at: string; section: string; before: Partial<QQBotConfig>; after: Partial<QQBotConfig> }
export interface QQCommandInfo { command: string; description: string; usage: string; builtin: boolean; enabled: boolean; reply: string }
export interface QQActivityPreview {
 user_id: number; bound: boolean; checkin_eligible: boolean; checkin_rule: string; checkin_done: boolean
 invite_eligible: boolean; invite_rule: string; lottery: QQLotteryState
 checkin_expected: number; lottery_expected: number; lottery_next_expected: number
 tasks: { id: string; name: string; progress: string; eligible: boolean; status: string; reward: string }[]
}
export interface QQTransferHistory { items: { id: number; from_user_id: number; to_user_id: number; from_email: string; to_email: string; amount: string; fee: string; net_amount: string; created_at: string }[]; total: number; page: number; page_size: number }
export interface QQGroupInfo { app_id: string; sandbox: boolean; group_id: string; name: string; status: 'available' | 'permission_required' | 'unavailable' | 'unconfigured' | 'rate_limited'; retry_after_seconds?: number }
export interface QQNapCatLogin {
  configured: boolean; online: boolean; connected: boolean; offline: boolean; phase: string
  scan_accepted: boolean; expected_qq: string; logged_in_qq: string; account_mismatch: boolean
  qr_code?: string; login_failed: boolean; auto_recovery?: boolean
  restart_available_at?: string
  session_health?: {
    state: 'unknown' | 'disconnected' | 'authentication_failed' | 'offline_reported' | 'stale' | 'degraded' | 'probe_ok'
    probe: string; checked_at?: string; last_success_at?: string; heartbeat_at?: string
    last_message_at?: string; auth_failed_at?: string; failures: number; alert: boolean
  }
}
export interface ReviewDraft {
  group_id: string
  question: string
  expected: string
  keyword: string
}
export interface AnswerQuality {
  feedback: {group_id: string; question: string; reason: string; answer: string; updated_at: string}[]
  cases: (ReviewDraft & {id: number; status: string; answer: string; actual: string; model_route?: string; updated_at: string})[]
}

export interface QQActivityOverview {
  version: string
  budget: number | null
  groups: string[]
  checkin: boolean
  min: number
  max: number
  lottery: boolean
  ranking: boolean
}
export interface QQRewardReportRow {
  source: string
  type: string
  status: string
  users: number
  records: number
  amount: string
  quantity: number
}

export const qqbotAPI = {
 activityOverview: async () => (await apiClient.get<QQActivityOverview>('/admin/qqbot/activity-overview')).data,
 applyTemplate: (data: { version: string; template: 'light' | 'active'; budget: number; confirmed: boolean }) =>
   apiClient.post('/admin/qqbot/activity-template', data),
 rewardReport: async (start: string, end: string) =>
   (await apiClient.get<QQRewardReportRow[]>('/admin/qqbot/reward-report', { params: { start, end } })).data,
 announce: (group: string, body: string, confirmed: boolean) =>
   apiClient.post('/admin/qqbot/announcement', { group, body, confirmed }),
 answerQuality: async () => (await apiClient.get<AnswerQuality>('/admin/qqbot/answer-quality')).data,
 addReview: (item: ReviewDraft) => apiClient.post('/admin/qqbot/review-cases', item),
 removeReview: (id: number) => apiClient.delete(`/admin/qqbot/review-cases/${id}`),
 runReview: (id: number) => apiClient.post(`/admin/qqbot/review-cases/${id}/run`),
 activityStats: async (params: QQActivityStatsFilter) => (await apiClient.get<QQActivityStatsPage>('/admin/qqbot/activity-stats', { params })).data,
 exportActivityStats: async (params: QQActivityStatsFilter) => (await apiClient.get<Blob>('/admin/qqbot/activity-stats/export', { params, responseType: 'blob' })).data,
 codeCampaigns: async () => (await apiClient.get<QQCodeCampaign[]>('/admin/qqbot/code-campaigns')).data,
 saveCodeCampaign: async (data: QQCodeCampaign) => (await apiClient.post<QQCodeCampaign>('/admin/qqbot/code-campaigns', data)).data,
 codeClaims: async (params: QQCodeClaimsFilter) => (await apiClient.get<QQCodeClaimsPage>('/admin/qqbot/code-claims', { params })).data,
 exportCodeClaims: async (params: QQCodeClaimsFilter) => (await apiClient.get<Blob>('/admin/qqbot/code-claims/export', { params, responseType: 'blob' })).data,
 resendCodeClaim: async (id: string) => (await apiClient.post<{message: string}>(`/admin/qqbot/code-claims/${encodeURIComponent(id)}/resend`, {}, { timeout: 35000 })).data,
 disableCodeClaim: async (id: string) => (await apiClient.post(`/admin/qqbot/code-claims/${encodeURIComponent(id)}/disable`)).data,
 login: async (signal?: AbortSignal) => (await apiClient.get<QQNapCatLogin>('/admin/qqbot/login', { signal, timeout: 15000 })).data,
 refreshLoginQR: async (signal?: AbortSignal) => (await apiClient.post<QQNapCatLogin>('/admin/qqbot/login/refresh', {}, { signal, timeout: 15000 })).data,
 restartLogin: async (expectedQQ: string, signal?: AbortSignal) => (await apiClient.post<{ accepted: boolean; restart_available_at: string }>('/admin/qqbot/login/restart', { expected_qq: expectedQQ, confirmed: true }, { signal, timeout: 15000 })).data,
 models: async (kind: 'chat' | 'image', config: QQBotConfig) => (await apiClient.post<{models:string[]}>(`/admin/qqbot/models/${kind}`, config, {timeout:35000})).data,
 groupInfo: async (appID: string, groupID: string, signal?: AbortSignal) => (await apiClient.get<QQGroupInfo>(`/admin/qqbot/groups/${encodeURIComponent(groupID)}/info`, { params: { app_id: appID }, signal, timeout: 10000 })).data,
 chatPreview: async (params: QQChatPreviewRequest) => (await apiClient.post<QQChatPreviewResult>('/admin/qqbot/chat-preview', params, { timeout: 180000 })).data,
 members: async (params: { app_id?: string; group_id?: string; member_id?: string; search?: string; page?: number; page_size?: number }) => (await apiClient.get<QQMemberPage>('/admin/qqbot/members', { params })).data,
 moderationRecords: async (params: Record<string, string | number>) => (await apiClient.get<{ items: QQModerationRecord[]; total: number; page: number; page_size: number }>('/admin/qqbot/moderation-records', { params })).data,
 transferHistory: async (search: string, page: number) => (await apiClient.get<QQTransferHistory>('/admin/qqbot/transfers', { params: { search, page } })).data,
 activityPreview: async (user_id: number) => (await apiClient.get<QQActivityPreview>('/admin/qqbot/activity-preview', { params: { user_id } })).data,
  saveSection: async (section: string, version: string, config: QQBotConfig) => (await apiClient.put<QQBotConfig>(`/admin/qqbot/config/${section}`, { version, config })).data,
  configHistory: async () => (await apiClient.get<QQConfigChange[]>('/admin/qqbot/config-history')).data,
  overview: async () => (await apiClient.get<QQOverview>('/admin/qqbot/overview')).data,
  jobs: async (params: Record<string, string | number>) => (await apiClient.get<QQJobPage>('/admin/qqbot/jobs', { params })).data,
  diagnose: async (group_id: string, member_id: string) => (await apiClient.get<{ checks: QQDiagnosticCheck[]; jobs: QQBotRuntime['jobs'] }>('/admin/qqbot/diagnosis', { params: { group_id, member_id } })).data,
  commands: async () => (await apiClient.get<QQCommandInfo[]>('/admin/qqbot/commands')).data,
  rankingConfig: async () => versionedGet<QQRankingConfig>('/admin/qqbot/rankings'),
  saveRankings: async (config: QQRankingConfig) => versionedPut('/admin/qqbot/rankings', config),
  rewardCodes: async (search: string, status: string, page: number) => (await apiClient.get<QQRewardCodesPage>('/admin/qqbot/reward-codes', { params: { search, status, page } })).data,
  updateRewardCode: async (id: number, action: 'disable' | 'fulfill', note = '') => (await apiClient.patch(`/admin/qqbot/reward-codes/${id}`, { action, note })).data,
  activityRecords: async (kind: QQActivityKind, search: string, page: number) => (await apiClient.get<QQActivityRecordsPage>(`/admin/qqbot/records/${kind}`, { params: { search, page, page_size: 20 } })).data,
  inviteConfig: async () => versionedGet<QQInviteConfig>('/admin/qqbot/invite'),
  saveInvite: async (config: QQInviteConfig) => versionedPut('/admin/qqbot/invite', config),
  checkinConfig: async () => versionedGet<QQCheckinConfig>('/admin/qqbot/checkin'),
  saveCheckin: async (config: QQCheckinConfig) => versionedPut('/admin/qqbot/checkin', config),
  transferConfig: async () => versionedGet<QQTransferConfig>('/admin/qqbot/transfer'),
  saveTransfer: async (config: QQTransferConfig) => versionedPut('/admin/qqbot/transfer', config),
  lotteryConfig: async () => versionedGet<QQLotteryConfig>('/admin/qqbot/lottery'),
  saveLottery: async (config: QQLotteryConfig) => versionedPut('/admin/qqbot/lottery', config),
  lotteryState: async (userID: number) => (await apiClient.get<QQLotteryState>(`/admin/qqbot/lottery/users/${userID}`)).data,
  lotteryDraws: async (search: string, page: number) => (await apiClient.get<QQLotteryDrawsPage>('/admin/qqbot/lottery/draws', { params: { search, page } })).data,
  config: async () => versionedGet<QQBotConfig>('/admin/qqbot/config'),
  save: async (config: QQBotConfig) => versionedPut('/admin/qqbot/config', config),
  runtime: async () => (await apiClient.get<QQBotRuntime>('/admin/qqbot/runtime')).data,
  deleteDiscoveredGroup: async (groupID: string) => (await apiClient.delete('/admin/qqbot/groups', { data: { group_id: groupID } })).data,
  bindings: async (search: string, page: number) => (await apiClient.get<QQAdminBindingsPage>('/admin/qqbot/bindings', { params: { search, page, page_size: 20 } })).data,
  unbind: async (binding: QQAdminBinding) => (await apiClient.delete(`/admin/qqbot/bindings/${binding.user_id}`, { data: { app_id: binding.app_id, member_id: binding.member_id, created_at: binding.created_at } })).data,
  probe: async (kind: 'qq' | 'chat' | 'image' | 'vision' | 'tools' | 'image_edit') => (await apiClient.post<{message: string}>(`/admin/qqbot/test/${kind}`, {}, { timeout: 230000 })).data,
  binding: async () => (await apiClient.get<QQBindingState>('/user/qqbot/binding')).data,
  createCode: async () => (await apiClient.post<QQBindingRequest>('/user/qqbot/binding-code')).data,
  confirm: async (member_id: string) => (await apiClient.post('/user/qqbot/binding-confirm', { member_id })).data,
  previewEmail: async (token: string) => (await apiClient.post<QQEmailBindingPreview>('/qqbot/email-binding/preview', { token })).data,
  confirmEmail: async (token: string, member_id: string) => (await apiClient.post('/qqbot/email-binding/confirm', { token, member_id })).data,
  previewTransfer: async (token: string) => (await apiClient.post<QQTransferPreview>('/qqbot/transfer/preview', { token })).data,
  confirmTransfer: async (token: string) => (await apiClient.post('/qqbot/transfer/confirm', { token })).data
}

export interface QQActivityStatsFilter { date?: string; search?: string; filter?: string; page?: number; page_size?: number }
export interface QQActivityStatsUser extends QQLotteryState { email: string; status: string; deleted: boolean; members: string[]; checked_in: boolean; checkin_amount: number; day_draws: number; day_draw_amount: number }
export interface QQActivityStatsPage {
 date: string; refreshed_at: string; items: QQActivityStatsUser[]; total: number; page: number; page_size: number
 summary: { checkin_users: number; chance_users: number; remaining_chances: number; draw_users: number; draw_count: number; checkin_amount: number; draw_amount: number }
}
export interface QQCodeCampaign {
 reward_mode?: 'fixed' | 'probability'; prizes?: QQCampaignPrize[]; compensation?: QQCampaignPrize | null
 compensation_required?: boolean; token_tiers?: QQCampaignTokenTier[]
 id: string; name: string; type: 'balance' | 'lottery_chances' | 'subscription' | 'concurrency'; value: number
 subscription_group_id: number | null; validity_days: number; enabled: boolean; groups: string[]; claim_mode: 'once' | 'daily'
 stock_limit: number; code_valid_hours: number; starts_at: string | null; ends_at: string | null; version: number
 claimed: number; sent: number; redeemed: number
}
export interface QQCampaignPrize {
 id: string; name: string; type: QQCodeCampaign['type']; value: number
 subscription_group_id: number | null; validity_days: number; probability_bps: number; stock_limit: number; allocated: number
}
export interface QQCampaignTokenTier { tokens: number; bonus_bps: number }
export interface QQCodeClaim {
 reward_mode?: 'fixed' | 'probability'
 outcome?: 'prize' | 'compensation' | 'none'; prize_name?: string; usage_tokens?: number; probability_bps?: number; bonus_bps?: number
 id: string; campaign_id: string; campaign_name: string; user_id: number; email: string; member_id: string; group_id: string
 code_id: number; code_hint: string; type: string; value: number; validity_days: number; status: string; delivery_status: string
 attempts: number; created_at: string; expires_at: string | null; used_at: string | null; sent_at: string | null
}
export interface QQCodeClaimsFilter { campaign_id?: string; search?: string; page?: number; page_size?: number }
export interface QQCodeClaimsPage { items: QQCodeClaim[]; total: number; page: number; page_size: number }
