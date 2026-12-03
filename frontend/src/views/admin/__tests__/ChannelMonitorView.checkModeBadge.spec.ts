import { defineComponent } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import type { ChannelMonitor } from '@/api/admin/channelMonitor'
import ChannelMonitorView from '@/views/admin/ChannelMonitorView.vue'

// P2-7(d)：provider 徽章旁并列 check_mode 徽章，三种检测模式一眼可分
// （quota 系 = 账号配额数据源，probe = 纯探活）。

const { listMonitors, getMonitor, getAccount, getGroups, getProxies } = vi.hoisted(() => ({ listMonitors: vi.fn(), getMonitor: vi.fn(), getAccount: vi.fn(), getGroups: vi.fn(), getProxies: vi.fn() }))

vi.mock('@/utils/featureFlags', () => ({
  isChannelMonitorV1Mode: () => true,
  isChannelMonitorV2Mode: () => false,
  getChannelMonitorMode: () => 'v1' as const,
}))

vi.mock('@/features/channel-monitor-v2/MonitorSettingsPanel.vue', () => ({
  default: { name: 'MonitorSettingsPanel', template: '<div data-testid="v2-settings" />' },
}))
vi.mock('@/features/upstream-monitor/AdminV2MonitorPanel.vue', () => ({ default: { template: '<div data-testid="site-monitor" />' } }))
vi.mock('@/features/upstream-monitor/adminV2Source', () => ({ adminV2Source: {} }))
vi.mock('@/features/upstream-monitor/UpstreamProbeDashboard.vue', () => ({ default: { name:'UpstreamProbeDashboard', template: '<div data-testid="upstream-dashboard" />' } }))
vi.mock('@/features/upstream-monitor/managementApi', () => ({ getDisplayOrder: async () => ({ monitor_ids: [35,32], group_ids: [] }), inDisplayOrder: (items: ChannelMonitor[], ids: number[]) => [...items].sort((a,b) => (ids.indexOf(a.id)<0 ? 999 : ids.indexOf(a.id)) - (ids.indexOf(b.id)<0 ? 999 : ids.indexOf(b.id))) }))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: { getById: getAccount },
    groups: { getAllIncludingInactive: getGroups },
    proxies: { getAll: getProxies },
    channelMonitor: {
      get: getMonitor,
      list: listMonitors,
      duplicate: vi.fn(),
      update: vi.fn(),
      runNow: vi.fn(),
      del: vi.fn(),
    },
  },
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }),
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key }),
  }
})

const AppLayoutStub = defineComponent({
  template: '<main><slot /></main>',
})

const TablePageLayoutStub = defineComponent({
  template: '<section><slot name="filters" /><slot name="table" /><slot name="pagination" /></section>',
})

// 渲染 cell-provider slot，徽章断言基于它。
const DataTableStub = defineComponent({
  props: {
    data: { type: Array, default: () => [] },
    columns: { type: Array, default: () => [] },
    loading: { type: Boolean, default: false },
  },
  template: '<div><div v-for="row in data" :key="row.id" class="provider-cell"><slot name="cell-provider" :row="row" /></div></div>',
})

function makeMonitor(overrides: Partial<ChannelMonitor> = {}): ChannelMonitor {
  return {
    id: 42,
    name: 'primary',
    provider: 'openai',
    api_mode: 'chat_completions',
    endpoint: 'https://api.example.com',
    api_key_masked: 'sk-t***',
    primary_model: 'gpt-4o-mini',
    extra_models: [],
    group_name: '',
    enabled: true,
    interval_seconds: 60,
    jitter_seconds: 0,
    last_checked_at: null,
    created_by: 1,
    created_at: '2026-07-16T00:00:00Z',
    updated_at: '2026-07-16T00:00:00Z',
    primary_status: '',
    primary_latency_ms: null,
    availability_7d: 0,
    extra_models_status: [],
    template_id: null,
    extra_headers: {},
    body_override_mode: 'off',
    body_override: null,
    check_mode: 'probe',
    account_id: null,
    ...overrides,
  }
}

function mountView(liveOnly = false) {
  const wrapper = mount(ChannelMonitorView, {
    attachTo: document.body,
    props: { liveOnly },
    global: {
      stubs: {
        AppLayout: AppLayoutStub,
        TablePageLayout: TablePageLayoutStub,
        DataTable: DataTableStub,
        MonitorFiltersBar: true,
        Pagination: true,
        ConfirmDialog: true,
        EmptyState: true,
        HelpTooltip: true,
        Toggle: true,
        MonitorFormDialog: true,
        MonitorTemplateManagerDialog: true,
        MonitorRunResultDialog: true,
        MonitorPrimaryModelCell: true,
        MonitorManagementDialog: true,
      },
    },
  })
  if (!liveOnly) void wrapper.get('[role="tab"]:last-child').trigger('click')
  return wrapper
}

