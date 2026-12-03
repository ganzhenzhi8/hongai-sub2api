import { mount,flushPromises } from '@vue/test-utils'
import { beforeEach,describe,it,expect,vi } from 'vitest'
import RoutingManagementView from '../RoutingManagementView.vue'
import * as groups from '@/api/admin/groups'
import * as diagnostics from '@/api/admin/routingDiagnostics'
import * as policy from '@/api/admin/groupRoutingPolicy'
import * as routes from '@/api/admin/userUpstreamRoutes'
vi.mock('vue-router',()=>({useRoute:()=>({query:{group:'24'}}),useRouter:()=>({replace:vi.fn()}),onBeforeRouteLeave:vi.fn()}))
vi.mock('@/api/admin/groups',async(importOriginal)=>{
 const actual=await importOriginal<typeof import('@/api/admin/groups')>()
 return {...actual,getAllIncludingInactive:vi.fn()}
})
vi.mock('@/api/admin/routingDiagnostics',()=>({get:vi.fn()}))
vi.mock('@/api/admin/groupRoutingPolicy',()=>({get:vi.fn()}))
vi.mock('@/api/admin/userUpstreamRoutes',()=>({list:vi.fn()}))
const snapshot={accounts:[],events:[],total:0,page:1,pool:'group',user_id:0,generated_at:new Date().toISOString(),advanced_enabled:true,load_available:true}
function render(){return mount(RoutingManagementView,{global:{stubs:{AppLayout:{template:'<div><slot/></div>'},GroupRoutingPolicyModal:{template:'<div>policy controls</div>'},UserUpstreamRoutesModal:{template:'<div>dedicated controls</div>'}}}})}
describe('RoutingManagementView',()=>{
 beforeEach(()=>{vi.clearAllMocks();vi.mocked(groups.getAllIncludingInactive).mockResolvedValue([{id:24,name:'Pro',platform:'openai',status:'active'},{id:25,name:'Other',platform:'openai'}] as never);vi.mocked(diagnostics.get).mockResolvedValue(snapshot);vi.mocked(policy.get).mockImplementation(async id=>({group_id:id,mode:'original',advanced_scheduler_enabled:true}) as never);vi.mocked(routes.list).mockResolvedValue({rules:[],supportsSameGroupAccounts:true})})
 it('combines the two editors and separates selection records from outcomes',async()=>{
  const w=render();await flushPromises();expect(w.text()).toContain('policy controls');expect(w.text()).toContain('dedicated controls')
  expect(w.findAll('nav button').map(b=>b.text())).toEqual(['分组调度','调度记录'])
  const sections=w.findAll('main > section');expect(sections[0].text()).toContain('policy controls');expect(sections[1].text()).toContain('dedicated controls');expect(sections[2].text()).toContain('上游状态与规则预览')
  await w.findAll('button').find(b=>b.text()==='调度记录')!.trigger('click');await flushPromises();expect(w.text()).toContain('不代表请求最终成功或扣费');expect(w.text()).toContain('暂无调度记录');w.unmount()
 })
 it('retains old data on a failed refresh and does not turn failure into zero',async()=>{
  const w=render();await flushPromises();vi.mocked(diagnostics.get).mockRejectedValue(new Error('temporary unavailable'))
  const disclosure=w.get<HTMLDetailsElement>('[data-testid="routing-preview-disclosure"]');disclosure.element.open=true;await disclosure.trigger('toggle')
  await w.findAll('button').find(b=>b.text()==='刷新状态')!.trigger('click');await flushPromises();expect(w.find('[role="alert"]').text()).toContain('temporary unavailable');expect(w.text()).toContain('保留上次数据');w.unmount()
 })
 it('uses confirmed policy and enabled rules, never the group active flag',async()=>{
  vi.mocked(policy.get).mockResolvedValue({group_id:25,mode:'active',advanced_scheduler_enabled:true} as never)
  vi.mocked(routes.list).mockResolvedValue({rules:[{enabled:false},{enabled:true}] as never,supportsSameGroupAccounts:true})
  const w=render();await flushPromises();const sidebar=w.find('aside');expect(sidebar.text()).not.toContain('启用中');expect(sidebar.text()).not.toContain('#24');expect(sidebar.findAll('[aria-label="智能调度正式启用"]').length).toBe(1);expect(sidebar.text()).toContain('用户专属已开启');w.unmount()
 })
 it('does not light an active policy when the global scheduler is disabled or reads fail',async()=>{
  vi.mocked(policy.get).mockResolvedValue({group_id:25,mode:'active',advanced_scheduler_enabled:false} as never)
  vi.mocked(routes.list).mockRejectedValue(new Error('unavailable'))
  const w=render();await flushPromises();expect(w.find('aside [role="img"]').exists()).toBe(false);expect(w.find('aside').text()).not.toContain('用户专属已开启');w.unmount()
 })
 it('hides only the three requested groups and folds a sorted preview without modifying the response',async()=>{
  const list=[{id:24,name:'Pro',platform:'openai'},... [57,58,43].map(id=>({id,name:`hidden-${id}`,platform:'openai'})),{id:59,name:'Keep',platform:'openai'}]
  vi.mocked(groups.getAllIncludingInactive).mockResolvedValue(list as never)
  const accounts=[{id:1,name:'Stopped',eligible:false,degraded:false},{id:2,name:'Warning',eligible:true,degraded:true},{id:3,name:'Healthy',eligible:true,degraded:false}].map(a=>({...a,samples:10,failure_rate:0,ttft_ms:1000,source:'group',reason:'not_schedulable'}))
  vi.mocked(diagnostics.get).mockResolvedValue({...snapshot,accounts} as never)
  const w=render();await flushPromises();expect(w.find('aside').text()).toContain('Keep');expect(w.find('aside').text()).not.toContain('hidden-');const disclosure=w.get<HTMLDetailsElement>('[data-testid="routing-preview-disclosure"]');expect(disclosure.element.open).toBe(false)
  disclosure.element.open=true;await disclosure.trigger('toggle');expect(w.find('[aria-controls="routing-preview"]').attributes('aria-expanded')).toBe('true')
  expect(w.findAll('#routing-preview tbody tr').map(row=>row.find('td .font-medium').text())).toEqual(['Healthy','Warning','Stopped']);expect(accounts[0].name).toBe('Stopped')
  disclosure.element.open=false;await disclosure.trigger('toggle');expect(w.find('[aria-controls="routing-preview"]').attributes('aria-expanded')).toBe('false');w.unmount()
 })
 it('ignores a stale group response after switching groups',async()=>{
  let resolve!:(value:diagnostics.RoutingDiagnostics)=>void
  vi.mocked(diagnostics.get).mockReturnValueOnce(new Promise(r=>resolve=r))
  const w=render();await flushPromises();await w.findAll('button').find(b=>b.text().includes('Other'))!.trigger('click');await flushPromises()
  resolve({...snapshot,user_id:999,pool:'dedicated'});await flushPromises();expect(w.text()).not.toContain('用户 #999');w.unmount()
 })
})
