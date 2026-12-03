import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { defineComponent, h, ref } from 'vue'
import UpstreamProbeDashboard from '../UpstreamProbeDashboard.vue'
import { getUpstreamProbeDashboard } from '../managementApi'

vi.mock('../managementApi', () => ({
  getDisplayOrder: vi.fn(async () => ({ monitor_ids: [] })),
  getUpstreamProbeDashboard: vi.fn(async () => ({ start: '2026-10-20T08:00:00Z', end: '2026-10-20T09:30:00Z', bucket_seconds: 180, items: [], errors: [] })),
  inDisplayOrder: (rows: unknown[]) => rows,
}))
let wrapper: ReturnType<typeof mount> | undefined
it('identifies the account and model in every bucket tooltip, including empty buckets', async () => {
  const show = vi.fn()
  const metric = { total: 0, success: 0, slow: 0, latency_samples: 0, p50_ms: null, p90_ms: null, avg_ms: null }
  const row = { id: 41, name: 'Account with a long name', provider: 'openai', model: 'gpt-5', enabled: true, buckets: [], metric }
  vi.mocked(getUpstreamProbeDashboard).mockResolvedValueOnce({ start: '2026-10-20T08:00:00Z', end: '2026-10-20T09:30:00Z', bucket_seconds: 180, errors_truncated: false, items: [row], errors: [] })
  wrapper = mount(UpstreamProbeDashboard, { global: { stubs: { Icon: true, Line: true, MatrixHoverTooltip: defineComponent({ setup(_, { expose }) { expose({ show, hide() {} }); return () => h('div') } }) } } })
  await flushPromises()
  expect(wrapper.get('.row-name strong').attributes('title')).toBe(row.name)
  const cell = wrapper.get('.pulse-cell')
  await cell.trigger('mouseenter')
  expect(show.mock.calls[0][1].slice(0, 2)).toEqual([row.name, row.model])
  expect(show.mock.calls[0][1]).toContain('该区间没有当前来源记录')
  await cell.trigger('focus')
  expect(show).toHaveBeenCalledTimes(2)
  expect(wrapper.get('.probe-row:not(.matrix-head)').attributes('aria-label')).toBe(`${row.name} · ${row.model}`)
})
it('keeps formal binding identity when only fallback probes have traffic',async()=>{
  const empty={total:0,success:0,slow:0,latency_samples:0,p50_ms:null,p90_ms:null,avg_ms:null}
  const base={id:41,name:'Stored name',provider:'openai',model:'gpt-5',enabled:true,buckets:[]}
  vi.mocked(getUpstreamProbeDashboard).mockResolvedValueOnce({start:'2026-10-20T08:00:00Z',end:'2026-10-20T09:30:00Z',bucket_seconds:180,errors_truncated:false,items:[{...base,metric:{...empty,total:1,success:1}}],errors:[],local_items:[{...base,name:'Current formal name',account_id:909,metric:empty}],local_errors:[]})
  wrapper=mount(UpstreamProbeDashboard,{global:{stubs:{Icon:true,MatrixHoverTooltip:{template:'<div/>',methods:{hide(){},show(){}}},Line:true}}});await flushPromises()
  expect(wrapper.find('.row-name').text()).toContain('Current formal name')
  expect(wrapper.find('.row-name').text()).toContain('本站账号')
  expect(wrapper.get('.source-badge').attributes('title')).toContain('真实记录优先')
  await wrapper.findAll('button').find(b=>b.text()==='补充探测')!.trigger('click')
  expect(wrapper.find('.row-name').text()).toContain('本站账号')
  expect(wrapper.findAll('button').some(b=>b.text()==='修改正式账号')).toBe(true)
})
it('emits monitor IDs rather than formal account IDs for actions',async()=>{
  const base={id:32,account_id:909,name:'Bound upstream',provider:'openai',model:'gpt-5',enabled:true,buckets:[],metric:{total:0,success:0,slow:0,latency_samples:0,p50_ms:null,p90_ms:null,avg_ms:null}}
  vi.mocked(getUpstreamProbeDashboard).mockResolvedValueOnce({start:'2026-10-20T08:00:00Z',end:'2026-10-20T09:30:00Z',bucket_seconds:180,errors_truncated:false,items:[base],errors:[],local_items:[],local_errors:[]})
  wrapper=mount(UpstreamProbeDashboard,{global:{stubs:{Icon:true,MatrixHoverTooltip:{template:'<div/>',methods:{hide(){},show(){}}},Line:true}}});await flushPromises()
  expect(wrapper.text()).toContain('本站账号')
  await wrapper.get('button[aria-label="编辑 Bound upstream 的监控"]').trigger('click')
  await wrapper.findAll('button').find(b=>b.text()==='修改正式账号')!.trigger('click')
  await wrapper.findAll('button').find(b=>b.text()==='移除监控')!.trigger('click')
  await wrapper.get('.manage-button').trigger('click');await wrapper.get('.add-button').trigger('click')
  expect(wrapper.emitted('edit-monitor')).toEqual([[32]]);expect(wrapper.emitted('edit-account')).toEqual([[32]])
  expect(wrapper.emitted('remove-monitor')).toEqual([[32]]);expect(wrapper.emitted('manage')).toEqual([[]]);expect(wrapper.emitted('create')).toEqual([[]])
})
beforeEach(() => { vi.useFakeTimers(); vi.clearAllMocks() })
afterEach(() => { wrapper?.unmount(); vi.clearAllTimers(); vi.useRealTimers() })
it('keeps upstream data on a quick return and refreshes stale data only on return', async () => {
  const visible = ref(true)
  const Host = defineComponent({ setup: () => () => h(UpstreamProbeDashboard, { active: visible.value }) })
  wrapper = mount(Host, { global: { stubs: { Icon: true, MatrixHoverTooltip: { template: '<div />', methods: { hide() {}, show() {} } }, Line: true } } })
  await flushPromises()
  expect(getUpstreamProbeDashboard).toHaveBeenCalledTimes(1)
  visible.value = false; await flushPromises()
  visible.value = true; await flushPromises()
  expect(getUpstreamProbeDashboard).toHaveBeenCalledTimes(1)
  visible.value = false; await flushPromises()
  await vi.advanceTimersByTimeAsync(181000); await flushPromises()
  expect(getUpstreamProbeDashboard).toHaveBeenCalledTimes(1)
  visible.value = true; await flushPromises()
  expect(getUpstreamProbeDashboard).toHaveBeenCalledTimes(2)
})