describe('ChannelMonitorView check-mode badge', () => {
  beforeEach(() => {
    localStorage.clear()
    listMonitors.mockReset()
    getMonitor.mockReset();getAccount.mockReset();getGroups.mockReset().mockResolvedValue([]);getProxies.mockReset().mockResolvedValue([])
  })
  it('loads an exact monitor from the dashboard and confirms formal editing before account reads', async () => {
    const row=makeMonitor({id:32,admin_only:true,use_local_account:true,account_id:909})
    listMonitors.mockResolvedValue({items:[row],total:1});getMonitor.mockResolvedValue(row)
    const wrapper=mountView(true);await wrapper.findAll('[role="tab"]')[1].trigger('click');await flushPromises()
    const dashboard=wrapper.findComponent({name:'UpstreamProbeDashboard'})
    dashboard.vm.$emit('edit-monitor',32);await flushPromises()
    expect(getMonitor).toHaveBeenCalledWith(32)
    expect(wrapper.findComponent({name:'MonitorFormDialog'}).props('monitor')).toMatchObject({id:32,account_id:909})
    dashboard.vm.$emit('edit-account',32);await flushPromises()
    const confirm=wrapper.findAllComponents({name:'ConfirmDialog'}).find(c=>c.props('title')==='修改正式账号')!
    expect(confirm.props('show')).toBe(true);expect(confirm.props('message')).toContain('所有使用它的分组')
    expect(getAccount).not.toHaveBeenCalled()
    confirm.vm.$emit('cancel');await flushPromises();expect(confirm.props('show')).toBe(false)
    expect(getAccount).not.toHaveBeenCalled();wrapper.unmount()
  })

  it('separates local groups from upstream accounts on the traffic page', async () => {
    listMonitors.mockResolvedValue({items:[makeMonitor({id:32,admin_only:true}),makeMonitor({id:35,admin_only:true})],total:2})
    const wrapper = mountView(true); await flushPromises()
    expect(wrapper.find('[data-testid="site-monitor"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="add-upstream"]').exists()).toBe(false)
    expect(listMonitors).not.toHaveBeenCalled()
    const tabs = wrapper.findAll('[role="tab"]')
    await tabs[1].trigger('click'); await flushPromises()
    expect(wrapper.get('[data-testid="site-monitor"]').isVisible()).toBe(false)
    expect(wrapper.find('[data-testid="add-upstream"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="upstream-dashboard"]').exists()).toBe(true)
    await wrapper.get('button[aria-expanded="false"]').trigger('click'); await flushPromises()
    expect(wrapper.findComponent(DataTableStub).props('data').map((m:ChannelMonitor)=>m.id)).toEqual([35,32])
    expect(wrapper.findComponent({name:'MonitorManagementDialog'}).props('scope')).toBe('accounts')
    await wrapper.findAll('[role="tab"]')[0].trigger('click'); await flushPromises()
    expect(wrapper.get('[data-testid="site-monitor"]').isVisible()).toBe(true)
    expect(wrapper.get('[data-testid="upstream-dashboard"]').isVisible()).toBe(false)
    expect(wrapper.findComponent({name:'MonitorManagementDialog'}).props('scope')).toBe('groups')
    wrapper.unmount()
  })

  it('keeps newly added upstream accounts visible on the traffic page', async () => {
    listMonitors.mockResolvedValue({items:[makeMonitor({id:32,admin_only:true})],total:1})
    const wrapper = mountView(true); await flushPromises()
    await wrapper.findAll('[role="tab"]')[1].trigger('click'); await flushPromises()
    await wrapper.get('button[aria-expanded="false"]').trigger('click'); await flushPromises()
    await wrapper.get('[data-testid="add-upstream"]').trigger('click')
    const form = wrapper.findComponent({name:'MonitorFormDialog'})
    expect(form.props('adminOnly')).toBe(true)
    form.vm.$emit('saved'); await flushPromises()
    expect(wrapper.findAll('[role="tab"]')[1].attributes('aria-selected')).toBe('true')
    expect(wrapper.findComponent(DataTableStub).props('data')).toHaveLength(1)
    wrapper.unmount()
  })

  it('opens a private upstream form from the header and shows probes after saving', async () => {
    listMonitors.mockResolvedValue({ items: [], total: 0 })
    const wrapper = mountView()
    await flushPromises()
    await wrapper.findAll('[role="tab"]')[0].trigger('click')
    await wrapper.get('[data-testid="add-upstream"]').trigger('click')
    const form = wrapper.findComponent({ name: 'MonitorFormDialog' })
    expect(form.props('show')).toBe(true)
    expect(form.props('adminOnly')).toBe(true)
    expect(form.props('monitor')).toBeNull()
    form.vm.$emit('saved')
    await flushPromises()
    expect(wrapper.get('[role="tab"]:last-child').attributes('aria-selected')).toBe('true')
    wrapper.unmount()
  })

  it.each([
    ['quota', 'monitorCommon.checkMode.quota'],
    ['quota_probe', 'monitorCommon.checkMode.quota_probe'],
    ['probe', 'monitorCommon.checkMode.probe'],
  ] as const)('renders the %s badge next to the provider badge', async (mode, label) => {
    listMonitors.mockResolvedValue({
      items: [makeMonitor({ check_mode: mode })],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    const wrapper = mountView()
    await flushPromises()

    const cell = wrapper.get('.provider-cell')
    expect(cell.text()).toContain(label)
    // provider 徽章仍在（不因并列展示被顶掉）。
    expect(cell.text()).toContain('monitorCommon.providers.openai')

    const badges = cell.findAll('span')
    const modeBadge = badges.find(el => el.text() === label)
    expect(modeBadge).toBeDefined()
    // quota 系=蓝、probe=中性灰的配色区分。
    const cls = modeBadge!.attributes('class')
    if (mode === 'probe') {
      expect(cls).toContain('bg-gray-100')
      expect(cls).not.toContain('bg-blue-100')
    } else {
      expect(cls).toContain('bg-blue-100')
      expect(cls).not.toContain('bg-gray-100')
    }
    wrapper.unmount()
  })
})
