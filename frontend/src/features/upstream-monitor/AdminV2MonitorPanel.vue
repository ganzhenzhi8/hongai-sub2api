<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import FilterMultiSelect from '@/features/channel-monitor-v2/FilterMultiSelect.vue'
import RelayPulseMatrix from '@/features/channel-monitor-v2/RelayPulseMatrix.vue'
import MonitorTrendChart from '@/features/channel-monitor-v2/MonitorTrendChart.vue'
import { formatMonitorMs, formatMonitorPercent, formatMonitorTokensPerSecond, formatMonitorThroughput } from '@/features/channel-monitor-v2/monitorFormat'
import type { MonitorDimensions, MonitorErrorRow, MonitorFilter, MonitorMatrixGroupBy, MonitorMatrixResponse, MonitorModelRow, MonitorSnapshot, MonitorUserRow } from '@/api/channelMonitorV2'
import type { V2MonitorSource } from './v2Source'
import MonitorErrorEvents from './MonitorErrorEvents.vue'
import { getDisplayOrder, inDisplayOrder } from './managementApi'

const props = withDefaults(defineProps<{ source: V2MonitorSource; preview?: boolean; groupsOnly?: boolean; active?: boolean }>(), { active: true })
const { t } = useI18n()
const filter = ref<MonitorFilter>({ range: '90m', platforms: [], groupIds: [], models: [] })
const groupBy = ref<MonitorMatrixGroupBy>('platform_group')
const view = ref<'pulse' | 'line'>('pulse')
const healthMode = ref<'overall' | 'success' | 'ttft' | 'cache'>('overall')
const activeTab = ref<'models' | 'errors' | 'users'>('models')
const dimensions = ref<MonitorDimensions>({ platforms: [], groups: [], models: [] })
const snapshot = ref<MonitorSnapshot | null>(null)
const matrix = ref<MonitorMatrixResponse | null>(null)
const models = ref<MonitorModelRow[]>([])
const errors = ref<MonitorErrorRow[]>([])
const users = ref<MonitorUserRow[]>([])
const expanded = ref('')
const loading = ref(false)
const failure = ref('')
const detailsLoading = ref(false)
const detailsFailure = ref('')
const autoRefresh = ref(true)
const groupOrder = ref<number[]>([])
const orderedMatrix = computed(() => inDisplayOrder(matrix.value?.items || [], groupOrder.value, row => row.group_id || 0))
let controller: AbortController | undefined
let detailsController: AbortController | undefined
let detailsSequence = 0
let timer: ReturnType<typeof setTimeout> | undefined
let sequence = 0
let disposed = false
let inactive = props.active === false
let lastRefreshAt = 0
let displayedQuery = ''
let resumeDetails = false
const metric = computed(() => snapshot.value?.metrics)
const coverage = computed(() => snapshot.value?.coverage)
const groups = computed({ get: () => filter.value.groupIds.map(String), set: (value: string[]) => { filter.value.groupIds = value.map(Number) } })
const platformOptions = computed(() => dimensions.value.platforms.map(p => ({ value: p.value, label: p.label })))
const groupOptions = computed(() => dimensions.value.groups.filter(g => !filter.value.platforms.length || !g.platform || filter.value.platforms.includes(g.platform)).map(g => ({ value: String(g.id), label: g.name })))
const modelOptions = computed(() => dimensions.value.models.filter(m => !filter.value.platforms.length || !m.platform || filter.value.platforms.includes(m.platform)).map(m => ({ value: m.value, label: m.label })))
const refreshedAt = computed(() => coverage.value ? new Date(coverage.value.computed_at).toLocaleString('zh-CN', { hour12: false }) : '尚未加载')
function reset() { filter.value = { range: filter.value.range, platforms: [], groupIds: [], models: [] } }
function schedule() {
  clearTimeout(timer)
  if (!disposed && !inactive && autoRefresh.value) timer = setTimeout(load, Math.max(60, snapshot.value?.config.refresh_interval_seconds || 60) * 1000)
}
function querySnapshot() {
  return { ...filter.value, platforms: [...filter.value.platforms], groupIds: [...filter.value.groupIds], models: [...filter.value.models] }
}
async function loadDetails() {
  if (disposed || inactive) return
  detailsController?.abort()
  const request = new AbortController()
  detailsController = request
  const id = ++detailsSequence, parent = sequence, tab = activeTab.value
  const current = () => !disposed && id === detailsSequence && parent === sequence
  const valid = () => current() && !request.signal.aborted
  const query = querySnapshot()
  detailsLoading.value = true; detailsFailure.value = ''; expanded.value = ''
  if (tab === 'models') models.value = []
  else if (tab === 'users') users.value = []
  else errors.value = []
  let timeout: ReturnType<typeof setTimeout> | undefined
  let timedOut = false
  try {
    const task = tab === 'models'
      ? props.source.models(query, request.signal).then(result => { if (valid()) models.value = result.items })
      : tab === 'users'
        ? props.source.users(query, request.signal).then(result => { if (valid()) users.value = result.items })
        : props.source.errors(query, request.signal).then(result => { if (valid()) errors.value = result.items })
    await Promise.race([task, new Promise<never>((_, reject) => {
      timeout = setTimeout(() => { timedOut = true; request.abort(); reject(new Error('detail timeout')) }, 8000)
    })])
  } catch {
    if (!current() || (request.signal.aborted && !timedOut)) return
    const label = tab === 'errors' ? '错误明细' : tab === 'users' ? '用户排行' : '模型明细'
    detailsFailure.value = `${label}加载${timedOut ? '超时' : '失败'}，请缩短时间范围或重试。图表不受影响。`
  } finally {
    clearTimeout(timeout)
    if (current()) detailsLoading.value = false
  }
}
async function load() {
  if (disposed || inactive) return
  clearTimeout(timer); controller?.abort(); controller = new AbortController()
  const signal = controller.signal
  const id = ++sequence
  const query = querySnapshot()
  loading.value = true; failure.value = ''
  const queryKey = JSON.stringify([query, groupBy.value])
  if (displayedQuery !== queryKey) {
    dimensions.value = { platforms: [], groups: [], models: [] }
    snapshot.value = null; matrix.value = null
    models.value = []; errors.value = []; users.value = []
    displayedQuery = queryKey
  }
  const valid = () => !signal.aborted && !disposed && id === sequence
  async function commit<T>(task: Promise<T>, apply: (value: T) => void, label: string) {
    try { const value = await task; if (valid()) apply(value) }
    catch { if (valid()) failure.value += `${label}加载失败，请重试。` }
  }
  void loadDetails()
  try {
    await Promise.allSettled([
      commit(props.source.dimensions({ ...query, platforms: [], groupIds: [], models: [] }, signal), value => { dimensions.value = value }, '筛选项'),
      commit(props.source.snapshot(query, signal), value => { snapshot.value = value }, '概览'),
      commit(props.source.matrix(query, groupBy.value, signal), value => { matrix.value = value }, '图表'),
    ])
  } catch {
    if (valid()) failure.value = '部分监控数据加载失败，请重试。'
  } finally {
    if (!disposed && id === sequence) { if (!failure.value) lastRefreshAt = Date.now(); loading.value = false; schedule() }
  }
}
watch([filter, groupBy], load, { deep: true })
watch(activeTab, loadDetails)
watch(autoRefresh, schedule)
onMounted(() => { void load(); if (!props.preview) void getDisplayOrder().then(value => { groupOrder.value = value.group_ids }).catch(() => {}) })
function pausePanel() {
  inactive = true; clearTimeout(timer)
  resumeDetails = detailsLoading.value
  sequence++; detailsSequence++; controller?.abort(); detailsController?.abort()
  loading.value = false; detailsLoading.value = false
}
function resumePanel() {
  inactive = false
  if (loading.value) return
  if (!snapshot.value || !matrix.value || Date.now() - lastRefreshAt >= Math.max(60, snapshot.value.config.refresh_interval_seconds || 60) * 1000) void load()
  else { schedule(); if (resumeDetails) void loadDetails() }
  resumeDetails = false
}
watch(() => props.active, active => { if (active === false) pausePanel(); else resumePanel() })
onBeforeUnmount(() => { disposed = true; sequence++; detailsSequence++; controller?.abort(); detailsController?.abort(); clearTimeout(timer) })
</script>

