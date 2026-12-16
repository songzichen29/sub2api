import type { Account, AccountType } from '@/types'

/** 支持账号配额（总/日/周上限、quota_used 累加、超限停调度）的账号类型，与后端 AccountTypeSupportsQuota 一致。 */
export function supportsAccountQuota(type?: AccountType | null): boolean {
  return type === 'apikey' || type === 'bedrock' || type === 'service_account'
}

export function isAccountQuotaExceeded(account: Account): boolean {
  const exceeded = (used?: number | null, limit?: number | null) =>
    typeof limit === 'number' && limit > 0 && typeof used === 'number' && used >= limit
  return exceeded(account.quota_used, account.quota_limit) ||
    exceeded(account.quota_daily_used, account.quota_daily_limit) ||
    exceeded(account.quota_weekly_used, account.quota_weekly_limit)
}