it('separates real traffic from probes and keeps two models of one account distinct',async()=>{
  const metric={total:100,success:80,slow:0,latency_samples:80,p50_ms:10,p90_ms:20,avg_ms:15}
  const base={id:7,name:'Local account',provider:'openai',enabled:true,buckets:[]}
  vi.mocked(getUpstreamProbeDashboard).mockResolvedValueOnce({start:'2026-10-20T08:00:00Z',end:'2026-10-20T09:30:00Z',bucket_seconds:180,errors_truncated:false,items:[{...base,model:'m1',metric:{...metric,total:3,success:3}}],errors:[],local_items:[{...base,model:'m1',metric},{...base,model:'m2',metric:{...metric,total:10,success:9}}],local_errors:[{monitor_id:7,model:'m1',status:'error',message:'only m1 error',count:20},{monitor_id:7,model:'m2',status:'error',message:'only m2 error',count:1}]})
  wrapper=mount(UpstreamProbeDashboard,{global:{stubs:{Icon:true,MatrixHoverTooltip:{template:'<div/>',methods:{hide(){},show(){}}},Line:true}}});await flushPromises()
  expect(wrapper.findAll('button').find(b=>b.text()==='自动（记录优先）')!.classes()).toContain('active')
  await wrapper.findAll('button').find(b=>b.text()==='补充探测')!.trigger('click')
  expect(wrapper.findAll('.probe-row:not(.matrix-head)')).toHaveLength(1)
  expect(wrapper.find('.kpis').text()).toContain('100.0%')
  await wrapper.findAll('button').find(b=>b.text()==='真实调用')!.trigger('click')
  expect(wrapper.findAll('.probe-row:not(.matrix-head)')).toHaveLength(2)
  expect(wrapper.findAll('select[aria-label="上游账号"] option')).toHaveLength(2)
  expect(wrapper.find('.kpis').text()).toContain('110')
  const toggles=wrapper.findAll('.errors button');await toggles[0].trigger('click')
  expect(wrapper.find('.errors ul').text()).toContain('only m1 error');expect(wrapper.find('.errors ul').text()).not.toContain('only m2 error')
  await wrapper.findAll('button').find(b=>b.text()==='补充探测')!.trigger('click')
  expect(wrapper.findAll('.probe-row:not(.matrix-head)')).toHaveLength(1);expect(wrapper.find('.kpis').text()).toContain('100.0%')
})

it('keeps existing independent monitors visible by default without a local binding', async () => {
  vi.mocked(getUpstreamProbeDashboard).mockResolvedValueOnce({start:'2026-10-20T08:00:00Z',end:'2026-10-20T09:30:00Z',bucket_seconds:180,errors_truncated:false,items:[{id:32,name:'Existing upstream',provider:'openai',model:'gpt-5',enabled:true,buckets:[],metric:{total:3,success:3,slow:0,latency_samples:3,p50_ms:10,p90_ms:20,avg_ms:15}}],errors:[],local_items:[],local_errors:[]})
  wrapper=mount(UpstreamProbeDashboard,{global:{stubs:{Icon:true,MatrixHoverTooltip:{template:'<div/>',methods:{hide(){},show(){}}},Line:true}}})
  await flushPromises()
  expect(wrapper.findAll('.probe-row:not(.matrix-head)')).toHaveLength(1)
  expect(wrapper.find('.probe-matrix').text()).toContain('Existing upstream')
  await wrapper.findAll('button').find(b=>b.text()==='真实调用')!.trigger('click')
  expect(wrapper.findAll('.probe-row:not(.matrix-head)')).toHaveLength(0)
  expect(wrapper.text()).toContain('只显示已绑定本站账号的监控')
  await wrapper.findAll('button').find(b=>b.text()==='补充探测')!.trigger('click')
  expect(wrapper.find('.probe-matrix').text()).toContain('Existing upstream')
})
