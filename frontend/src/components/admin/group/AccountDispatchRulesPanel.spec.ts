import { mount,flushPromises } from '@vue/test-utils'
import { vi,it,expect,beforeEach } from 'vitest'
import AccountDispatchRulesPanel from './AccountDispatchRulesPanel.vue'
import * as accounts from '@/api/admin/accounts'
import * as api from '@/api/admin/accountDispatch'
vi.mock('@/api/admin/accounts',()=>({list:vi.fn()}))
vi.mock('@/api/admin/accountDispatch',()=>({get:vi.fn(),save:vi.fn(),getScoped:vi.fn(),saveScoped:vi.fn()}))
const result={policy:{account_id:17,revision:0,updated_at:'',schedule:{enabled:false,timezone:'Asia/Shanghai',start:'08:00',end:'02:00'},health:{mode:'off',models:[],window_minutes:5,min_samples:50,min_success_rate:85,bad_seconds:120,cooldown_seconds:300,recovery_probes:3,recovery_api_mode:'responses'}},states:{},events:[],schedule_allowed:true,runtime_available:true} as api.DispatchView
beforeEach(()=>{vi.clearAllMocks();vi.mocked(accounts.list).mockResolvedValue({items:[{id:17,name:'Upstream'}]} as never);vi.mocked(api.get).mockImplementation(async()=>structuredClone(result))})
function render(){return mount(AccountDispatchRulesPanel,{global:{stubs:{Select:{props:['modelValue','options','disabled'],emits:['update:modelValue'],template:'<select :disabled="disabled" @change="$emit(\'update:modelValue\',$event.target.value)"><option value="">请选择</option><option v-for="o in options" :value="o.value">{{o.label}}</option></select>'}}}})}
it('defaults to disabled rules and preserves the form when saving fails',async()=>{
 const w=render();await flushPromises();await w.get('select').setValue('17');await flushPromises()
 expect(w.text()).toContain('不截断已有回答');expect(w.findAll('select')[1].element.value).toBe('off')
 await w.get('input[type="checkbox"]').setValue(true);await w.get('input[type="time"]').setValue('10:00')
 vi.mocked(api.save).mockRejectedValue(new Error('version conflict'))
 await w.get('form').trigger('submit');await flushPromises()
 expect(w.get('[role="alert"]').text()).toContain('version conflict');expect(w.get<HTMLInputElement>('input[type="time"]').element.value).toBe('10:00')
 expect(api.save).toHaveBeenCalledWith(expect.objectContaining({account_id:17,revision:0,schedule:expect.objectContaining({enabled:true,start:'10:00'})}));w.unmount()
})
it('ignores a late read after changing the selected account',async()=>{
 let resolve!:(value:api.DispatchView)=>void;vi.mocked(api.get).mockReturnValueOnce(new Promise(r=>resolve=r))
 vi.mocked(accounts.list).mockResolvedValue({items:[{id:17,name:'A'},{id:18,name:'B'}]} as never)
 const w=render();await flushPromises();await w.get('select').setValue('17');await w.get('select').setValue('18');await flushPromises()
 resolve({...structuredClone(result),policy:{...result.policy,account_id:999}});await flushPromises()
 vi.mocked(api.save).mockResolvedValue(result);await w.get('form').trigger('submit');await flushPromises()
 expect(api.save).not.toHaveBeenCalledWith(expect.objectContaining({account_id:999}));w.unmount()
})
it('reads and saves a dedicated rule without touching the global account policy',async()=>{
 const scoped=structuredClone(result);scoped.policy.group_id=24;scoped.policy.user_id=7
 vi.mocked(api.getScoped).mockResolvedValue(scoped);vi.mocked(api.saveScoped).mockResolvedValue(scoped)
 const w=mount(AccountDispatchRulesPanel,{props:{accountId:17,accountName:'Upstream',groupId:24,userId:7}});await flushPromises()
 expect(w.text()).toContain('不影响其他用户');expect(api.getScoped).toHaveBeenCalledWith(17,24,7,expect.any(AbortSignal));expect(api.get).not.toHaveBeenCalled()
 await w.get('input[type="checkbox"]').setValue(true);await w.get('form').trigger('submit');await flushPromises()
 expect(api.saveScoped).toHaveBeenCalledWith(expect.objectContaining({account_id:17,group_id:24,user_id:7,schedule:expect.objectContaining({enabled:true})}));expect(api.save).not.toHaveBeenCalled();w.unmount()
})
