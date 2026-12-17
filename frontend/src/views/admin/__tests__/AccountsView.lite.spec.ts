import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DOMWrapper, flushPromises, mount } from '@vue/test-utils'
import { defineComponent } from 'vue'

import AccountsView from '../AccountsView.vue'
import AccountActionMenu from '@/components/admin/account/AccountActionMenu.vue'
import AccountMetricRecoveryCell from '@/components/account/AccountMetricRecoveryCell.vue'
import AccountMetricRecoveryPanel from '@/components/account/AccountMetricRecoveryPanel.vue'

const {
  listAccounts,
  listWithEtag,
  getById,
  getBatchTodayStats,
  getBatchMetricRecovery,
  getBatchUsage,
  getUpstreamBillingRatesWithEtag,
  probeUpstreamBilling,
  getUpstreamBillingProbeSettings,
  getAllProxies,
  getAllGroups,
  refreshCredentials,
  previewUpstreamGroup,
  updateAccount,
  showError,
  showWarning
} = vi.hoisted(() => ({
  listAccounts: vi.fn(),
  listWithEtag: vi.fn(),
  getById: vi.fn(),
  getBatchTodayStats: vi.fn(),
  getBatchMetricRecovery: vi.fn(),
  getBatchUsage: vi.fn(),
  getUpstreamBillingRatesWithEtag: vi.fn(),
  probeUpstreamBilling: vi.fn(),
  getUpstreamBillingProbeSettings: vi.fn(),
  getAllProxies: vi.fn(),
  getAllGroups: vi.fn(),
  refreshCredentials: vi.fn(),
  previewUpstreamGroup: vi.fn(),
  updateAccount: vi.fn(),
  showError: vi.fn(),
  showWarning: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: {
      list: listAccounts,
      getById,
      listWithEtag,
      getBatchTodayStats,
      getBatchMetricRecovery,
      listTags: vi.fn().mockResolvedValue([]),
      getBatchUsage,
      getUpstreamBillingRatesWithEtag,
      probeUpstreamBilling,
      getUpstreamBillingProbeSettings,
      delete: vi.fn(),
      batchClearError: vi.fn(),
      batchRefresh: vi.fn(),
      toggleSchedulable: vi.fn(),
      refreshCredentials,
      previewUpstreamGroup,
      update: updateAccount
    },
    proxies: { getAllWithCount: getAllProxies },
    groups: { getAll: getAllGroups }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showError, showWarning, showSuccess: vi.fn(), showInfo: vi.fn() })
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({ token: 'test-token', isSimpleMode: false })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return { ...actual, useI18n: () => ({ t: (key: string) => key }) }
})

const DataTableStub = defineComponent({
  props: { data: { type: Array, default: () => [] }, loading: Boolean },
  template: `
    <div>
      <template v-if="!loading"><div v-for="row in data" :key="row.id" :data-account-name="row.name">
        <slot name="cell-select" :row="row" />
        <div data-test="account-name"><slot name="cell-name" :row="row" :value="row.name" /></div>
        <slot name="cell-groups" :row="row" />
        <slot name="cell-last_used_at" :row="row" :value="row.last_used_at" />
        <slot name="cell-recent_requests" :row="row" />
        <slot name="cell-upstream_billing_rate" :row="row" />
        <div data-test="today-stats"><slot name="cell-today_stats" :row="row" /></div>
        <slot name="cell-usage" :row="row" />
        <slot name="cell-actions" :row="row" />
      </div></template>
    </div>
  `
})

const AccountGroupsCellStub = defineComponent({
  props: { groups: { type: Array, default: () => [] } },
  template: '<span data-test="account-groups">{{ groups.map(group => group.name).join(",") }}</span>'
})

const EditAccountModalStub = defineComponent({
  props: { show: Boolean, account: { type: Object, default: null }, proxies: Array },
  template: '<div data-test="edit-account">{{ show ? account?.name : "" }}</div>'
})

const AccountTestModalStub = defineComponent({
  props: { show: Boolean, account: { type: Object, default: null } },
  template: '<div data-test="test-account">{{ show ? account?.name : "" }}</div>'
})

const AccountStatsModalStub = defineComponent({
  props: { show: Boolean, account: { type: Object, default: null } },
  template: '<div data-test="stats-account">{{ show ? account?.name : "" }}</div>'
})

