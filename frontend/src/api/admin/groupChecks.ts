import { apiClient } from '../client'

export interface Probe {
  model: string
  idle_window_minutes: number
  min_requests: number
  duration_minutes: number
  interval_seconds: number
}
export interface QualityBudget {
  version: number
  budget_enabled: boolean
  visual_review: boolean
  dynamic_enabled: boolean
  daily_requests: number
  daily_tokens: number
  account_daily_requests: number
  account_daily_tokens: number
  judge_daily_requests: number
  judge_daily_tokens: number
  token_reservation: number
  healthy_rounds: number
  healthy_base_seconds: number
  healthy_max_seconds: number
}
export interface Check {
  bank?: string
  model: string
  interval_minutes: number
  cooldown_minutes: number
  recovery_passes: number
  auto_isolate: boolean
}
export interface Operations {
  usage: {
    account_id: number
    judge: boolean
    requests: number
    tokens: number
    unknown_requests: number
    estimated_usd: string
    unpriced_requests: number
  }[]
  budget: QualityBudget
  members: { id: number; name: string }[]
  routing: { enabled: boolean; tiers: number[][] }
  checks: (Check & { id: number; account_id: number; blocked: boolean; passes: number; next_run: string })[]
  probe: (Probe & { next_run: string }) | null
  history: {
    kind: string
    account_id: number
    model: string
    verdict: string
    detail: string
    answers: string
    tokens: number
    latency_ms: number
    created_at: string
  }[]
}

export function groupChecks(id: number) {
  const url = `/admin/groups/${id}/operations`
  return {
    load: async () => (await apiClient.get<Operations>(url)).data,
    budget: (config: QualityBudget) => apiClient.put(url + '/budget', config),
    routing: (enabled: boolean, tiers: number[][]) => apiClient.put(url + '/routing', { enabled, tiers }),
    probe: (config: Probe) => apiClient.put(url + '/probe', config),
    stop: () => apiClient.delete(url + '/probe'),
    add: (check: Check, ids: number[]) => apiClient.post(url + '/checks', { ...check, account_ids: ids }),
    release: (check: number) => apiClient.post(`${url}/checks/${check}/release`),
    remove: (check: number) => apiClient.delete(`${url}/checks/${check}`)
  }
}
