import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import GroupRoutingPolicyModal from '../GroupRoutingPolicyModal.vue'
import * as policy from '@/api/admin/groupRoutingPolicy'
import type { AdminGroup } from '@/types'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn() }) }))
vi.mock('@/api/admin/groupRoutingPolicy', () => ({ get: vi.fn(), save: vi.fn() }))
const group = { id: 24, name: 'GPT-Pro 企业', platform: 'openai' } as AdminGroup
const initial = { group_id: 24, mode: 'original', strategy: 'reliability', revision: 0, updated_at: '', advanced_scheduler_enabled: true, scope: 'openai_text' } as const
function render() {
  return mount(GroupRoutingPolicyModal, {
    props: { show: true, group },
    global: { stubs: { BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' } } },
  })
}
describe('GroupRoutingPolicyModal', () => {
  beforeEach(() => {
    vi.mocked(policy.get).mockResolvedValue({ ...initial })
    vi.mocked(policy.save).mockResolvedValue({ ...initial, mode: 'observe', strategy: 'latency', revision: 1 })
  })
  afterEach(() => vi.clearAllMocks())
  it('opens without writing and keeps original routing selected', async () => {
    const w = render(); await flushPromises()
    expect(w.find('#group-routing-mode').element).toHaveProperty('value', 'original')
    expect(policy.save).not.toHaveBeenCalled(); w.unmount()
  })
  it('saves independent group mode, strategy and expected revision', async () => {
    const w = render(); await flushPromises()
    await w.find('#group-routing-mode').setValue('observe')
    await w.find('input[value="latency"]').setValue(true)
    await w.find('form').trigger('submit'); await flushPromises()
    expect(policy.save).toHaveBeenCalledWith(24, { mode: 'observe', strategy: 'latency', revision: 0 })
    expect(w.text()).toContain('#1'); w.unmount()
  })
  it('requires confirmation before activation', async () => {
    const w = render(); await flushPromises(); await w.find('#group-routing-mode').setValue('active')
    expect(w.find('[data-testid="save-group-routing"]').attributes('disabled')).toBeDefined()
    await w.find('form').trigger('submit'); expect(policy.save).not.toHaveBeenCalled()
    await w.find('[data-testid="confirm-group-routing"]').setValue(true)
    await w.find('form').trigger('submit'); await flushPromises(); expect(policy.save).toHaveBeenCalledTimes(1); w.unmount()
  })
  it('does not activate when the global scheduler is off', async () => {
    vi.mocked(policy.get).mockResolvedValue({ ...initial, advanced_scheduler_enabled: false })
    const w = render(); await flushPromises(); await w.find('#group-routing-mode').setValue('active')
    await w.find('[data-testid="confirm-group-routing"]').setValue(true); await w.find('form').trigger('submit')
    expect(policy.save).not.toHaveBeenCalled(); expect(w.text()).toContain('admin.groupRoutingPolicy.advancedOff'); w.unmount()
  })
  it('blocks editing after a failed read and shows revision conflicts', async () => {
    vi.mocked(policy.get).mockRejectedValueOnce(new Error('read failed'))
    const w = render(); await flushPromises(); expect(w.find('form').exists()).toBe(false)
    expect(w.find('[role="alert"]').text()).toContain('read failed'); expect(policy.save).not.toHaveBeenCalled()
    await w.find('[role="alert"] button').trigger('click'); await flushPromises()
    vi.mocked(policy.save).mockRejectedValueOnce(new Error('revision conflict'))
    await w.find('form').trigger('submit'); await flushPromises()
    expect(w.find('[role="alert"]').text()).toContain('revision conflict'); w.unmount()
  })
  it('ignores an old response after changing group', async () => {
    let resolve!: (v: typeof initial) => void
    vi.mocked(policy.get).mockReturnValueOnce(new Promise(r => { resolve = r }))
    const w = render(); await flushPromises()
    vi.mocked(policy.get).mockResolvedValueOnce({ ...initial, group_id: 50, strategy: 'latency', revision: 4 })
    await w.setProps({ group: { ...group, id: 50 } }); await flushPromises()
    resolve(initial); await flushPromises(); await w.find('form').trigger('submit'); await flushPromises()
    expect(policy.save).toHaveBeenCalledWith(50, { mode: 'original', strategy: 'latency', revision: 4 }); w.unmount()
  })
})