function mountView(stubActionMenu = true, realUsageCell = false) {
  return mount(AccountsView, {
    attachTo: document.body,
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        TablePageLayout: { template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>' },
        DataTable: DataTableStub,
        AccountTableActions: { template: `<div><button data-test="manual-refresh" @click="$emit('refresh')">refresh</button><button data-test="open-create" @click="$emit('create')">create</button><slot name="after" /></div>` },
        AccountTableFilters: true,
        AccountBulkActionsBar: true,
        Pagination: true,
        ConfirmDialog: true,
        AccountActionMenu: stubActionMenu,
        ImportDataModal: true,
        ReAuthAccountModal: true,
        AccountTestModal: AccountTestModalStub,
        AccountStatsModal: AccountStatsModalStub,
        ScheduledTestsPanel: true,
        SyncFromCrsModal: true,
        TempUnschedStatusModal: true,
        ErrorPassthroughRulesModal: true,
        TLSFingerprintProfilesModal: true,
        CreateAccountModal: true,
        EditAccountModal: EditAccountModalStub,
        AccountMetricRecoveryPanel: true,
        BulkEditAccountModal: true,
        PlatformTypeBadge: true,
        AccountCapacityCell: true,
        AccountStatusIndicator: true,
        AccountTodayStatsCell: true,
        AccountGroupsCell: AccountGroupsCellStub,
        AccountUsageCell: !realUsageCell,
        UpstreamBillingRateCell: true,
        HelpTooltip: true,
        Icon: true,
        Teleport: stubActionMenu
      }
    }
  })
}

const listRow = {
  id: 42,
  name: 'compact row',
  platform: 'openai',
  type: 'oauth',
  status: 'active',
  schedulable: true,
  concurrency: 2,
  priority: 1,
  group_ids: [7],
  extra: {},
  credentials: {}
}

const fullAccount = {
  ...listRow,
  groups: [{ id: 7, name: 'codex', platform: 'openai' }],
  account_groups: [{ account_id: 42, group_id: 7 }],
  credentials: { api_key: 'redacted' },
  extra: { detail_only: true }
}

