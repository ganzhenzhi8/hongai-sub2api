import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import UserUpstreamRoutesModal from '../UserUpstreamRoutesModal.vue'
import * as routes from '@/api/admin/userUpstreamRoutes'
import * as users from '@/api/admin/users'
import * as accounts from '@/api/admin/accounts'
import type { AdminGroup } from '@/types'

vi.mock('vue-i18n', async importOriginal => ({...await importOriginal<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn() }) }))
vi.mock('@/api/admin/userUpstreamRoutes', () => ({ list: vi.fn(), save: vi.fn(), remove: vi.fn() }))
vi.mock('@/api/admin/users', () => ({ list: vi.fn() }))
vi.mock('@/api/admin/accounts', () => ({ list: vi.fn() }))

const group = { id: 24, name: 'GPT-Pro 企业', platform: 'openai' } as AdminGroup
const saved = { id: 4, group_id: 24, user_id: 7, user_email: 'one@example.invalid', account_ids: [9, 10], account_names: { 9: 'Private A', 10: 'Private B' }, enabled: true, revision: 3, updated_at: '' }
function render(embedded=false) {
  return mount(UserUpstreamRoutesModal, {
    props: { show: true, group, embedded },
    global: { stubs: {
      BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /></div>' },
      ConfirmDialog: { props: ['show'], emits: ['confirm', 'cancel'], template: '<div v-if="show"><button data-testid="confirm-delete" @click="$emit(\'confirm\')">Confirm</button></div>' },
      AccountDispatchRulesPanel: {props:['accountId','groupId','userId'],template:'<div data-testid="scoped-editor">{{groupId}} / {{userId}} / {{accountId}}</div>'},
    } },
  })
}
describe('UserUpstreamRoutesModal', () => {
  it('defaults paused-account access off, saves opt-in and preserves it when toggling the rule', async () => {
    const opted = { ...saved, allow_paused_accounts: true }
    vi.mocked(routes.list).mockResolvedValue({rules:[opted],supportsSameGroupAccounts:true,supportsPausedAccounts:true})
    const wrapper=render(); await flushPromises()
    expect(wrapper.get('[data-testid="allow-paused-accounts"]').element).toHaveProperty('checked',false)
    await wrapper.findAll('button').find(b=>b.text()==='common.edit')!.trigger('click')
    expect(wrapper.get('[data-testid="allow-paused-accounts"]').element).toHaveProperty('checked',true)
    await wrapper.find('form').trigger('submit'); await flushPromises()
    expect(routes.save).toHaveBeenCalledWith(24,7,expect.objectContaining({allow_paused_accounts:true,revision:3}))
    wrapper.unmount()
    vi.mocked(routes.list).mockResolvedValue({rules:[opted],supportsSameGroupAccounts:true,supportsPausedAccounts:true})
    const next=render();await flushPromises()
    await next.find('button[aria-pressed="true"]').trigger('click');await flushPromises()
    expect(routes.save).toHaveBeenLastCalledWith(24,7,expect.objectContaining({enabled:false,allow_paused_accounts:true}))
    next.unmount()
  })
  it('disables paused-account access on an older backend',async()=>{
    vi.mocked(routes.list).mockResolvedValue({rules:[],supportsSameGroupAccounts:true,supportsPausedAccounts:false})
    const wrapper=render();await flushPromises()
    expect(wrapper.get('[data-testid="allow-paused-accounts"]').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })
  beforeEach(() => {
    vi.useFakeTimers()
    vi.mocked(routes.list).mockResolvedValue({ rules: [], supportsSameGroupAccounts: false, supportsPausedAccounts: true })
    vi.mocked(routes.save).mockResolvedValue(saved)
    vi.mocked(accounts.list).mockResolvedValue({ items: [], total: 0 } as never)
    vi.mocked(users.list).mockResolvedValue({ items: [], total: 0 } as never)
  })
  afterEach(() => { vi.clearAllMocks(); vi.useRealTimers() })
  it('opens editing in a dialog and passes only the saved user/group/account to automation', async () => {
    vi.mocked(routes.list).mockResolvedValue({rules:[saved],supportsSameGroupAccounts:true,supportsPausedAccounts:true})
    const wrapper=render(true);await flushPromises()
    expect(wrapper.find('#route-account-search').exists()).toBe(false)
    await wrapper.findAll('button').find(b=>b.text()==='common.edit')!.trigger('click');await flushPromises()
    expect(wrapper.find('#route-account-search').exists()).toBe(true)
    await wrapper.findAll('button').find(b=>b.text()==='定时 / 成功率')!.trigger('click')
    expect(wrapper.get('[data-testid="scoped-editor"]').text()).toBe('24 / 7 / 9')
    await wrapper.get('[aria-label="选择专属账号规则"]').findAll('button')[1].trigger('click')
    expect(wrapper.get('[data-testid="scoped-editor"]').text()).toBe('24 / 7 / 10')
    expect(routes.save).not.toHaveBeenCalled();wrapper.unmount()
  })
  it('does not write while opening and defaults new rules to disabled', async () => {
    const wrapper = render(); await flushPromises()
    expect(wrapper.text()).toContain('admin.userUpstreamRoutes.empty')
    expect(wrapper.find('input[type="checkbox"]').element).toHaveProperty('checked', false)
    expect(routes.save).not.toHaveBeenCalled(); expect(routes.remove).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it('supports multiple accounts and explains original-pool accounts on an old backend', async () => {
    vi.mocked(users.list).mockResolvedValue({ items: [{ id: 7, email: 'one@example.invalid' }] } as never)
    vi.mocked(accounts.list).mockResolvedValue({ items: [{ id: 1, name: 'Private Ordinary', group_ids: [24] }, { id: 9, name: 'Private A', group_ids: [99] }, { id: 10, name: 'Private B', group_ids: [] }], total: 3 } as never)
    const wrapper = render(); await flushPromises()
    await wrapper.find('#route-user-search').setValue('one'); await vi.advanceTimersByTimeAsync(310); await flushPromises()
    await wrapper.findAll('button').find(b => b.text().includes('one@example.invalid'))!.trigger('click')
    await wrapper.find('#route-account-search').setValue('Private'); await vi.advanceTimersByTimeAsync(310); await flushPromises()
    const ordinary = wrapper.findAll('button').find(b => b.text().includes('Private Ordinary'))!
    expect(ordinary.attributes('disabled')).toBeDefined()
    expect(ordinary.text()).toContain('admin.userUpstreamRoutes.sameGroupNeedsUpdate')
    await wrapper.findAll('button').find(b => b.text() === 'Private A #9')!.trigger('click')
    await wrapper.findAll('button').find(b => b.text() === 'Private B #10')!.trigger('click')
    await wrapper.find('input[type="checkbox"]').setValue(true)
    await wrapper.find('form').trigger('submit'); await flushPromises()
    expect(routes.save).toHaveBeenCalledWith(24, 7, { account_ids: [9, 10], enabled: true, revision: 0, allow_paused_accounts: false })
    wrapper.unmount()
  })
  it('preserves the revision while disabling an existing rule', async () => {
    vi.mocked(routes.list).mockResolvedValue({ rules: [saved], supportsSameGroupAccounts: false, supportsPausedAccounts: true })
    const wrapper = render(); await flushPromises()
    await wrapper.find('button[aria-pressed="true"]').trigger('click'); await flushPromises()
    expect(routes.save).toHaveBeenCalledWith(24, 7, { account_ids: [9, 10], enabled: false, revision: 3, allow_paused_accounts: false })
    wrapper.unmount()
  })
  it('requires confirmation and a revision to remove a rule', async () => {
    vi.mocked(routes.list).mockResolvedValue({ rules: [saved], supportsSameGroupAccounts: false, supportsPausedAccounts: true })
    const wrapper = render(); await flushPromises()
    await wrapper.findAll('button').find(b => b.text() === 'common.delete')!.trigger('click')
    expect(routes.remove).not.toHaveBeenCalled()
    await wrapper.find('[data-testid="confirm-delete"]').trigger('click'); await flushPromises()
    expect(routes.remove).toHaveBeenCalledWith(24, 7, 3)
    wrapper.unmount()
  })
  it('blocks editing after a failed load instead of pretending no rules exist', async () => {
    vi.mocked(routes.list).mockRejectedValue(new Error('Storage unavailable'))
    const wrapper = render(); await flushPromises()
    expect(wrapper.find('form').exists()).toBe(false)
    expect(wrapper.find('[role="alert"]').text()).toContain('Storage unavailable')
    expect(routes.save).not.toHaveBeenCalled(); wrapper.unmount()
  })
  it('shows a conflicting edit without silently replacing the rule', async () => {
    vi.mocked(routes.list).mockResolvedValue({ rules: [saved], supportsSameGroupAccounts: false, supportsPausedAccounts: true })
    vi.mocked(routes.save).mockRejectedValue({ status: 409, message: 'Changed by another admin' })
    const wrapper = render(); await flushPromises()
    await wrapper.find('button[aria-pressed="true"]').trigger('click'); await flushPromises()
    expect(wrapper.find('[role="alert"]').text()).toContain('Changed by another admin')
    expect(routes.save).toHaveBeenCalledTimes(1); wrapper.unmount()
  })
  it('searches the preloaded catalog immediately without a request per keystroke', async () => {
    vi.mocked(accounts.list).mockResolvedValue({ items: [{ id: 5160, name: 'bug pro', group_ids: [24] }], total: 1 } as never)
    const wrapper = render(); await flushPromises()
    expect(accounts.list).toHaveBeenCalledTimes(1)
    await wrapper.find('#route-account-search').setValue('bug pro')
    expect(wrapper.text()).toContain('bug pro #5160')
    expect(wrapper.text()).not.toContain('admin.userUpstreamRoutes.emptySearch')
    await wrapper.find('#route-account-search').setValue('bug')
    await vi.advanceTimersByTimeAsync(400)
    expect(accounts.list).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })
  it('allows existing group members only when the backend advertises support', async () => {
    vi.mocked(routes.list).mockResolvedValue({ rules: [], supportsSameGroupAccounts: true, supportsPausedAccounts: true })
    vi.mocked(accounts.list).mockResolvedValue({ items: [{ id: 5160, name: 'bug pro', group_ids: [24] }], total: 1 } as never)
    vi.mocked(users.list).mockResolvedValue({ items: [{ id: 7, email: 'one@example.invalid' }] } as never)
    const wrapper = render(); await flushPromises()
    await wrapper.find('#route-account-search').setValue('bug pro')
    const account = wrapper.findAll('button').find(b => b.text().includes('bug pro #5160'))!
    expect(account.attributes('disabled')).toBeUndefined()
    await account.trigger('click')
    await wrapper.find('#route-user-search').setValue('one')
    await vi.advanceTimersByTimeAsync(160); await flushPromises()
    await wrapper.findAll('button').find(b => b.text().includes('one@example.invalid'))!.trigger('click')
    await wrapper.find('form').trigger('submit'); await flushPromises()
    expect(routes.save).toHaveBeenCalledWith(24, 7, { account_ids: [5160], enabled: false, revision: 0, allow_paused_accounts: false })
    wrapper.unmount()
  })
  it('does not claim no results while the initial account catalog is loading', async () => {
    let resolve!: (value: never) => void
    vi.mocked(accounts.list).mockReturnValue(new Promise(r => { resolve = r }))
    const wrapper = render(); await flushPromises()
    await wrapper.find('#route-account-search').setValue('bug')
    expect(wrapper.find('[role="status"]').exists()).toBe(true)
    expect(wrapper.text()).not.toContain('admin.userUpstreamRoutes.emptySearch')
    resolve({ items: [{ id: 5160, name: 'bug pro', group_ids: [24] }], total: 1 } as never)
    await flushPromises()
    expect(wrapper.text()).toContain('bug pro #5160')
    wrapper.unmount()
  })
  it('falls back to server search when the account catalog is incomplete', async () => {
    vi.mocked(accounts.list).mockResolvedValueOnce({ items: [], total: 101 } as never)
    vi.mocked(accounts.list).mockResolvedValueOnce({ items: [{ id: 5160, name: 'bug pro', group_ids: [24] }], total: 1 } as never)
    const wrapper = render(); await flushPromises()
    await wrapper.find('#route-account-search').setValue('bug pro')
    await vi.advanceTimersByTimeAsync(160); await flushPromises()
    expect(wrapper.text()).toContain('bug pro #5160')
    expect(accounts.list).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })
})
