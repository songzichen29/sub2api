import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import AccountsView from '../AccountsView.vue'

const {
  listAccounts,
  listWithEtag,
  getBatchTodayStats,
  getAllProxies,
  getAllGroups,
  listTags
} = vi.hoisted(() => ({
  listAccounts: vi.fn(),
  listWithEtag: vi.fn(),
  getBatchTodayStats: vi.fn(),
  getAllProxies: vi.fn(),
  getAllGroups: vi.fn(),
  listTags: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: {
      list: listAccounts,
      listWithEtag,
      getBatchTodayStats,
      listTags,
      getUpstreamBillingProbeSettings: vi.fn().mockResolvedValue({ enabled: true, interval_minutes: 30 }),
      delete: vi.fn(),
      batchClearError: vi.fn(),
      batchRefresh: vi.fn(),
      toggleSchedulable: vi.fn()
    },
    proxies: {
      getAllWithCount: getAllProxies
    },
    groups: {
      getAll: getAllGroups
    }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: vi.fn(),
    showSuccess: vi.fn(),
    showInfo: vi.fn()
  })
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    token: 'test-token'
  })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => key
    })
  }
})

// Render the per-column header slots so we can assert the usage-window header hint.
const DataTableStub = {
  props: ['columns', 'data'],
  template: `
    <div data-test="data-table">
      <template v-for="column in columns" :key="column.key">
        <div v-if="column.key === 'usage'" data-test="usage-header">
          <slot :name="'header-' + column.key" :column="column" />
        </div>
        <div v-if="column.key === 'upstream_billing_rate'" data-test="upstream-billing-header">
          <slot :name="'header-' + column.key" :column="column" />
        </div>
      </template>
      <div v-for="row in data" :key="row.id" data-test="account-rate">
        <slot name="cell-rate_multiplier" :row="row" />
      </div>
    </div>
  `
}

// Expose the content passed to HelpTooltip without dealing with its <Teleport>.
const HelpTooltipStub = {
  props: ['content', 'widthClass'],
  template: '<span data-test="usage-windows-hint">{{ content }}</span>'
}

const ImportDataModalStub = {
  name: 'ImportDataModal',
  props: ['proxies', 'groups', 'availableTags'],
  template: '<div data-test="import-data-modal"></div>'
}

function mountView(renderDataTable = false) {
  return mount(AccountsView, {
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        TablePageLayout: {
          template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>'
        },
        DataTable: renderDataTable ? false : DataTableStub,
        HelpTooltip: HelpTooltipStub,
        Pagination: true,
        ConfirmDialog: true,
        AccountTableActions: { template: '<div><slot name="beforeCreate" /><slot name="after" /></div>' },
        AccountTableFilters: {
          name: 'AccountTableFilters',
          props: ['groups', 'availableTags'],
          template: '<div data-test="account-filters" :data-group-count="groups.length"></div>'
        },
        AccountBulkActionsBar: true,
        AccountActionMenu: true,
        ImportDataModal: ImportDataModalStub,
        ReAuthAccountModal: true,
        AccountTestModal: true,
        AccountStatsModal: true,
        ScheduledTestsPanel: true,
        SyncFromCrsModal: true,
        TempUnschedStatusModal: true,
        ErrorPassthroughRulesModal: true,
        TLSFingerprintProfilesModal: true,
        CreateAccountModal: true,
        EditAccountModal: true,
        BulkEditAccountModal: true,
        PlatformTypeBadge: true,
        AccountCapacityCell: true,
        AccountStatusIndicator: true,
        AccountTodayStatsCell: true,
        AccountGroupsCell: true,
        AccountUsageCell: true,
        Icon: true
      }
    }
  })
}

