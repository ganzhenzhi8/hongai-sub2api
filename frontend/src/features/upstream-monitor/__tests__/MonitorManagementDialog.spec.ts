import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import MonitorManagementDialog from '../MonitorManagementDialog.vue'

const mocks = vi.hoisted(() => ({ getConfig: vi.fn(), updateConfig: vi.fn(), groups: vi.fn(), list: vi.fn(), update: vi.fn() }))
vi.mock('@/api/channelMonitorV2', () => ({ getConfig: mocks.getConfig, updateConfig: mocks.updateConfig }))
vi.mock('@/api/admin', () => ({ adminAPI: { groups: { getAllIncludingInactive: mocks.groups }, channelMonitor: { list: mocks.list, update: mocks.update } } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../managementApi', () => ({ getDisplayOrder: async () => ({ group_ids: [], monitor_ids: [] }), saveDisplayOrder: vi.fn(), inDisplayOrder: (items: unknown[]) => items }))
const config = { version: 4, enabled: true, group_ids: [] as number[], platforms: [{ platform: 'openai', models: ['gpt-5'], enabled: true }], refresh_interval_seconds: 60, health_thresholds: {} }
function render(scope?: 'groups' | 'accounts') {
  return mount(MonitorManagementDialog, { props: { show: false, scope }, global: { stubs: {
    BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /></div>' },
    Toggle: { props: ['modelValue', 'disabled'], emits: ['update:modelValue'], template: '<button role="switch" :aria-checked="modelValue" :disabled="disabled" @click="$emit(\'update:modelValue\', !modelValue)" />' },
  } } })
}
beforeEach(() => {
  vi.clearAllMocks()
  mocks.getConfig.mockResolvedValue(structuredClone(config))
  mocks.updateConfig.mockImplementation(async value => ({ ...value, version: value.version + 1 }))
  mocks.groups.mockResolvedValue([{ id: 1, name: 'one', platform: 'openai' }, { id: 2, name: 'two', platform: 'openai' }])
  mocks.list.mockResolvedValue({ items: [{ id: 8, name: 'upstream', enabled: true, admin_only: true, primary_model: 'gpt-5', interval_seconds: 300, check_mode: 'probe' }], total: 1 })
  mocks.update.mockResolvedValue({ id: 8, name: 'upstream', enabled: false })
})
describe('MonitorManagementDialog', () => {
  it('exposes management actions without writing configuration', async () => {
    mocks.list.mockResolvedValue({items:[{id:8,name:'upstream',enabled:true,admin_only:true,use_local_account:true,account_id:17,primary_model:'gpt-5',interval_seconds:60,check_mode:'probe'}],total:1})
    const wrapper=render('accounts');await wrapper.setProps({show:true});await flushPromises()
    expect(wrapper.text()).toContain('本站账号 · 真实记录优先')
    await wrapper.get('[data-testid="management-create"]').trigger('click')
    await wrapper.get('button[aria-label="编辑 upstream 的监控"]').trigger('click')
    await wrapper.get('button[aria-label="修改 upstream 的正式账号"]').trigger('click')
    await wrapper.get('button[aria-label="移除 upstream 的监控"]').trigger('click')
    expect(wrapper.emitted('create')).toEqual([[]]);expect(wrapper.emitted('edit')).toEqual([[8]])
    expect(wrapper.emitted('edit-account')).toEqual([[8]]);expect(wrapper.emitted('remove')).toEqual([[8]])
    expect(mocks.update).not.toHaveBeenCalled();expect(mocks.updateConfig).not.toHaveBeenCalled();wrapper.unmount()
  })
  it('hides upstream create controls in group management',async()=>{
    const wrapper=render('groups');await wrapper.setProps({show:true});await flushPromises()
    expect(wrapper.find('[data-testid="management-create"]').exists()).toBe(false);wrapper.unmount()
  })
  it('saves real-traffic group switches only to private configuration', async () => {
    const wrapper=render('groups'); await wrapper.setProps({configScope:'admin-traffic',show:true});await flushPromises()
    expect(mocks.getConfig).toHaveBeenCalledWith('admin-traffic')
    await wrapper.findAll('[role="switch"]')[0].trigger('click');await flushPromises()
    expect(mocks.updateConfig).toHaveBeenLastCalledWith(expect.objectContaining({group_ids:[2]}),'admin-traffic')
    expect(mocks.getConfig).not.toHaveBeenCalledWith('site');wrapper.unmount()
  })
  it('shows only group controls for site management', async () => {
    const wrapper = render('groups'); await wrapper.setProps({show:true}); await flushPromises()
    expect(wrapper.findAll('[role="tab"]')).toHaveLength(0)
    expect(wrapper.findAll('[role="switch"]')).toHaveLength(2)
    expect(wrapper.find('input[aria-label="upstream channelMonitorV2.management.model"]').exists()).toBe(false)
    wrapper.unmount()
  })
  it('shows only account controls for upstream management', async () => {
    const wrapper = render('accounts'); await wrapper.setProps({show:true}); await flushPromises()
    expect(wrapper.findAll('[role="tab"]')).toHaveLength(0)
    expect(wrapper.findAll('[role="switch"]')).toHaveLength(1)
    expect(wrapper.get('input[aria-label="upstream channelMonitorV2.management.model"]').element).toBeDefined()
    wrapper.unmount()
  })
  it('interprets empty scope as all enabled and excludes only the selected group', async () => {
    const wrapper = render(); await wrapper.setProps({ show: true }); await flushPromises()
    expect(wrapper.findAll('[role="switch"]').map(s => s.attributes('aria-checked'))).toEqual(['true', 'true'])
    await wrapper.findAll('[role="switch"]')[0].trigger('click'); await flushPromises()
    expect(mocks.updateConfig).toHaveBeenCalledWith(expect.objectContaining({ enabled: true, group_ids: [2], platforms: config.platforms, version: 4 }), 'site')
    expect(wrapper.emitted('changed')).toHaveLength(1)
    wrapper.unmount()
  })
  it('does not turn all groups back on when the last group is disabled', async () => {
    mocks.getConfig.mockResolvedValue({ ...config, group_ids: [1] })
    const wrapper = render(); await wrapper.setProps({ show: true }); await flushPromises()
    await wrapper.findAll('[role="switch"]')[0].trigger('click'); await flushPromises()
    expect(mocks.updateConfig).toHaveBeenCalledWith(expect.objectContaining({ enabled: false }), 'site')
    expect(wrapper.findAll('[role="switch"]').every(s => s.attributes('aria-checked') === 'false')).toBe(true)
    wrapper.unmount()
  })
  it('updates only monitor.enabled and never updates the business account', async () => {
    const wrapper = render(); await wrapper.setProps({ show: true }); await flushPromises()
    await wrapper.findAll('[role="tab"]')[1].trigger('click')
    await wrapper.get('[role="switch"]').trigger('click'); await flushPromises()
    expect(mocks.update).toHaveBeenCalledTimes(1)
    expect(mocks.update).toHaveBeenCalledWith(8, { enabled: false })
    expect(mocks.updateConfig).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it('keeps the previous switch state if the monitor save fails', async () => {
    mocks.update.mockRejectedValue(new Error('save failed'))
    const wrapper = render(); await wrapper.setProps({ show: true }); await flushPromises()
    await wrapper.findAll('[role="tab"]')[1].trigger('click')
    await wrapper.get('[role="switch"]').trigger('click'); await flushPromises()
    expect(wrapper.get('[role="switch"]').attributes('aria-checked')).toBe('true')
    expect(wrapper.find('[role="alert"]').exists()).toBe(true)
    expect(wrapper.emitted('changed')).toBeUndefined()
    wrapper.unmount()
  })
  it('changes the probe model without altering credentials or business account mapping', async () => {
    mocks.update.mockResolvedValue({ id: 8, name: 'upstream', enabled: true, primary_model: 'gpt-new', check_mode: 'probe' })
    const wrapper = render(); await wrapper.setProps({ show: true }); await flushPromises()
    await wrapper.findAll('[role="tab"]')[1].trigger('click')
    await wrapper.get('input[aria-label="upstream channelMonitorV2.management.model"]').setValue(' gpt-new ')
    await wrapper.get('button[aria-label="upstream common.save"]').trigger('click'); await flushPromises()
    expect(mocks.update).toHaveBeenCalledWith(8, { primary_model: 'gpt-new' })
    expect(mocks.updateConfig).not.toHaveBeenCalled(); wrapper.unmount()
  })
})
