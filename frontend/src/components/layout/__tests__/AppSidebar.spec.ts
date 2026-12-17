import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

import { enableAutoUnmount, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { nextTick } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeAll, describe, expect, it } from 'vitest'
import { i18n, loadLocaleMessages } from '@/i18n'
import { useAdminSettingsStore, useAppStore, useAuthStore } from '@/stores'
import AppSidebar from '../AppSidebar.vue'

const componentPath = resolve(dirname(fileURLToPath(import.meta.url)), '../AppSidebar.vue')
const componentSource = readFileSync(componentPath, 'utf8')
const stylePath = resolve(dirname(fileURLToPath(import.meta.url)), '../../../style.css')
const styleSource = readFileSync(stylePath, 'utf8')

describe('AppSidebar custom SVG styles', () => {
  it('does not override uploaded SVG fill or stroke colors', () => {
    expect(componentSource).toContain('.sidebar-svg-icon {')
    expect(componentSource).toContain('color: currentColor;')
    expect(componentSource).toContain('display: block;')
    expect(componentSource).not.toContain('stroke: currentColor;')
    expect(componentSource).not.toContain('fill: none;')
  })
})

describe('AppSidebar scroll position persistence', () => {
  it('binds a template ref to the sidebar nav element', () => {
    expect(componentSource).toContain('ref="sidebarNavRef"')
    expect(componentSource).toContain('sidebar-nav')
  })

  it('declares sidebarNavRef in script setup', () => {
    expect(componentSource).toContain("const sidebarNavRef = ref<HTMLElement | null>(null)")
  })

  it('saves scroll position on beforeUnmount', () => {
    expect(componentSource).toContain('onBeforeUnmount')
    expect(componentSource).toContain('appStore.sidebarScrollTop')
    expect(componentSource).toContain('sidebarNavRef.value.scrollTop')
  })

  it('restores scroll position on mount', () => {
    expect(componentSource).toContain('onMounted')
    expect(componentSource).toContain('appStore.sidebarScrollTop')
    expect(componentSource).toContain('nextTick')
  })
})

enableAutoUnmount(afterEach)

async function renderSidebar(path: string, simple = false) {
  const pinia = createPinia()
  const auth = useAuthStore(pinia)
  auth.$patch({ user: { role: path.startsWith('/admin/') ? 'admin' : 'user' } })
  if (simple) Object.defineProperty(auth, 'isSimpleMode', { value: true })
  const admin = useAdminSettingsStore(pinia)
  admin.$patch({ loaded: true, paymentEnabled: true })
  const app = useAppStore(pinia)
  app.$patch({ cachedPublicSettings: { payment_enabled: true } })
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/:pathMatch(.*)*', component: { render: () => null } }]
  })
  await router.push(path)
  const wrapper = mount(AppSidebar, {
    global: { plugins: [pinia, router, i18n], stubs: { VersionBadge: true } }
  })
  return { nav: wrapper.get('.sidebar-nav'), app, admin }
}