describe('admin AccountsView usage windows hint', () => {
  beforeEach(() => {
    localStorage.clear()

    listAccounts.mockReset()
    listWithEtag.mockReset()
    getBatchTodayStats.mockReset()
    getAllProxies.mockReset()
    getAllGroups.mockReset()
    listTags.mockReset()

    listAccounts.mockResolvedValue({
      items: [],
      total: 0,
      page: 1,
      page_size: 20,
      pages: 0
    })
    listWithEtag.mockResolvedValue({
      notModified: true,
      etag: null,
      data: null
    })
    getBatchTodayStats.mockResolvedValue({ stats: {} })
    getAllProxies.mockResolvedValue([])
    getAllGroups.mockResolvedValue([])
    listTags.mockResolvedValue([])
  })

  it('keeps groups available when loading proxies fails', async () => {
    getAllProxies.mockRejectedValue(new Error('proxy service unavailable'))
    getAllGroups.mockResolvedValue([{ id: 7, name: 'production' }])

    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.get('[data-test="account-filters"]').attributes('data-group-count')).toBe('1')
  })

  it('passes account helper data to the import template form', async () => {
    const proxies = [{ id: 3, name: 'proxy-3' }]
    const groups = [{ id: 7, name: 'production' }]
    const tags = ['priority']
    getAllProxies.mockResolvedValue(proxies)
    getAllGroups.mockResolvedValue(groups)
    listTags.mockResolvedValue(tags)

    const wrapper = mountView()
    await flushPromises()

    const importModal = wrapper.getComponent(ImportDataModalStub)
    expect(importModal.props('proxies')).toEqual(proxies)
    expect(importModal.props('groups')).toEqual(groups)
    expect(importModal.props('availableTags')).toEqual(tags)
  })

  it.each(['desktop', 'mobile'])('renders account tags in the real %s list and preserves them on reload', async (viewport) => {
    const matchMedia = window.matchMedia.bind(window)
    const mediaSpy = vi.spyOn(window, 'matchMedia').mockImplementation(query => ({
      ...matchMedia(query), matches: viewport === 'desktop'
    }))
    const account = {
      id: 501, name: 'tagged-account', platform: 'openai', type: 'apikey',
      status: 'active', schedulable: true, concurrency: 1, priority: 1,
      rate_multiplier: 1, group_ids: [], tags: ['vip', '生产'],
      created_at: '2026-11-07T00:00:00Z', updated_at: '2026-11-07T00:00:00Z'
    }
    listAccounts.mockResolvedValue({ items: [account], total: 1, page: 1, page_size: 20, pages: 1 })
    const wrapper = mountView(true)
    const tagCell = () => {
      if (viewport === 'mobile') return wrapper.get('[data-field="tags"]')
      const columnIndex = wrapper.findAll('thead th').findIndex(th => th.text() === 'admin.accounts.columns.tags')
      expect(columnIndex).toBeGreaterThan(-1)
      return wrapper.findAll('tbody tr')[0].findAll('td')[columnIndex]
    }
    try {
      await flushPromises()
      expect(listAccounts.mock.calls[0][2]).toMatchObject({ lite: '1' })
      expect(tagCell().text()).toContain('vip')
      expect(tagCell().text()).toContain('生产')

      wrapper.getComponent({ name: 'ImportDataModal' }).vm.$emit('imported')
      await flushPromises()
      expect(listAccounts).toHaveBeenCalledTimes(2)
      expect(tagCell().text()).toContain('vip')
      expect(tagCell().text()).toContain('生产')

      wrapper.getComponent({ name: 'EditAccountModal' }).vm.$emit('updated', { ...account, tags: ['updated'] })
      await flushPromises()
      expect(tagCell().text()).toContain('updated')
      expect(tagCell().text()).not.toContain('vip')

      listAccounts.mockResolvedValue({ items: [{ ...account, tags: [] }], total: 1, page: 1, page_size: 20, pages: 1 })
      wrapper.getComponent({ name: 'BulkEditAccountModal' }).vm.$emit('updated')
      await flushPromises()
      expect(tagCell().text()).not.toContain('updated')
      expect(tagCell().text()).toContain('-')
    } finally {
      wrapper.unmount()
      mediaSpy.mockRestore()
    }
  })

  it.each(['desktop', 'mobile'])('renders upstream history in the real %s list after reload', async (viewport) => {
    const matchMedia = window.matchMedia.bind(window)
    const mediaSpy = vi.spyOn(window, 'matchMedia').mockImplementation(query => ({
      ...matchMedia(query), matches: viewport === 'desktop'
    }))
    const account = {
      id: 502, name: 'rate-history-account', platform: 'openai', type: 'apikey',
      status: 'active', schedulable: true, concurrency: 1, priority: 1,
      rate_multiplier: 9, group_ids: [], tags: [],
      extra: { upstream_billing_probe: {
        status: 'ok',
        data: { billing_scope: 'token', resolved_rate_multiplier: 1.2, effective_rate_multiplier: 1.2, peak_rate_enabled: false },
        received_at: new Date().toISOString(), fresh_until: new Date(Date.now() + 3600000).toISOString(),
        rate_change: { previous_rate_multiplier: 0.8, current_rate_multiplier: 1.2, detected_at: new Date().toISOString() }
      } },
      created_at: '2026-11-07T00:00:00Z', updated_at: '2026-11-07T00:00:00Z'
    }
    listAccounts.mockResolvedValue({ items: [account], total: 1, page: 1, page_size: 20, pages: 1 })
    const wrapper = mountView(true)
    try {
      await flushPromises()
      expect(wrapper.get('[data-testid="upstream-billing-rate-change"]').text()).toContain('0.80x→1.20x↑')
      wrapper.getComponent({ name: 'ImportDataModal' }).vm.$emit('imported')
      await flushPromises()
      expect(wrapper.get('[data-testid="upstream-billing-rate-change"]').text()).toContain('0.80x→1.20x↑')
    } finally {
      wrapper.unmount()
      mediaSpy.mockRestore()
    }
  })

  it.each([
    ['CreateAccountModal', 'created'],
    ['EditAccountModal', 'updated'],
    ['BulkEditAccountModal', 'updated'],
    ['ImportDataModal', 'imported'],
    ['SyncFromCrsModal', 'synced']
  ])('refreshes shared tag candidates after %s emits %s', async (component, event) => {
    listTags.mockResolvedValueOnce(['old']).mockResolvedValue(['new', 'vip'])
    const wrapper = mountView()
    await flushPromises()
    expect(listTags).toHaveBeenCalledTimes(1)

    wrapper.getComponent({ name: component }).vm.$emit(event, { id: 1, tags: ['new'] })
    await flushPromises()
    expect(listTags).toHaveBeenCalledTimes(2)
    for (const name of ['AccountTableFilters', 'CreateAccountModal', 'EditAccountModal', 'BulkEditAccountModal', 'ImportDataModal']) {
      expect(wrapper.getComponent({ name }).props('availableTags')).toEqual(['new', 'vip'])
    }
    wrapper.unmount()
  })

  it('keeps the latest tag dictionary when older requests finish later', async () => {
    const wrapper = mountView()
    await flushPromises()
    let resolveOlder!: (tags: string[]) => void
    listTags.mockImplementationOnce(() => new Promise<string[]>((resolve) => { resolveOlder = resolve }))
    const editModal = wrapper.getComponent({ name: 'EditAccountModal' })
    editModal.vm.$emit('updated', { id: 1, tags: ['old'] })

    listTags.mockResolvedValueOnce(['new'])
    editModal.vm.$emit('updated', { id: 1, tags: ['new'] })
    await flushPromises()
    resolveOlder(['old'])
    await flushPromises()
    expect(wrapper.getComponent(ImportDataModalStub).props('availableTags')).toEqual(['new'])
    wrapper.unmount()
  })

  it('retains the last successful dictionary after a refresh failure', async () => {
    listTags.mockResolvedValueOnce(['vip']).mockRejectedValueOnce(new Error('unavailable'))
    const wrapper = mountView()
    await flushPromises()
    wrapper.getComponent({ name: 'EditAccountModal' }).vm.$emit('updated', { id: 1 })
    await flushPromises()
    expect(wrapper.getComponent(ImportDataModalStub).props('availableTags')).toEqual(['vip'])
    wrapper.unmount()
  })

  it('renders an explanatory tooltip next to the usage windows column header', async () => {
    const wrapper = mountView()
    await flushPromises()

    const header = wrapper.find('[data-test="usage-header"]')
    expect(header.exists()).toBe(true)
    // Column label is still shown alongside the help icon.
    expect(header.text()).toContain('admin.accounts.columns.usageWindows')

    const hint = wrapper.find('[data-test="usage-windows-hint"]')
    expect(hint.exists()).toBe(true)
    expect(hint.text()).toBe('admin.accounts.usageWindowsHint')
  })

  it('keeps Ollama Cloud in the single usage column and ignores legacy column preferences', async () => {
    localStorage.setItem('account-hidden-columns', JSON.stringify(['ollama_cloud_usage']))
    const wrapper = mountView()
    await flushPromises()

    const columns = wrapper.getComponent(DataTableStub).props('columns') as Array<{ key: string }>
    expect(columns.filter(column => column.key === 'usage')).toHaveLength(1)
    expect(columns.some(column => column.key === 'ollama_cloud_usage')).toBe(false)
  })

  it('renders the upstream billing trust warning next to the declared-rate column', async () => {
    const wrapper = mountView()
    await flushPromises()

    const header = wrapper.find('[data-test="upstream-billing-header"]')
    expect(header.exists()).toBe(true)
    expect(header.text()).toContain('admin.accounts.columns.upstreamBillingRate')
    expect(wrapper.findAll('[data-test="usage-windows-hint"]').some(node =>
      node.text() === 'admin.accounts.upstreamBilling.trustWarning'
    )).toBe(true)
    const columns = wrapper.getComponent(DataTableStub).props('columns') as Array<{ key: string; sortable: boolean }>
    expect(columns.find(column => column.key === 'upstream_billing_rate')?.sortable).toBe(true)
  })

  it('shows account multipliers with enough precision to match declared rates', async () => {
    listAccounts.mockResolvedValueOnce({
      items: [{
        id: 7,
        name: 'precision-account',
        platform: 'gemini',
        type: 'apikey',
        status: 'active',
        schedulable: true,
        rate_multiplier: 0.065,
        extra: {
          upstream_billing_probe_enabled: true,
          upstream_billing_rate_sync_enabled: true
        },
        created_at: '2026-07-13T00:00:00Z',
        updated_at: '2026-07-13T00:00:00Z'
      }],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1
    })

    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.get('[data-test="account-rate"]').text()).toBe('0.065x')
    const indicator = wrapper.get('[data-testid="account-rate-sync-indicator"]')
    expect(indicator.attributes('title')).toBe('admin.accounts.upstreamBilling.syncedRateTooltip')
  })
})
