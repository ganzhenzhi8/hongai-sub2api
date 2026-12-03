import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h, ref } from 'vue'
import type { MonitorCoverage, MonitorErrorRow, MonitorFilter, MonitorMatrixGroupBy, MonitorMetric, MonitorSnapshot } from '@/api/channelMonitorV2'
import AdminV2MonitorPanel from '../AdminV2MonitorPanel.vue'

vi.mock('vue-i18n', async importOriginal => ({ ...await importOriginal<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('../managementApi', () => ({ getDisplayOrder: async () => ({ group_ids: [] }), inDisplayOrder: (rows: unknown[]) => rows }))
const coverage: MonitorCoverage = { requested_start: '2026-10-20T08:00:00Z', coverage_start: '2026-10-20T08:00:00Z', data_through: '2026-10-20T09:00:00Z', computed_at: '2026-10-20T09:00:00Z', aggregation_lag_seconds: 0, coverage_complete: true, bucket_seconds: 300 }
const metrics: MonitorMetric = { success_requests: 99, error_requests: 1, request_count: 100, token_count: 1000, rpm: 10, tpm: 100, error_rate: 0.01, cache_rate: 0.5, cache_rate_numerator: 5, cache_rate_denominator: 10, ttft: { sample_count: 1, p50_ms: 100, p95_ms: 200, avg_ms: 100 }, duration: { sample_count: 1, p50_ms: 1000, p95_ms: 2000, avg_ms: 1000 } }
const snapshot = { config: { refresh_interval_seconds: 60 }, coverage, metrics, health: {}, trend: [] } as unknown as MonitorSnapshot
function source() {
  return {
    dimensions: vi.fn(async (_filter: MonitorFilter, _signal: AbortSignal) => ({ platforms: [], groups: [], models: [] })),
    snapshot: vi.fn(async (_filter: MonitorFilter, _signal: AbortSignal) => snapshot),
    matrix: vi.fn(async (_filter: MonitorFilter, _groupBy: MonitorMatrixGroupBy, _signal: AbortSignal) => ({ coverage, group_by: 'platform_group' as const, items: [] })),
    models: vi.fn(async (_filter: MonitorFilter, _signal: AbortSignal) => ({ coverage, items: [{ platform: 'openai', model: 'visible-model', metrics, health: { overall: 'healthy' as const, error_rate: 'healthy' as const, ttft: 'healthy' as const, minimum_sample: 1 } }] })),
    errors: vi.fn(async (_filter: MonitorFilter, _signal: AbortSignal) => ({ coverage, items: [] as MonitorErrorRow[] })),
    users: vi.fn(async (_filter: MonitorFilter, _signal: AbortSignal) => ({ coverage, items: [] })),
  }
}
const wrappers: VueWrapper[] = []
function render(s = source()) {
  const wrapper = mount(AdminV2MonitorPanel, { props: { source: s, preview: true }, global: { stubs: { Icon: true, FilterMultiSelect: true, RelayPulseMatrix: { template: '<div data-test="matrix">matrix-ready</div>' }, MonitorTrendChart: true, MonitorErrorEvents: true } } })
  wrappers.push(wrapper)
  return wrapper
}
async function tab(wrapper: VueWrapper, label: string) {
  await wrapper.findAll('[role="tab"]').find(button => button.text() === label)!.trigger('click')
  await flushPromises()
}
beforeEach(() => vi.useFakeTimers())
afterEach(() => { wrappers.splice(0).forEach(w => w.unmount()); vi.clearAllTimers(); vi.useRealTimers() })

describe('independent V2 monitor loading', () => {
  it('keeps the existing chart visible while refreshing the same selection', async () => {
    const s = source(), wrapper = render(s); await flushPromises()
    s.snapshot.mockImplementationOnce(() => new Promise(() => {}))
    s.matrix.mockImplementationOnce(() => new Promise(() => {}))
    await wrapper.get('[aria-label="刷新 V2 监控"]').trigger('click'); await flushPromises()
    expect(wrapper.find('[data-test="matrix"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('当前显示上次数据')
    expect(wrapper.text()).not.toContain('正在加载监控数据')
  })
  it('reuses the panel on a quick return and pauses polling while hidden', async () => {
    const s = source(), visible = ref(true)
    const Host = defineComponent({ setup: () => () => h(AdminV2MonitorPanel, { source: s, preview: true, active: visible.value }) })
    const wrapper = mount(Host, { global: { stubs: { Icon: true, FilterMultiSelect: true, RelayPulseMatrix: { template: '<div data-test="matrix">matrix-ready</div>' }, MonitorTrendChart: true, MonitorErrorEvents: true } } })
    wrappers.push(wrapper); await flushPromises()
    expect(s.snapshot).toHaveBeenCalledTimes(1)
    visible.value = false; await flushPromises()
    visible.value = true; await flushPromises()
    expect(s.snapshot).toHaveBeenCalledTimes(1)
    expect(wrapper.find('[data-test="matrix"]').exists()).toBe(true)
    visible.value = false; await flushPromises()
    await vi.advanceTimersByTimeAsync(61000); await flushPromises()
    expect(s.snapshot).toHaveBeenCalledTimes(1)
    visible.value = true; await flushPromises()
    expect(s.snapshot).toHaveBeenCalledTimes(2)
  })
  it('renders core data without making expensive inactive detail requests', async () => {
    const s = source(), wrapper = render(s); await flushPromises()
    expect(wrapper.get('[data-test="matrix"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('visible-model')
    expect(wrapper.text()).not.toContain('正在加载监控数据')
    expect(s.errors).not.toHaveBeenCalled(); expect(s.users).not.toHaveBeenCalled()
  })
  it('keeps the chart visible while errors are pending and after their deadline', async () => {
    const s = source(); s.errors.mockImplementation(() => new Promise(() => {}))
    const wrapper = render(s); await flushPromises(); await tab(wrapper, '错误原因')
    expect(wrapper.text()).toContain('正在加载错误明细')
    expect(wrapper.find('[data-test="matrix"]').exists()).toBe(true)
    await vi.advanceTimersByTimeAsync(8001); await flushPromises()
    expect(wrapper.text()).toContain('错误明细加载超时')
    expect(wrapper.text()).not.toContain('当前筛选无错误记录')
    expect(wrapper.find('[data-test="matrix"]').exists()).toBe(true)
  })
  it('does not let slow model rows delay the chart', async () => {
    const s = source(); s.models.mockImplementation(() => new Promise(() => {}))
    const wrapper = render(s); await flushPromises()
    expect(wrapper.find('[data-test="matrix"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('正在加载模型明细')
  })
  it('retries only the failed detail request', async () => {
    const s = source(); s.errors.mockRejectedValueOnce(new Error('slow database'))
    const wrapper = render(s); await flushPromises(); await tab(wrapper, '错误原因')
    expect(wrapper.text()).toContain('错误明细加载失败')
    await wrapper.get('[role="alert"] button').trigger('click'); await flushPromises()
    expect(s.errors).toHaveBeenCalledTimes(2); expect(s.snapshot).toHaveBeenCalledTimes(1)
    expect(wrapper.text()).toContain('当前筛选无错误记录')
  })
  it('allows users and models to load even when the errors request hangs', async () => {
    const s = source(); s.errors.mockImplementation(() => new Promise(() => {}))
    const wrapper = render(s); await flushPromises(); await tab(wrapper, '错误原因')
    const signal = s.errors.mock.calls[0]?.[1] as AbortSignal | undefined
    await tab(wrapper, '用户排行'); expect(s.users).toHaveBeenCalledTimes(1)
    // The source method's production signature includes the cancellation signal.
    if (signal) expect(signal.aborted).toBe(true)
    await tab(wrapper, '模型'); expect(wrapper.text()).toContain('visible-model')
  })
  it('preserves successful core results when one core endpoint fails', async () => {
    const s = source(); s.dimensions.mockRejectedValue(new Error('catalog unavailable'))
    const wrapper = render(s); await flushPromises()
    expect(wrapper.text()).toContain('筛选项加载失败')
    expect(wrapper.find('[data-test="matrix"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('visible-model')
  })
  it('rejects a late response from the old time range', async () => {
    let resolve!: (value: Awaited<ReturnType<ReturnType<typeof source>['models']>>) => void
    const s = source(); s.models.mockImplementationOnce(() => new Promise(done => { resolve = done }))
    const wrapper = render(s); await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === '24h')!.trigger('click'); await flushPromises()
    resolve({ coverage, items: [{ platform: 'openai', model: 'stale-model', metrics, health: { overall: 'healthy', error_rate: 'healthy', ttft: 'healthy', minimum_sample: 1 } }] }); await flushPromises()
    expect(wrapper.text()).toContain('visible-model'); expect(wrapper.text()).not.toContain('stale-model')
  })
})