describe('AppSidebar sections', () => {
  beforeAll(async () => {
    await loadLocaleMessages('zh')
    i18n.global.locale.value = 'zh'
  })

  it('shows user links directly beneath their headings and omits empty sections', async () => {
    const { nav, app } = await renderSidebar('/keys')
    expect(nav.findAll('h3').map(title => title.text())).toEqual([
      '接入服务', '用量分析', '费用中心', '活动福利', '个人中心'
    ])
    expect(nav.get('[aria-label="接入服务"] > a[href="/keys"]').classes()).toContain('sidebar-link-active')
    expect(nav.find('button').exists()).toBe(false)
    expect(nav.find('a[href="/settings/mcp"]').exists()).toBe(false)
    app.$patch({ cachedPublicSettings: { mcp_enabled: true, payment_enabled: false } })
    await nextTick()
    expect(nav.find('a[href="/settings/mcp"]').exists()).toBe(true)
    expect(nav.find('a[href="/orders"]').exists()).toBe(false)
    expect(nav.find('a[href="/invoices"]').exists()).toBe(true)
  })

  it('orders user shortcuts in More Services without duplicating built-in docs or exposing admin links', async () => {
    const { nav, app } = await renderSidebar('/keys')
    app.$patch({
      cachedPublicSettings: {
        custom_menu_items: [
          { id: 'docs', label: '文档', visibility: 'user', url: '/docs/', sort_order: 2, icon_svg: '<svg/>' },
          { id: 'admin', label: '内部', visibility: 'admin', url: '/internal', sort_order: 0, icon_svg: '<svg/>' },
          { id: 'help', label: '帮助', visibility: 'user', url: '/help', sort_order: 1, icon_svg: '<svg/>' }
        ]
      }
    })
    await nextTick()
    expect(nav.findAll('[aria-label="更多服务"] > a').map(link => link.text())).toEqual(['帮助', '文档'])
    expect(nav.find('a[href="/docs"], a[href="/custom/admin"]').exists()).toBe(false)
  })

  it('groups the seven frequent admin links first without duplicating them in other sections', async () => {
    const { nav, admin, app } = await renderSidebar('/admin/orders/dashboard')
    const paths = [
      '/admin/dashboard', '/admin/ops', '/admin/users', '/admin/accounts',
      '/admin/channels/monitor', '/admin/orders/dashboard', '/admin/usage'
    ]
    const first = nav.get('section:first-child[aria-label="工作台"]')
    expect(first.get('h3').text()).toBe('工作台')
    expect(first.findAll('a').map(link => link.attributes('href'))).toEqual(paths)
    for (const path of paths) expect(nav.findAll(`a[href="${path}"]`)).toHaveLength(1)
    expect(nav.findAll('.sidebar-link-active').map(link => link.text())).toEqual(['支付概览'])

    admin.$patch({ opsMonitoringEnabled: false, paymentEnabled: false })
    app.$patch({ cachedPublicSettings: { channel_monitor_enabled: false } })
    await nextTick()
    expect(first.findAll('a').map(link => link.text())).toEqual(['仪表盘', '用户管理', '账号管理', '使用记录'])
  })

  it('highlights only the selected activity page', async () => {
    const { nav } = await renderSidebar('/admin/activities/reports')
    expect(nav.findAll('.sidebar-link-active').map(link => link.attributes('href'))).toEqual(['/admin/activities/reports'])
  })

  it('shows all QQ links and highlights only the active finance entry', async () => {
    const { nav, admin } = await renderSidebar('/admin/orders/invoices')
    expect(nav.find('button').exists()).toBe(false)
    expect(nav.findAll('[aria-label="QQ 群机器人"] > a')).toHaveLength(5)
    expect(nav.findAll('[aria-label="活动管理"] > a').map(link => link.attributes('href'))).toEqual([
      '/admin/activities', '/admin/activities/records', '/admin/activities/reports'
    ])
    expect(nav.findAll('.sidebar-link-active').map(link => link.attributes('href'))).toEqual(['/admin/orders/invoices'])
    expect(nav.find('[aria-label="财务管理"] > a[href="/admin/orders"]').exists()).toBe(true)
    expect(nav.find('[aria-label="接入服务"] > a[href="/keys"]').exists()).toBe(true)
    admin.paymentEnabled = false
    await nextTick()
    expect(nav.find('a[href="/admin/orders"]').exists()).toBe(false)
    expect(nav.find('a[href="/admin/orders/coupons"]').exists()).toBe(false)
    expect(nav.find('a[href="/admin/orders/invoices"]').exists()).toBe(true)
  })

  it('keeps admin keys and gated MCP in System without duplicate personal links in simple mode', async () => {
    const { nav, app } = await renderSidebar('/admin/settings', true)
    expect(nav.findAll('section:first-child > a').map(link => link.text())).toEqual([
      '仪表盘', '运维监控', '账号管理', '使用记录'
    ])
    expect(nav.find('h2').exists()).toBe(false)
    expect(nav.find('a[href="/admin/orders"]').exists()).toBe(false)
    expect(nav.find('a[href="/admin/orders/invoices"]').exists()).toBe(true)
    expect(nav.find('[aria-label="系统管理"] > a[href="/keys"]').exists()).toBe(true)
    expect(nav.find('a[href="/settings/mcp"]').exists()).toBe(false)
    app.$patch({ cachedPublicSettings: { mcp_enabled: true } })
    await nextTick()
    expect(nav.findAll('[aria-label="系统管理"] > a[href="/settings/mcp"]')).toHaveLength(1)
  })

  it('hides the empty billing section when invoices are disabled in simple mode', async () => {
    const { nav, app } = await renderSidebar('/profile', true)
    expect(nav.find('[aria-label="费用中心"] > a[href="/invoices"]').exists()).toBe(true)
    app.$patch({ cachedPublicSettings: { user_invoice_enabled: false } })
    await nextTick()
    expect(nav.findAll('h3').map(title => title.text())).toEqual(['接入服务', '个人中心'])
  })

  it('keeps both audit pages together and gates them with risk control', async () => {
    const { nav, app } = await renderSidebar('/admin/usage')
    const audit = nav.get('[aria-label="日志与审计"]')
    const gated = 'a[href="/admin/risk-control"], a[href="/admin/prompt-audit"]'
    expect(nav.findAll(gated)).toHaveLength(0)
    app.$patch({ cachedPublicSettings: { risk_control_enabled: true } })
    await nextTick()
    expect(audit.findAll(gated)).toHaveLength(2)
  })
})