describe('admin AccountsView lite account list', () => {
  beforeEach(() => {
    localStorage.clear()
    listAccounts.mockReset().mockResolvedValue({ items: [listRow], total: 1, page: 1, page_size: 20, pages: 1 })
    listWithEtag.mockReset().mockResolvedValue({ notModified: true, etag: 'compact-etag', data: null })
    getById.mockReset().mockResolvedValue(fullAccount)
    getBatchTodayStats.mockReset().mockResolvedValue({ stats: {} })
    getBatchMetricRecovery.mockReset().mockResolvedValue({ accounts: { '42': { monitor: { account_id: 42, config: { enabled: true }, paused: true, reason: 'test pause' }, metrics_available: true } } })
    getBatchUsage.mockReset().mockResolvedValue({ usage: { '42': { five_hour: { utilization: 21 }, seven_day: { utilization: 31 } } }, errors: {} })
    getUpstreamBillingProbeSettings.mockReset().mockResolvedValue({ enabled: true })
    getAllProxies.mockReset().mockResolvedValue([])
    getAllGroups.mockReset().mockResolvedValue([{ id: 7, name: 'codex', platform: 'openai' }])
    refreshCredentials.mockReset()
    showError.mockReset()
    showWarning.mockReset()
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it('loads proxies with account counts and passes them to create and edit modals', async () => {
    const proxies = [
      { id: 1, name: 'Unused proxy', account_count: 0 },
      { id: 2, name: 'Shared proxy', account_count: 7 }
    ]
    getAllProxies.mockResolvedValue(proxies)
    const wrapper = mountView()
    await flushPromises()

    expect(getAllProxies).toHaveBeenCalledTimes(1)
    expect(wrapper.findComponent({ name: 'CreateAccountModal' }).props('proxies')).toEqual(proxies)
    expect(wrapper.findComponent(EditAccountModalStub).props('proxies')).toEqual(proxies)
    wrapper.unmount()
  })

  it('reloads proxy account counts each time the create dialog opens and keeps them on failure', async () => {
    const initial = [{ id: 2, name: 'Shared proxy', account_count: 7 }]
    const refreshed = [{ id: 2, name: 'Shared proxy', account_count: 8 }]
    getAllProxies.mockResolvedValueOnce(initial).mockResolvedValueOnce(refreshed).mockRejectedValueOnce(new Error('offline'))
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const wrapper = mountView()
    await flushPromises()
    const createModal = () => wrapper.findComponent({ name: 'CreateAccountModal' })
    expect(createModal().props('proxies')).toEqual(initial)

    await wrapper.get('[data-test="open-create"]').trigger('click')
    await flushPromises()
    expect(getAllProxies).toHaveBeenCalledTimes(2)
    expect(createModal().props('proxies')).toEqual(refreshed)

    createModal().vm.$emit('close')
    await flushPromises()
    expect(getAllProxies).toHaveBeenCalledTimes(2)

    await wrapper.get('[data-test="open-create"]').trigger('click')
    await flushPromises()
    expect(getAllProxies).toHaveBeenCalledTimes(3)
    expect(createModal().props('proxies')).toEqual(refreshed)
    wrapper.unmount()
  })

  it('applies an older proxy response when a newer refresh fails, but never lets it overwrite a newer one', async () => {
    type ProxyList = Array<{ id: number; name: string; account_count: number }>
    const deferred = () => {
      let resolve!: (value: ProxyList) => void
      let reject!: (reason: Error) => void
      const promise = new Promise<ProxyList>((res, rej) => { resolve = res; reject = rej })
      return { promise, resolve, reject }
    }
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const createModal = (wrapper: ReturnType<typeof mountView>) => wrapper.findComponent({ name: 'CreateAccountModal' })

    // Mount request is slow; the dialog-open request fails first.
    const mountLoad = deferred()
    const openLoad = deferred()
    getAllProxies.mockReturnValueOnce(mountLoad.promise).mockReturnValueOnce(openLoad.promise)
    let wrapper = mountView()
    await flushPromises()
    await wrapper.get('[data-test="open-create"]').trigger('click')
    openLoad.reject(new Error('offline'))
    await flushPromises()
    mountLoad.resolve([{ id: 1, name: 'Shared proxy', account_count: 3 }])
    await flushPromises()
    expect(createModal(wrapper).props('proxies')).toEqual([{ id: 1, name: 'Shared proxy', account_count: 3 }])
    wrapper.unmount()

    // Mount request is slow; the dialog-open request succeeds first with newer counts.
    const slowMount = deferred()
    const fastOpen = deferred()
    getAllProxies.mockReset().mockReturnValueOnce(slowMount.promise).mockReturnValueOnce(fastOpen.promise)
    wrapper = mountView()
    await flushPromises()
    await wrapper.get('[data-test="open-create"]').trigger('click')
    fastOpen.resolve([{ id: 1, name: 'Shared proxy', account_count: 4 }])
    await flushPromises()
    slowMount.resolve([{ id: 1, name: 'Shared proxy', account_count: 3 }])
    await flushPromises()
    expect(createModal(wrapper).props('proxies')).toEqual([{ id: 1, name: 'Shared proxy', account_count: 4 }])
    wrapper.unmount()
  })

  it('refreshes proxy account counts after accounts are created while the dialog stays open', async () => {
    const before = [{ id: 2, name: 'Shared proxy', account_count: 7 }]
    const after = [{ id: 2, name: 'Shared proxy', account_count: 9 }]
    getAllProxies.mockResolvedValueOnce(before).mockResolvedValueOnce(before).mockResolvedValueOnce(after)
    const wrapper = mountView()
    await flushPromises()
    await wrapper.get('[data-test="open-create"]').trigger('click')
    await flushPromises()
    const createModal = wrapper.findComponent({ name: 'CreateAccountModal' })
    expect(createModal.props('proxies')).toEqual(before)

    createModal.vm.$emit('created')
    await flushPromises()
    expect(getAllProxies).toHaveBeenCalledTimes(3)
    expect(createModal.props('proxies')).toEqual(after)
    wrapper.unmount()
  })

  it('syncs the selected row without clearing notes missing from the upstream', async () => {
    const account = { ...listRow, type: 'apikey', notes: 'local notes' }
    listAccounts.mockResolvedValue({ items: [account], total: 1, page: 1, page_size: 20, pages: 1 })
    previewUpstreamGroup.mockResolvedValueOnce({}).mockResolvedValueOnce({ name: 'New group' })
    updateAccount.mockReset().mockResolvedValue({ ...account, name: 'New group' })
    const wrapper = mountView()
    await flushPromises()
    const sync = wrapper.get('button[aria-label="admin.accounts.upstreamBilling.saveGroup"]')
    await sync.trigger('click')
    await flushPromises()
    expect(updateAccount).not.toHaveBeenCalled()
    await sync.trigger('click')
    await flushPromises()
    expect(previewUpstreamGroup).toHaveBeenLastCalledWith({ account_id: account.id })
    expect(updateAccount).toHaveBeenCalledWith(account.id, { name: 'New group' })
    expect(wrapper.find('[data-account-name="New group"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it.each([
    ['anthropic', 'oauth'], ['anthropic', 'setup-token'], ['gemini', 'oauth']
  ])('updates %s %s usage on auto-refresh without force or unrelated probes', async (platform, type) => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    vi.spyOn(window, 'matchMedia').mockImplementation(() => ({
      matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn()
    }) as unknown as MediaQueryList)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    const account = { ...listRow, platform, type }
    listAccounts.mockResolvedValue({ items: [account], total: 1, page: 1, page_size: 20, pages: 1 })
    const wrapper = mountView(true, true)
    await flushPromises()
    await vi.advanceTimersByTimeAsync(1)
    await flushPromises()
    expect(getBatchUsage).toHaveBeenCalledTimes(1)
    expect(getBatchUsage).toHaveBeenCalledWith([42], false)

    const next = { ...account, extra: { session_window_utilization: 0.44, passive_usage_7d_utilization: 0.54 }, last_used_at: platform === 'gemini' ? '2026-11-16T10:00:00Z' : null }
    getBatchUsage.mockResolvedValue({ usage: { '42': { five_hour: { utilization: 44 }, seven_day: { utilization: 54 } } }, errors: {} })
    listWithEtag.mockResolvedValue({ notModified: false, etag: 'new', data: { items: [next], total: 1, pages: 1 } })
    await vi.advanceTimersByTimeAsync(6000)
    await flushPromises()
    expect(getBatchUsage).toHaveBeenCalledTimes(2)
    expect(getBatchUsage).toHaveBeenLastCalledWith([42], false)
    const cell = wrapper.findComponent({ name: 'AccountUsageCell' })
    expect(cell.props('account').last_used_at).toBe(next.last_used_at)
    expect(cell.props('batchedUsage').seven_day.utilization).toBe(54)
    cell.props('requestBatchedUsage')(cell.props('account'))
    await vi.advanceTimersByTimeAsync(1)
    expect(getBatchUsage).toHaveBeenCalledTimes(2)

    listWithEtag.mockResolvedValue({ notModified: false, etag: 'unrelated', data: { items: [{ ...next, updated_at: 'new', current_concurrency: 2, extra: { ...next.extra, unrelated: true } }], total: 1, pages: 1 } })
    await vi.advanceTimersByTimeAsync(6000)
    await flushPromises()
    expect(getBatchUsage).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('keeps lite=1 on the initial list request', async () => {
    const wrapper = mountView()
    await flushPromises()

    expect(listAccounts).toHaveBeenCalledWith(
      1,
      20,
      expect.objectContaining({ lite: '1' }),
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    )
    wrapper.unmount()
  })

  it('keeps the last usage on failure and retries only the stats batch, allowing a real zero', async () => {
    listAccounts.mockResolvedValue({ items: [{ ...listRow, type: 'apikey' }], total: 1, page: 1, page_size: 20, pages: 1 })
    getBatchTodayStats.mockResolvedValueOnce({ stats: { 42: { requests: 2, tokens: 10, cost: 1.25 } } })
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({ stats: { 42: { requests: 0, tokens: 0, cost: 0 } } })
    const wrapper = mountView(true, true)
    try {
      await flushPromises()
      const usage = wrapper.getComponent({ name: 'AccountUsageCell' })
      expect(usage.text()).toContain('A $1.25')
      await wrapper.get('[data-test="manual-refresh"]').trigger('click')
      await flushPromises()
      const status = usage.get('[data-testid="today-stats-error"]')
      expect(status.text()).toContain('admin.accounts.stats.refreshFailedAt')
      expect(status.text()).toContain('admin.accounts.stats.lastUpdatedAt')
      expect(usage.text()).toContain('A $1.25')
      listAccounts.mockClear()
      await status.get('button').trigger('click')
      await flushPromises()
      expect(getBatchTodayStats).toHaveBeenCalledTimes(3)
      expect(getBatchTodayStats).toHaveBeenLastCalledWith([42], expect.any(AbortSignal))
      expect(listAccounts).not.toHaveBeenCalled()
      expect(usage.find('[data-testid="today-stats-error"]').exists()).toBe(false)
      expect(usage.text()).toContain('A $0.00')
    } finally {
      wrapper.unmount()
    }
  })

  it('fetches stats when a rate update moves a new account onto the page', async () => {
    getBatchTodayStats.mockResolvedValueOnce({ stats: { 42: { requests: 2, tokens: 10, cost: 1.25 } } })
      .mockRejectedValueOnce(new Error('offline'))
    probeUpstreamBilling.mockResolvedValueOnce({ snapshot: { status: 'ok' } })
    getUpstreamBillingRatesWithEtag.mockResolvedValueOnce({
      notModified: false, data: { items: [{ account_id: 43 }], total: 1 }
    })
    const wrapper = mountView()
    try {
      await flushPromises()
      listAccounts.mockResolvedValueOnce({ items: [{ ...listRow, id: 43 }], total: 1, page: 1, page_size: 20, pages: 1 })
      wrapper.getComponent({ name: 'UpstreamBillingRateCell' }).vm.$emit('probe')
      await flushPromises()
      expect(getBatchTodayStats).toHaveBeenLastCalledWith([43], expect.any(AbortSignal))
      const status = wrapper.get('[data-test="today-stats"] [data-testid="today-stats-error"]')
      expect(status.text()).toContain('admin.accounts.stats.refreshFailedAt')
      expect(status.text()).not.toContain('admin.accounts.stats.lastUpdatedAt')
      expect(wrapper.findComponent({ name: 'AccountTodayStatsCell' }).exists()).toBe(false)
    } finally {
      wrapper.unmount()
    }
  })

  it('keeps existing rows mounted and busy while a manual list refresh is pending', async () => {
    const wrapper = mountView()
    await flushPromises()
    const row = wrapper.get('[data-account-name="compact row"]').element
    let finish: (value: unknown) => void = () => {}
    listAccounts.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    await wrapper.get('[data-test="manual-refresh"]').trigger('click')
    await flushPromises()
    expect(wrapper.getComponent(DataTableStub).props('loading')).toBe(false)
    expect(wrapper.get('[data-account-name="compact row"]').element).toBe(row)
    expect(wrapper.find('[aria-busy="true"]').attributes()).toHaveProperty('inert')
    finish({ items: [{ ...listRow, name: 'updated row' }], total: 1, page: 1, page_size: 20, pages: 1 })
    await flushPromises()
    expect(wrapper.get('[data-account-name="updated row"]').element).toBe(row)
    expect(wrapper.find('[aria-busy="true"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('still shows initial loading when no rows are available', async () => {
    let finish: (value: unknown) => void = () => {}
    listAccounts.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.getComponent(DataTableStub).props('loading')).toBe(true)
    finish({ items: [listRow], total: 1, page: 1, page_size: 20, pages: 1 })
    await flushPromises()
    wrapper.unmount()
  })

  it('maps group_ids through the group catalog for the table cell', async () => {
    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.get('[data-test="account-groups"]').text()).toBe('codex')
    wrapper.unmount()
  })

  it('keeps the multi-key count below the account name in the same cell', async () => {
    listAccounts.mockResolvedValue({ items: [{ ...listRow, type: 'apikey', api_key_count: 3 }], total: 1, page: 1, page_size: 20, pages: 1 })
    const wrapper = mountView()
    await flushPromises()
    const cell = wrapper.get('[data-test="account-name"]')
    expect(cell.findAll('span').map(span => span.text())).toEqual(['compact row', 'admin.accounts.apiKeyPool.summary'])
    expect(cell.get('.flex-col').exists()).toBe(true)
    wrapper.unmount()
  })

  it('opens metric configuration from the list and refreshes after changes', async () => {
    const wrapper = mountView()
    await flushPromises()
    expect(getBatchMetricRecovery).toHaveBeenCalledWith([42], expect.any(AbortSignal))
    const cell = wrapper.getComponent(AccountMetricRecoveryCell)
    expect(cell.text()).toContain('admin.accounts.metricRecovery.paused')
    await cell.get('button').trigger('click'); await flushPromises()
    const panel = wrapper.getComponent(AccountMetricRecoveryPanel)
    expect(panel.props('accountId')).toBe(42)
    getBatchMetricRecovery.mockClear()
    panel.vm.$emit('updated', 42); await flushPromises()
    expect(getBatchMetricRecovery).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('keeps the action menu open during internal scrolling but closes it on table scrolling', async () => {
    const wrapper = mountView(false)
    await flushPromises()

    const trigger = wrapper.findAll('button').find(button => button.text() === 'common.more')!
    await trigger.trigger('click')
    const menu = new DOMWrapper(document.body.querySelector('.action-menu-content')!)
    menu.element.dispatchEvent(new Event('scroll'))
    await flushPromises()
    expect(wrapper.findComponent(AccountActionMenu).props('show')).toBe(true)

    menu.get('button').element.dispatchEvent(new Event('scroll'))
    await flushPromises()
    expect(wrapper.findComponent(AccountActionMenu).props('show')).toBe(true)

    wrapper.getComponent(DataTableStub).element.dispatchEvent(new Event('scroll'))
    await flushPromises()
    expect(wrapper.findComponent(AccountActionMenu).props('show')).toBe(false)
    wrapper.unmount()
  })

  it('keeps lite=1 on automatic ETag refreshes', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    const wrapper = mountView()
    await flushPromises()

    await vi.advanceTimersByTimeAsync(6000)
    await flushPromises()

    expect(listWithEtag).toHaveBeenCalledWith(
      1,
      20,
      expect.objectContaining({ lite: '1' }),
      expect.objectContaining({ etag: null })
    )
    wrapper.unmount()
  })

  it('updates runtime fields without reordering or replacing the visible rows', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    const second = { ...listRow, id: 43, name: 'second row' }
    listAccounts.mockResolvedValue({ items: [listRow, second], total: 2, pages: 1 })
    const updated = { ...listRow, last_used_at: '2026-11-11T08:00:00Z', current_concurrency: 1, status: 'error' }
    listWithEtag.mockResolvedValue({ notModified: false, etag: 'new', data: { items: [second, updated], total: 2, pages: 1 } })
    const wrapper = mountView()
    await flushPromises()
    const firstElement = wrapper.get('[data-account-name="compact row"]').element

    await vi.advanceTimersByTimeAsync(6000)
    await flushPromises()

    expect(wrapper.findAll('[data-account-name]').map(row => row.attributes('data-account-name'))).toEqual(['compact row', 'second row'])
    expect(wrapper.get('[data-account-name="compact row"]').element).toBe(firstElement)
    expect(wrapper.getComponent(DataTableStub).props('data')[0]).toMatchObject(updated)
    expect(wrapper.getComponent(DataTableStub).props('loading')).toBe(false)
    expect(getBatchMetricRecovery).toHaveBeenCalledTimes(2)
    expect(listAccounts).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it.each([true, false])('refreshes metrics once even when visible account data is unchanged (304=%s)', async (notModified) => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    listWithEtag.mockResolvedValue({ notModified, etag: 'new', data: { items: [listRow], total: 1, pages: 1 } })
    const wrapper = mountView()
    await flushPromises()
    await vi.advanceTimersByTimeAsync(6000)
    await flushPromises()
    expect(getBatchMetricRecovery).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('defers page membership changes until manual synchronization', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    const second = { ...listRow, id: 43, name: 'second row' }
    listWithEtag.mockResolvedValue({ notModified: false, etag: 'new', data: { items: [second], total: 1, pages: 1 } })
    const wrapper = mountView()
    await flushPromises()
    await vi.advanceTimersByTimeAsync(6000)
    await flushPromises()
    expect(wrapper.get('[data-account-name]').attributes('data-account-name')).toBe('compact row')
    expect(wrapper.text()).toContain('admin.accounts.listPendingSyncHint')

    listAccounts.mockResolvedValue({ items: [second], total: 1, pages: 1 })
    const syncButton = wrapper.findAll('button').find(button => button.text() === 'admin.accounts.listPendingSyncAction')!
    await syncButton.trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-account-name]').attributes('data-account-name')).toBe('second row')
    expect(wrapper.text()).not.toContain('admin.accounts.listPendingSyncHint')
    wrapper.unmount()
  })

  it.each(['asc', 'desc'])('automatically follows last-used order and page membership (%s)', async (order) => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    localStorage.setItem('account-table-sort', JSON.stringify({ key: 'last_used_at', order }))
    const firstPage = Array.from({ length: 20 }, (_, index) => ({ ...listRow, id: index + 1, name: `account ${index + 1}` }))
    const recentlyUsed = { ...firstPage[1], last_used_at: '2026-11-22T10:00:00Z' }
    const reordered = [recentlyUsed, firstPage[0], ...firstPage.slice(2)]
    const entering = { ...listRow, id: 21, name: 'entering account' }
    const nextPage = [entering, ...reordered.slice(0, -1)]
    listAccounts.mockResolvedValue({ items: firstPage, total: 21, pages: 2 })
    listWithEtag
      .mockResolvedValueOnce({ notModified: false, etag: 'reordered', data: { items: reordered, total: 21, pages: 2 } })
      .mockResolvedValueOnce({ notModified: false, etag: 'entered', data: { items: nextPage, total: 22, pages: 2 } })
    const wrapper = mountView()
    await flushPromises()
    const selected = wrapper.get('[data-account-name="account 2"] input')
    await selected.setValue(true)

    await vi.advanceTimersByTimeAsync(6000)
    await flushPromises()
    expect(listWithEtag).toHaveBeenCalledWith(1, 20, expect.objectContaining({ sort_by: 'last_used_at', sort_order: order }), { etag: null })
    expect(wrapper.getComponent(DataTableStub).props('data')).toEqual(reordered)
    expect(wrapper.get('[data-account-name="account 2"] input').element).toBe(selected.element)
    expect((selected.element as HTMLInputElement).checked).toBe(true)
    expect(wrapper.text()).not.toContain('admin.accounts.listPendingSyncHint')

    await vi.advanceTimersByTimeAsync(6000)
    await flushPromises()
    expect(wrapper.getComponent(DataTableStub).props('data')).toEqual(nextPage)
    expect(wrapper.getComponent({ name: 'Pagination' }).props('total')).toBe(22)
    expect(wrapper.text()).not.toContain('admin.accounts.listPendingSyncHint')
    expect(listAccounts).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('loads the new last page when a last-used refresh removes the current page', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    localStorage.setItem('account-table-sort', JSON.stringify({ key: 'last_used_at', order: 'desc' }))
    listAccounts.mockResolvedValue({ items: [listRow], total: 21, pages: 2 })
    const wrapper = mountView()
    await flushPromises()
    wrapper.getComponent({ name: 'Pagination' }).vm.$emit('update:page', 2)
    await flushPromises()

    const remaining = { ...listRow, id: 1, name: 'remaining account' }
    listWithEtag.mockResolvedValue({ notModified: false, etag: 'empty-page', data: { items: [], total: 1, pages: 1 } })
    listAccounts.mockResolvedValue({ items: [remaining], total: 1, pages: 1 })
    await vi.advanceTimersByTimeAsync(6000)
    await flushPromises()
    expect(wrapper.getComponent({ name: 'Pagination' }).props('page')).toBe(1)
    expect(wrapper.getComponent(DataTableStub).props('data')).toEqual([remaining])
    expect(wrapper.text()).not.toContain('admin.accounts.listPendingSyncHint')
    wrapper.unmount()
  })

  it('ignores an automatic response started before a manual refresh', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    let finish!: (value: unknown) => void
    listWithEtag.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const wrapper = mountView()
    await flushPromises()
    await vi.advanceTimersByTimeAsync(6000)
    listAccounts.mockResolvedValue({ items: [{ ...listRow, name: 'manually refreshed', updated_at: 'new' }], total: 1, pages: 1 })
    await wrapper.get('[data-test="manual-refresh"]').trigger('click')
    await flushPromises()
    finish({ notModified: false, etag: 'stale', data: { items: [{ ...listRow, updated_at: 'old' }], total: 1, pages: 1 } })
    await flushPromises()
    expect(wrapper.get('[data-account-name]').attributes('data-account-name')).toBe('manually refreshed')
    wrapper.unmount()
  })

  it.each(['sort', 'page', 'pageSize'])('fully synchronizes on %s and rejects the previous automatic response', async (action) => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    localStorage.setItem('account-auto-refresh', JSON.stringify({ enabled: true, interval_seconds: 5 }))
    listAccounts.mockResolvedValueOnce({ items: [listRow], total: 30, pages: 2 })
    let finish!: (value: unknown) => void
    listWithEtag.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const wrapper = mountView()
    await flushPromises()
    await vi.advanceTimersByTimeAsync(6000)
    const second = { ...listRow, id: 43, name: 'new first row' }
    const refreshed = { ...listRow, updated_at: 'new' }
    listAccounts.mockResolvedValue({ items: [second, refreshed], total: 30, pages: 2 })
    if (action === 'sort') wrapper.getComponent(DataTableStub).vm.$emit('sort', 'last_used_at', 'desc')
    if (action === 'page') wrapper.getComponent({ name: 'Pagination' }).vm.$emit('update:page', 2)
    if (action === 'pageSize') wrapper.getComponent({ name: 'Pagination' }).vm.$emit('update:pageSize', 50)
    await flushPromises()
    finish({ notModified: false, etag: 'stale', data: { items: [{ ...listRow, name: 'stale row', updated_at: 'old' }], total: 1, pages: 1 } })
    await flushPromises()
    expect(wrapper.findAll('[data-account-name]').map(row => row.attributes('data-account-name'))).toEqual(['new first row', 'compact row'])
    expect(wrapper.text()).not.toContain('admin.accounts.listPendingSyncHint')
    expect(listAccounts).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('loads the full account by id before opening edit, test, and stats actions', async () => {
    const wrapper = mountView()
    await flushPromises()

    const editButton = wrapper.findAll('button').find(button => button.text().includes('common.edit'))
    expect(editButton).toBeTruthy()
    await editButton!.trigger('click')
    await flushPromises()
    expect(getById).toHaveBeenCalledWith(42)
    expect(wrapper.get('[data-test="edit-account"]').text()).toBe('compact row')

    const menu = wrapper.findComponent(AccountActionMenu)
    menu.vm.$emit('test', listRow)
    await flushPromises()
    expect(getById).toHaveBeenCalledTimes(2)
    expect(wrapper.get('[data-test="test-account"]').text()).toBe('compact row')

    menu.vm.$emit('stats', listRow)
    await flushPromises()
    expect(getById).toHaveBeenCalledTimes(3)
    expect(wrapper.get('[data-test="stats-account"]').text()).toBe('compact row')
    wrapper.unmount()
  })

  it('shows the warning and patches the account after a partial Antigravity refresh', async () => {
    refreshCredentials.mockResolvedValue({
      account: { ...fullAccount, name: 'refreshed account' },
      message: 'Token refreshed, but project_id is temporarily unavailable',
      warning: 'missing_project_id_temporary'
    })
    const wrapper = mountView(false)
    await flushPromises()

    wrapper.findComponent(AccountActionMenu).vm.$emit('refresh-token', listRow)
    await flushPromises()

    expect(refreshCredentials).toHaveBeenCalledWith(42)
    expect(wrapper.get('[data-account-name]').attributes('data-account-name')).toBe('refreshed account')
    expect(showWarning).toHaveBeenCalledWith('Token refreshed, but project_id is temporarily unavailable')
    wrapper.unmount()
  })

  it('shows an error and keeps the modal closed when detail loading fails', async () => {
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {})
    getById.mockRejectedValueOnce(new Error('detail failed'))
    const wrapper = mountView()
    await flushPromises()

    const editButton = wrapper.findAll('button').find(button => button.text().includes('common.edit'))
    await editButton!.trigger('click')
    await flushPromises()

    expect(showError).toHaveBeenCalledWith('detail failed')
    expect(wrapper.get('[data-test="edit-account"]').text()).toBe('')
    consoleError.mockRestore()
    wrapper.unmount()
  })
})
