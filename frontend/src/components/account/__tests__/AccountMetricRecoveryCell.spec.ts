import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import AccountMetricRecoveryCell from '../AccountMetricRecoveryCell.vue'
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
describe('AccountMetricRecoveryCell', () => {
  it('keeps hourly metrics separate from the timeline and opens the selected request only', async () => {
    const latest = {
      created_at: '2026-11-08T10:00:00Z', model: 'example-model', request_id: 'failed-request',
      status_code: 429, duration_ms: 178, first_token_ms: null, input_tokens: null,
      output_tokens: null, phase: 'upstream', error_type: 'rate_limit'
    }
    const status = {
      monitor: { account_id: 7, config: { enabled: true }, revision: 1, paused: false, pause_generation: 0, reason: '', trial_requests: 0 },
      metrics_available: true,
      metrics: {
        account_id: 7, window_start: '2026-11-08T09:00:00Z', window_end: latest.created_at,
        success_rate: 0.93, success_samples: 93, error_samples: 7, cache_rate: 0.85, cache_samples: 91,
        average_ttft_ms: 112, ttft_samples: 90, average_duration_ms: 2036, duration_samples: 93
      },
      recent_requests: [latest, { ...latest, created_at: '2026-11-08T08:00:00Z', request_id: 'earlier', status_code: 200 }]
    }
    const wrapper = mount(AccountMetricRecoveryCell, {
      props: { status },
      global: { stubs: { BaseDialog: { template: '<section role="dialog"><slot /></section>' } } }
    })
    for (const value of ['93.0%', '85.0%', '112 ms', '2036 ms', 'metricRecovery.active']) {
      expect(wrapper.text()).toContain(value)
    }
    const bars = wrapper.findAll('[aria-haspopup="dialog"]')
    expect(bars[0].get('span').classes()).toContain('bg-emerald-500')
    expect(bars[1].get('span').classes()).toContain('bg-rose-500')
    await bars[1].trigger('click')
    expect(wrapper.emitted('configure')).toBeUndefined()
    await wrapper.setProps({ status: { ...status, recent_requests: [] } })
    const detail = wrapper.get('[role="dialog"]').text()
    for (const value of ['HTTP 429', 'failed-request', 'upstream', 'rate_limit', 'example-model']) {
      expect(detail).toContain(value)
    }
    expect(detail).not.toContain('earlier')
    wrapper.unmount()
  })

  it('keeps the configuration entry available with no requests or unavailable monitoring', async () => {
    const wrapper = mount(AccountMetricRecoveryCell, { props: { status: { monitor: { account_id: 7, config: { enabled: true }, revision: 1, paused: true, pause_generation: 1, reason: 'test', trial_requests: 2, trial_started_at: '2026-11-08T00:00:00Z' }, metrics_available: false } } })
    expect(wrapper.text()).toContain('admin.accounts.metricRecovery.trial')
    expect(wrapper.text()).toContain('admin.accounts.metricRecovery.unavailable')
    await wrapper.get('button').trigger('click'); expect(wrapper.emitted('configure')).toHaveLength(1)
  })

  it('keeps metrics visible during refresh and marks retained data after failure', async () => {
    const wrapper = mount(AccountMetricRecoveryCell, { props: { status: { monitor: { account_id: 7, config: { enabled: false }, revision: 1, paused: false, pause_generation: 0, reason: '', trial_requests: 0 }, metrics_available: true }, loading: true } })
    expect(wrapper.text()).toContain('admin.accounts.metricRecovery.successShort')
    expect(wrapper.text()).not.toContain('common.loading')
    await wrapper.setProps({ loading: false, error: true })
    expect(wrapper.text()).toContain('admin.accounts.metricRecovery.successShort')
    expect(wrapper.text()).toContain('admin.accounts.metricRecovery.loadFailed')
    expect(wrapper.text()).not.toContain('admin.accounts.metricRecovery.lastHour')
    wrapper.unmount()
  })
})