describe('AppSidebar header styles', () => {
  it('does not clip the version badge dropdown', () => {
    const sidebarHeaderBlockMatch = styleSource.match(/\.sidebar-header\s*\{[\s\S]*?\n {2}\}/)
    const sidebarBrandBlockMatch = componentSource.match(/\.sidebar-brand\s*\{[\s\S]*?\n\}/)

    expect(sidebarHeaderBlockMatch).not.toBeNull()
    expect(sidebarBrandBlockMatch).not.toBeNull()
    expect(sidebarHeaderBlockMatch?.[0]).not.toContain('@apply overflow-hidden;')
    expect(sidebarBrandBlockMatch?.[0]).not.toContain('overflow: hidden;')
  })
})

describe('AppSidebar default logo', () => {
  it('uses the published SVG asset when no custom logo is configured', () => {
    expect(componentSource).toContain("siteLogo || '/logo.svg'")
    expect(componentSource).not.toContain("siteLogo || '/logo.png'")
  })
})
describe('AppSidebar payment coupons navigation', () => {
  it('keeps the payment coupon management route in the admin order menu', () => {
    expect(componentSource).toContain("{ path: '/admin/orders/coupons', label: t('nav.paymentCoupons'), icon: TicketIcon }")
  })
})

describe('AppSidebar subscription feature flag', () => {
  it('gates the My Subscriptions entry behind the subscription public-settings flag', () => {
    expect(componentSource).toContain('const flagSubscription = makeSidebarFlag(FeatureFlags.subscription)')
    expect(componentSource).toMatch(/path: '\/subscriptions'[^\n]*featureFlag: flagSubscription/)
  })

  it('also hides the admin Subscription Management entry on recharge-only sites', () => {
    expect(componentSource).toMatch(/path: '\/admin\/subscriptions'[^\n]*featureFlag: flagSubscription/)
  })

  it('derives the purchase entry label from the site billing mode', () => {
    expect(componentSource).toContain("import { resolveSiteBillingMode } from '@/utils/siteBillingMode'")
    expect(componentSource).toMatch(/case 'recharge_only':\s*return t\('nav\.recharge'\)/)
    expect(componentSource).toMatch(/case 'subscription_only':\s*return t\('nav\.subscribe'\)/)
    expect(componentSource).toMatch(/path: '\/purchase'[^\n]*label: purchaseNavLabel\.value/)
  })
})

describe('AppSidebar MCP entry', () => {
  it('uses the MCP logo and shows the entry only when the deployment enables MCP', () => {
    expect(componentSource).toContain("render: () => h(Icon, { name: 'mcp' })")
    expect(componentSource).toContain('const flagMCP = makeSidebarFlag(FeatureFlags.mcp)')
    expect(componentSource).toMatch(/path: '\/settings\/mcp'[^\n]*icon: MCPIcon, featureFlag: flagMCP/)
    expect(componentSource).not.toMatch(/path: '\/settings\/mcp'[^\n]*PluginIcon/)
  })
})