<template>
  <div class="v2-panel" :aria-busy="loading">
    <header class="v2-header"><div><h2><Icon name="chart" />渠道监控 V2</h2><p>{{ preview ? '演示数据 · 原版 V2 组件预览' : '真实请求与错误记录 · 仅管理员' }}<span>更新至 {{ refreshedAt }}</span></p></div><div class="v2-refresh"><label><input type="checkbox" v-model="autoRefresh" />自动刷新</label><button title="刷新监控" aria-label="刷新 V2 监控" :disabled="loading" @click="load"><Icon name="refresh" /></button></div></header>
    <div v-if="loading && snapshot && matrix" role="status">正在刷新，当前显示上次数据（{{ refreshedAt }}）。</div>
    <div v-if="failure" class="v2-alert" role="alert">{{ failure }}<button @click="load">重试</button></div>
    <div v-if="coverage?.bootstrap?.active" class="v2-backfill" role="status"><strong>正在补齐历史监控数据 · {{ coverage.bootstrap.progress_percent }}%</strong><progress :value="coverage.bootstrap.progress_percent" max="100" /></div>
    <div v-if="coverage && (!coverage.coverage_complete || coverage.aggregation_lag_seconds > 120)" class="v2-delay">数据尚未覆盖完整时段，聚合延迟 {{ coverage.aggregation_lag_seconds }} 秒。</div>
    <div class="v2-controls">
      <div class="v2-segments" aria-label="V2 时间范围"><button v-for="r in (['90m', '24h', '7d', '30d'] as const)" :key="r" :class="{ active: filter.range === r }" @click="filter.range = r">{{ r }}</button></div>
      <FilterMultiSelect v-model="filter.platforms" label="平台" all-label="全部" :options="platformOptions" compact />
      <FilterMultiSelect v-model="groups" label="分组" all-label="全部" :options="groupOptions" compact />
      <FilterMultiSelect v-model="filter.models" label="模型" all-label="全部" :options="modelOptions" compact />
      <button class="v2-reset" @click="reset">重置</button>
      <select v-model="groupBy" aria-label="V2 统计维度"><option v-if="!groupsOnly" value="platform">平台</option><option value="platform_group">平台 / 分组</option><option v-if="!groupsOnly" value="platform_model">平台 / 模型</option><option value="platform_group_model">平台 / 分组 / 模型</option></select>
      <div class="v2-segments" aria-label="V2 展示形式"><button :class="{ active: view === 'pulse' }" @click="view = 'pulse'">色块矩阵</button><button :class="{ active: view === 'line' }" @click="view = 'line'">折线图</button></div>
      <div class="v2-segments" aria-label="V2 健康指标"><button v-for="h in ([['overall', '综合'], ['success', '错误率'], ['ttft', '首 Token'], ['cache', '缓存率']] as const)" :key="h[0]" :class="{ active: healthMode === h[0] }" @click="healthMode = h[0]">{{ h[1] }}</button></div>
    </div>
    <div v-if="metric" class="v2-kpis">
      <div><span>成功率</span><strong :class="metric.error_rate > .1 ? 'bad' : 'good'">{{ metric.request_count ? formatMonitorPercent(1 - metric.error_rate) : '—' }}</strong><small>错误率 {{ formatMonitorPercent(metric.error_rate) }}</small></div>
      <div><span>首 TOKEN P50</span><strong>{{ formatMonitorMs(metric.ttft.p50_ms) }}</strong><small>AVG {{ formatMonitorMs(metric.ttft.avg_ms) }} · P90 {{ formatMonitorMs(metric.ttft.p90_ms) }}</small></div>
      <div><span>每秒 TOKEN</span><strong>{{ formatMonitorTokensPerSecond(metric.tpm) }}</strong><small>TPM ÷ 60</small></div>
      <div><span>缓存率</span><strong class="good">{{ formatMonitorPercent(metric.cache_rate) }}</strong><small>读取缓存占比</small></div>
      <div><span>RPM</span><strong>{{ formatMonitorThroughput(metric.rpm) }}</strong><small>每分钟请求数</small></div>
    </div>
    <div v-if="snapshot && matrix" class="v2-visual">
      <RelayPulseMatrix v-if="view === 'pulse'" :rows="orderedMatrix" :coverage="matrix.coverage" :health-mode="healthMode" :show-throughput="true" :allow-zoom="false" />
      <MonitorTrendChart v-else :trend="snapshot.trend" :coverage="snapshot.coverage" :loading="loading" />
    </div>
    <div v-else-if="loading" class="v2-empty">正在加载监控数据…</div>
    <section class="v2-breakdown"><div class="v2-segments" role="tablist" aria-label="V2 明细"><button v-for="item in ([['models', '模型'], ['errors', '错误原因'], ['users', '用户排行']] as const)" :key="item[0]" role="tab" :aria-selected="activeTab === item[0]" :class="{ active: activeTab === item[0] }" @click="activeTab = item[0]">{{ item[1] }}</button></div>
      <div v-if="detailsLoading" class="v2-empty" role="status">正在加载{{ activeTab === 'errors' ? '错误明细' : activeTab === 'users' ? '用户排行' : '模型明细' }}…</div>
      <div v-else-if="detailsFailure" class="v2-alert" role="alert">{{ detailsFailure }}<button @click="loadDetails">重试</button></div>
      <div v-else class="v2-table-scroll"><table v-if="activeTab !== 'errors'"><thead><tr><th>{{ activeTab === 'models' ? '平台 / 模型' : '用户' }}</th><th>成功率</th><th>首 Token P50</th><th>每秒 Token</th><th>缓存率</th><th>RPM</th></tr></thead><tbody><tr v-for="row in (activeTab === 'models' ? models : users)" :key="'model' in row ? `${row.platform}/${row.model}` : row.rank"><td>{{ 'model' in row ? `${row.platform} / ${row.model}` : row.display_label }}</td><td>{{ row.metrics.request_count ? formatMonitorPercent(1 - row.metrics.error_rate) : '—' }}</td><td>{{ formatMonitorMs(row.metrics.ttft.p50_ms) }}</td><td>{{ formatMonitorTokensPerSecond(row.metrics.tpm) }}</td><td>{{ formatMonitorPercent(row.metrics.cache_rate) }}</td><td>{{ formatMonitorThroughput(row.metrics.rpm) }}</td></tr><tr v-if="!(activeTab === 'models' ? models : users).length"><td colspan="6" class="v2-empty">当前筛选无数据</td></tr></tbody></table>
      <table v-else><thead><tr><th>错误分类</th><th>次数</th><th>占比</th><th>详情</th></tr></thead><tbody><template v-for="row in errors" :key="row.category"><tr><td>{{ t(`channelMonitorV2.errorCategories.${row.category}`) }}<small v-if="row.ignored">（不计入健康评分）</small></td><td>{{ row.count }}</td><td>{{ formatMonitorPercent(row.rate) }}</td><td><button :aria-label="`${row.category}错误详情`" :aria-expanded="expanded === row.category" @click="expanded = expanded === row.category ? '' : row.category"><Icon :name="expanded === row.category ? 'chevronUp' : 'chevronDown'" /></button></td></tr><tr v-if="expanded === row.category"><td colspan="4"><ul><li v-for="(entry, i) in row.details" :key="i">{{ entry.platform }} / {{ entry.model }} · HTTP {{ entry.status_code ?? '—' }} · 上游 {{ entry.upstream_status_code ?? '—' }} · {{ entry.message }} · {{ entry.count }} 次</li></ul><span v-if="!row.details?.length">暂无明细</span></td></tr></template><tr v-if="!errors.length"><td colspan="4" class="v2-empty">当前筛选无错误记录</td></tr></tbody></table></div>
      <MonitorErrorEvents v-if="activeTab === 'errors' && !preview" />
    </section>
  </div>
</template>

<style scoped>
.v2-panel{padding:0 0 24px;color:#26343c;font-size:13px;min-width:0}.v2-header{display:flex;align-items:center;justify-content:space-between;gap:12px;padding:20px 0 16px}.v2-header h2{display:flex;align-items:center;gap:8px;margin:0;font-size:17px;font-weight:650}.v2-header p{display:flex;flex-wrap:wrap;gap:14px;color:#778890;font-size:11px;margin:6px 0 0}.v2-refresh{display:flex;align-items:center;gap:12px}.v2-refresh label{display:flex;align-items:center;gap:5px;white-space:nowrap;font-size:12px}.v2-panel button{padding:6px 9px;border:1px solid #dbe3e6;background:#fff;border-radius:5px;cursor:pointer}.v2-panel button:disabled{opacity:.5;cursor:wait}.v2-panel svg{width:16px;height:16px}.v2-controls{display:flex;flex-wrap:wrap;gap:10px;align-items:center;padding:12px 0;border-block:1px solid #e1e8eb}.v2-segments{display:inline-flex;gap:3px;background:#f1f5f6;padding:3px;border-radius:6px}.v2-segments button{border:0;background:transparent;font-size:12px;white-space:nowrap}.v2-segments button.active{background:white;color:#0c8176;box-shadow:0 1px 3px #18242c14}.v2-controls select{font:inherit;max-width:100%;padding:7px 9px;border:1px solid #dbe3e6;border-radius:5px;background:white}.v2-reset{color:#788991}.v2-kpis{display:grid;grid-template-columns:repeat(5,minmax(0,1fr));padding:24px 0;gap:12px}.v2-kpis>div{border-right:1px solid #e1e8eb;padding:0 12px}.v2-kpis>div:first-child{padding-left:0}.v2-kpis>div:last-child{border:0}.v2-kpis span{display:block;font-size:11px;color:#7a8a92}.v2-kpis strong{display:block;font-size:23px;font-weight:600;margin:5px 0}.v2-kpis small{display:block;font-size:10px;color:#8a979e}.good{color:#098a70}.bad{color:#c65459}.v2-visual{border-block:1px solid #e1e8eb;margin-bottom:22px}.v2-visual :deep(section){border-radius:0!important;box-shadow:none!important;padding:20px 0!important;--tw-ring-shadow:0 0 #0000}.v2-visual :deep(.matrix-scroll){border-radius:4px;max-height:420px}.v2-breakdown{padding-top:2px}.v2-table-scroll{overflow:auto;margin-top:12px}table{border-collapse:collapse;width:100%;min-width:680px;text-align:left;font-size:12px}th{font-weight:500;color:#829198;background:#f5f8f9}th,td{padding:12px;border-bottom:1px solid #e6ecee}td{overflow-wrap:anywhere}td ul{padding-left:16px;white-space:normal;max-width:100%;margin:0}td li{padding:5px 0}.v2-alert,.v2-delay{color:#a66b27;background:#fff8e9;padding:10px 12px;margin:10px 0;font-size:12px}.v2-alert{display:flex;justify-content:space-between}.v2-backfill{padding:12px;background:#f0f6ff;color:#5377ac;font-size:12px}.v2-backfill progress{display:block;width:100%;margin-top:8px;accent-color:#5489d8}.v2-empty{padding:30px;text-align:center;color:#87969c}.v2-panel :deep(.select-trigger){border:1px solid #dbe3e6;background:white;border-radius:5px}.v2-panel :deep(.select-icon){display:inline-flex}input{accent-color:#0d9488}@media(max-width:640px){.v2-header{align-items:flex-start}.v2-refresh{flex-wrap:wrap;justify-content:flex-end;gap:8px}.v2-kpis{grid-template-columns:repeat(2,minmax(0,1fr));gap:18px}.v2-kpis>div{padding-left:0}.v2-kpis>div:nth-child(2n){border:0}.v2-kpis strong{font-size:21px}.v2-visual{overflow:hidden}.v2-header p span{display:block}.v2-refresh label{font-size:11px}.v2-controls{gap:8px}}
</style>
<style scoped>
@media (max-width: 640px) {
  .v2-visual :deep(.matrix-table) { min-width: 850px !important; }
  .v2-visual :deep(.matrix-row--with-tps) { grid-template-columns: 160px 64px 72px 72px 64px minmax(320px, 1fr); }
}
</style>
