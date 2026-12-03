<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { Chart as ChartJS, CategoryScale, LinearScale, PointElement, LineElement, Tooltip, Legend } from 'chart.js'
import { Line } from 'vue-chartjs'
import Icon from '@/components/icons/Icon.vue'
import MatrixHoverTooltip from '@/features/channel-monitor-v2/MatrixHoverTooltip.vue'
import { getDisplayOrder, getUpstreamProbeDashboard, inDisplayOrder, type ProbeBucket, type ProbeDashboard } from './managementApi'
import { alignProbeRows, probeHealth, probeSlots, probeSummary, preferTrafficRows, preferTrafficErrors } from './probeDashboard'
ChartJS.register(CategoryScale, LinearScale, PointElement, LineElement, Tooltip, Legend)
const props = withDefaults(defineProps<{ active?: boolean }>(), { active: true })
const emit = defineEmits<{ 'edit-monitor': [id: number]; 'remove-monitor': [id: number]; 'edit-account': [id: number]; manage: []; create: [] }>()

const range = ref('90m')
const customStart = ref('')
const customEnd = ref('')
const provider = ref('')
const account = ref('')
const model = ref('')
const view = ref<'pulse' | 'line'>('pulse')
const chartMetric = ref<'success' | 'duration'>('success')
const data = ref<ProbeDashboard | null>(null)
const source = ref<'auto'|'real'|'probe'>('auto')
const order = ref<number[]>([])
const loading = ref(false)
const failure = ref('')
const autoRefresh = ref(true)
const expanded = ref<string | null>(null)
const tooltip = ref<InstanceType<typeof MatrixHoverTooltip> | null>(null)
let request: AbortController | undefined
let sequence = 0
let timer: ReturnType<typeof setTimeout> | undefined
let disposed = false
let inactive = props.active === false
let lastRefreshAt = 0
const items = computed(() => {
  const selected = source.value==='auto' ? (data.value ? preferTrafficRows(data.value) : []) : source.value==='real' ? (data.value?.local_items || []) : (data.value?.items || [])
  // Probe rows do not include account_id. Keep binding identity from the local
  // roster even when that account has no real traffic in the selected bucket.
  const local = new Map((data.value?.local_items || []).map(row => [row.id, row]))
  return selected.map(row => { const linked = local.get(row.id); return linked?.account_id ? {...row,account_id:linked.account_id,name:linked.name} : row })
})
const accountItems = computed(() => [...new Map(items.value.map(row=>[row.id,row])).values()])
const sourceLabel = computed(()=>source.value==='auto'?'自动监控':source.value==='real'?'真实调用':'补充探测')
const providers = computed(() => [...new Set(items.value.map(row => row.provider))])
const models = computed(() => [...new Set(items.value.map(row => row.model))])
const rows = computed(() => inDisplayOrder(items.value.filter(row => (!provider.value || row.provider === provider.value) && (!account.value || row.id === Number(account.value)) && (!model.value || row.model === model.value)), order.value, row => row.id))
const summary = computed(() => probeSummary(rows.value))
const starts = computed(() => data.value ? probeSlots(source.value==='real'&&data.value.local_start ? {...data.value,start:data.value.local_start}:data.value) : [])
const aligned = computed(() => alignProbeRows(rows.value, starts.value))
const errorRows = computed(() => rows.value.map(row => ({ row, key:`${row.id}:${row.model}`, details: source.value==='auto' && data.value ? preferTrafficErrors(data.value,row) : (source.value==='real' ? data.value?.local_errors||[] : data.value?.errors||[]).filter(error => error.monitor_id === row.id && error.model===row.model), count: row.metric.total - row.metric.success })).filter(row => row.count).sort((a, b) => b.count - a.count))
const colors = ['#129f87','#db6b50','#418ed1','#d5a81d','#7e6bba','#4f9ca4']
const chartData = computed(() => ({ labels: starts.value.map(time), datasets: aligned.value.map((entry, index) => ({
  label: entry.row.name, borderColor: colors[index % colors.length], borderWidth: 2, pointRadius: 0, pointHitRadius: 8, spanGaps: false,
  data: entry.slots.map(slot => !slot.bucket?.total ? null : chartMetric.value === 'duration' ? slot.bucket.avg_ms : 100 * slot.bucket.success / slot.bucket.total),
})) }))
const chartOptions = computed(() => ({ responsive: true, maintainAspectRatio: false, animation: false as const, interaction: {mode: 'index' as const, intersect: false}, scales: { x: {ticks: {maxTicksLimit: 8}}, y: chartMetric.value === 'success' ? {min: 0, max: 100, title: {display:true,text:'成功率 %'}} : {min:0,title:{display:true,text:'响应耗时 ms'}} }, plugins: {legend: {display: true, position:'bottom' as const}} }))
function ms(value: number | null | undefined) { return value == null ? '—' : `${(value / 1000).toFixed(1)}s` }
function percent(success: number, total: number) { return total ? `${(100 * success / total).toFixed(1)}%` : '—' }
function speed(value: number | null | undefined) { return value == null ? '—' : value.toFixed(1) }
function cache(value: number | null | undefined) { return value == null ? '—' : `${(value * 100).toFixed(1)}%` }
function time(value: string) { return new Date(value).toLocaleString('zh-CN', { month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',hour12:false }) }
function localInput(date: Date) { return new Date(date.getTime() - date.getTimezoneOffset()*60000).toISOString().slice(0,16) }
function schedule() { clearTimeout(timer); if (!disposed && !inactive && autoRefresh.value && range.value !== 'custom') timer = setTimeout(load, 180000) }
async function load() {
  if (disposed || inactive) return
  clearTimeout(timer); request?.abort(); const current = ++sequence; const controller = new AbortController(); request = controller
  loading.value = true; failure.value = ''; tooltip.value?.hide()
  try {
    const end = range.value === 'custom' ? new Date(customEnd.value) : new Date()
    const start = range.value === 'custom' ? new Date(customStart.value) : range.value === 'today' ? new Date(new Date().setHours(0,0,0,0)) : new Date(end.getTime() - ({'90m':90*60000,'24h':86400000,'7d':7*86400000,'30d':30*86400000}[range.value] || 90*60000))
    if (!Number.isFinite(start.getTime()) || !Number.isFinite(end.getTime()) || start >= end || end.getTime()-start.getTime()>30*86400000) throw new Error('请选择有效时间段，最长30天')
    const [result, sorting] = await Promise.all([getUpstreamProbeDashboard(start.toISOString(), end.toISOString(), controller.signal), getDisplayOrder()])
    if (disposed || controller.signal.aborted || current !== sequence) return
    data.value = result; order.value = sorting.monitor_ids; lastRefreshAt = Date.now()
  } catch (error) { if (current === sequence && !controller.signal.aborted) failure.value = error instanceof Error ? error.message : '上游监控加载失败' }
  finally { if (current === sequence && !disposed) { loading.value = false; schedule() } }
}
function showTooltip(event: MouseEvent | FocusEvent, name: string, model: string, start: string, bucket?: ProbeBucket) {
  const target = event.currentTarget as HTMLElement
  const end = new Date(Date.parse(start) + (data.value?.bucket_seconds || 180) * 1000).toISOString()
  const label = source.value==='auto' ? (bucket?.data_source==='real_usage'?'真实调用':'补充探测') : sourceLabel.value
  const lines = [name, model, `${time(start)} - ${time(end)}`, ...(bucket?.total ? [`${label} ${bucket.total} 次 · 成功 ${bucket.success} 次`, `成功率 ${percent(bucket.success,bucket.total)}`, `首 Token AVG ${ms(bucket.first_token_avg_ms)} · P50 ${ms(bucket.first_token_p50_ms)} · P90 ${ms(bucket.first_token_p90_ms)}`, `每秒 Token ${speed(bucket.tokens_per_second)}`, `缓存率 ${cache(bucket.cache_rate)}`, `错误率 ${percent(bucket.total-bucket.success,bucket.total)}`, `RPM ${(bucket.total / ((data.value?.bucket_seconds || 180) / 60)).toFixed(1)}`, `请求时长 AVG ${ms(bucket.avg_ms)} · P50 ${ms(bucket.p50_ms)} · P90 ${ms(bucket.p90_ms)}`] : ['该区间没有当前来源记录'])]
  tooltip.value?.show(target, lines)
}
watch(range, value => { if (value === 'custom') { const end = new Date(); customEnd.value=localInput(end); customStart.value=localInput(new Date(end.getTime()-90*60000)); clearTimeout(timer) } else void load() }, {immediate:true})
watch(autoRefresh,schedule)
watch([provider,account,model,view,source],()=>tooltip.value?.hide())
onBeforeUnmount(() => { disposed = true; sequence++; request?.abort(); clearTimeout(timer) })
watch(() => props.active, active => {
  if (active === false) { inactive = true; sequence++; request?.abort(); clearTimeout(timer); loading.value = false; tooltip.value?.hide(); return }
  inactive = false
  if (loading.value) return
  if (!data.value || (range.value !== 'custom' && Date.now() - lastRefreshAt >= 180000)) void load()
  else schedule()
})
</script>
<template>
  <section class="probe-board" data-testid="upstream-dashboard" :aria-busy="loading">
    <header class="board-header"><div><h2><Icon name="chart" />上游账号监控</h2><p>真实调用优先 · 无流量时补充探测 · 仅管理员<span v-if="data">更新至 {{ time(data.end) }}</span></p></div><div class="refresh"><label><input v-model="autoRefresh" type="checkbox" />自动刷新</label><button title="刷新上游监控" aria-label="刷新上游监控" :disabled="loading" @click="load"><Icon name="refresh" /></button><button class="manage-button" @click="emit('manage')"><Icon name="cog" />监控管理</button><button class="add-button" @click="emit('create')"><Icon name="plus" />添加上游</button></div></header>
    <div v-if="failure" role="alert" class="alert">{{ failure }}<span v-if="data"> · 下方保留上次数据</span></div>
    <p v-if="source==='auto'" class="mb-3 text-xs text-gray-500">自动：同账号、同模型最近3分钟有真实调用就不额外探测；无记录时补充探测。每个3分钟色块优先显示真实记录，独立监控显示探测。灰色表示无数据，不代表成功或失败。停止调度不影响监控探测，探测结果不会自动开启客户转发；关闭监控才会停止此监控的探测。<span v-if="data?.local_start && data.local_start!==data.start">真实调用最多查看最近24小时，更早区间仅显示已有探测记录。</span></p>
    <p v-if="source==='real'" class="mb-3 text-xs text-gray-500">只显示已绑定本站账号的监控。独立监控请切到“补充探测”；真实调用与探测分别统计，均按3分钟汇总。<span v-if="data?.local_start && data.local_start!==data.start">真实调用范围：{{ time(data.local_start) }} 至 {{ time(data.end) }}（最多24小时）。</span></p>
    <div class="controls"><div class="segments" role="group" aria-label="监控数据来源"><button :class="{active:source==='auto'}" @click="source='auto'">自动（记录优先）</button><button :class="{active:source==='real'}" @click="source='real'">真实调用</button><button :class="{active:source==='probe'}" @click="source='probe'">补充探测</button></div>
      <select v-model="range" aria-label="上游时间段"><option value="90m">90分钟</option><option value="today">今天</option><option value="24h">24小时</option><option value="7d">7天</option><option value="30d">30天</option><option value="custom">自定义</option></select>
      <template v-if="range==='custom'"><input v-model="customStart" type="datetime-local" aria-label="上游开始时间" /><input v-model="customEnd" type="datetime-local" aria-label="上游结束时间" /><button :disabled="loading" @click="load">查询</button></template>
      <select v-model="provider" aria-label="上游平台"><option value="">全部平台</option><option v-for="item in providers" :key="item">{{ item }}</option></select>
      <select v-model="account" aria-label="上游账号"><option value="">全部账号</option><option v-for="item in accountItems" :key="item.id" :value="String(item.id)">{{ item.name }}</option></select>
      <select v-model="model" aria-label="上游模型"><option value="">全部模型</option><option v-for="item in models" :key="item">{{ item }}</option></select>
      <button @click="provider=''; account=''; model=''">重置</button>
      <div class="segments" role="group" aria-label="上游图表"><button :class="{active:view==='pulse'}" @click="view='pulse'">色块矩阵</button><button :class="{active:view==='line'}" @click="view='line'">折线图</button></div>
    </div>
    <div class="kpis"><div><span>成功率</span><strong>{{ percent(summary.success,summary.total) }}</strong><small>慢响应仍计为成功</small></div><div><span>平均响应耗时</span><strong>{{ ms(summary.average) }}</strong><small>完整响应，不代表首 Token</small></div><div><span>{{ sourceLabel }}次数</span><strong>{{ summary.total }}</strong><small>当前时间与筛选范围</small></div><div><span>失败次数</span><strong>{{ summary.failures }}</strong><small>失败与错误状态</small></div><div><span>监控账号</span><strong>{{ rows.length }}</strong><small>启用 {{ rows.filter(row=>row.enabled).length }} 个</small></div></div>
    <div class="visual">
      <div class="visual-heading"><h3><Icon name="grid" />可用性趋势</h3><span>{{ data ? data.bucket_seconds/60 : 3 }} 分钟汇总</span></div>
      <div v-if="loading && !data" class="empty">正在加载上游探测历史…</div>
      <div v-else-if="view==='pulse'" class="matrix-scroll" @scroll.passive="tooltip?.hide()">
        <div class="probe-matrix">
          <div class="probe-row matrix-head"><span>上游账号 / 模型</span><span>成功率</span><span>首 TOKEN</span><span>每秒 TOKEN</span><span>缓存率</span><span class="axis"><i>{{ data ? time(data.start) : '' }}</i><i>{{ data ? time(data.end) : '' }}</i></span><span>管理</span></div>
          <div v-for="entry in aligned" :key="`${entry.row.id}:${entry.row.model}`" class="probe-row" :aria-label="`${entry.row.name} · ${entry.row.model}`">
            <div class="row-name"><i :class="['dot',probeHealth(entry.row.metric)]"></i><div class="row-identity"><strong :title="entry.row.name">{{ entry.row.name }}</strong><div class="row-meta"><span class="row-model" :title="entry.row.model">{{ entry.row.model }}</span><span class="source-badge" :class="entry.row.account_id ? 'source-local' : 'source-independent'" :title="entry.row.account_id ? '本站账号 · 真实记录优先，无流量时补充探测' : '独立上游 · 主动探测'">{{ entry.row.account_id ? '本站账号' : '独立上游' }}</span><em v-if="!entry.row.enabled">已关闭</em></div></div></div>
            <span>{{ percent(entry.row.metric.success,entry.row.metric.total) }}</span><span>{{ ms(entry.row.metric.first_token_p50_ms) }}</span><span>{{ speed(entry.row.metric.tokens_per_second) }}</span><span>{{ cache(entry.row.metric.cache_rate) }}</span>
            <div class="pulse-track" :style="{gridTemplateColumns:`repeat(${Math.max(1,starts.length)}, minmax(0,1fr))`}"><span v-for="slot in entry.slots" :key="slot.start" tabindex="0" role="img" :aria-label="`${entry.row.name} ${entry.row.model} ${time(slot.start)}`" :class="['pulse-cell',slot.bucket ? probeHealth(slot.bucket) : 'unknown']" @mouseenter="showTooltip($event,entry.row.name,entry.row.model,slot.start,slot.bucket)" @focus="showTooltip($event,entry.row.name,entry.row.model,slot.start,slot.bucket)" @mouseleave="tooltip?.hide()" @blur="tooltip?.hide()"></span></div>
            <div class="row-actions"><button :aria-label="`编辑 ${entry.row.name} 的监控`" @click="emit('edit-monitor',entry.row.id)">编辑</button><details class="row-more"><summary :aria-label="`${entry.row.name} 更多操作`">···</summary><div class="row-menu"><button @click="emit('edit-monitor',entry.row.id)">编辑连接 / 换绑账号</button><button v-if="entry.row.account_id" @click="emit('edit-account',entry.row.id)">修改正式账号</button><button class="remove-action" @click="emit('remove-monitor',entry.row.id)">移除监控</button></div></details></div>
          </div>
          <div v-if="!rows.length" class="empty">没有符合筛选条件的上游监控</div>
        </div>
      </div>
      <template v-else><div class="segments chart-metric"><button :class="{active:chartMetric==='success'}" @click="chartMetric='success'">成功率</button><button :class="{active:chartMetric==='duration'}" @click="chartMetric='duration'">响应耗时</button></div><div class="chart" v-if="rows.length"><Line :data="chartData" :options="chartOptions" /></div><div v-else class="empty">没有符合筛选条件的上游监控</div></template>
      <div class="legend"><span><i class="dot healthy"></i>正常</span><span><i class="dot warning"></i>有失败或慢响应</span><span><i class="dot critical"></i>成功率低于80%</span><span><i class="dot unknown"></i>该区间无记录</span></div>
    </div>
    <section class="errors"><h3>错误原因</h3><p>真实调用取已落库用量与上游错误记录；重试中间过程不等同最终请求。自动页按色块选择记录或探测；“真实调用”专页始终不混入探测。真实调用最多查看最近24小时，旧探测历史保留。</p><div v-if="data?.errors_truncated" class="alert">错误明细过多，部分原因未列出；失败总数仍完整，请缩短时间段。</div><div class="table-scroll"><table><thead><tr><th>上游账号</th><th>失败次数</th><th>详情</th></tr></thead><tbody><template v-for="entry in errorRows" :key="`${entry.row.id}:${entry.row.model}`"><tr><td>{{ entry.row.name }}</td><td>{{ entry.count }}</td><td><button :aria-expanded="expanded===entry.key" :aria-label="`${entry.row.name}探测错误详情`" @click="expanded=expanded===entry.key?null:entry.key"><Icon :name="expanded===entry.key?'chevronUp':'chevronDown'" /></button></td></tr><tr v-if="expanded===entry.key"><td colspan="3"><ul><li v-for="(detail,index) in entry.details" :key="index"><span>{{ detail.model }} · {{ detail.status==='failed'?'检测失败':'请求错误' }} · {{ detail.message || '未记录原因' }}</span><b>{{ detail.count }} 次</b></li></ul></td></tr></template><tr v-if="!errorRows.length"><td colspan="3" class="empty">当前来源在该时间段没有失败记录</td></tr></tbody></table></div></section>
    <MatrixHoverTooltip ref="tooltip" />
  </section>
</template>
<style scoped>
.probe-board{min-width:0;color:#26343c;font-size:13px}.board-header{display:flex;align-items:center;justify-content:space-between;gap:12px;padding:18px 0}.board-header h2{display:flex;align-items:center;gap:8px;margin:0;font-size:17px}.board-header p{display:flex;gap:16px;flex-wrap:wrap;font-size:11px;color:#778890;margin:6px 0 0}.refresh{display:flex;gap:10px;align-items:center}.refresh label{display:flex;gap:5px;align-items:center;white-space:nowrap;font-size:12px}.probe-board button,.probe-board select,.controls input{padding:6px 9px;border:1px solid #dbe3e6;background:#fff;border-radius:5px;font:inherit;max-width:100%}.probe-board button:disabled{opacity:.5}.probe-board svg{width:16px;height:16px}.controls{display:flex;gap:8px;flex-wrap:wrap;align-items:center;border-block:1px solid #e1e8eb;padding:12px 0}.controls select{max-width:220px}.segments{display:inline-flex;gap:3px;padding:3px;background:#f1f5f6;border-radius:6px}.segments button{border:0;background:transparent;font-size:12px}.segments button.active{background:#fff;color:#0c8176;box-shadow:0 1px 3px #18242c14}.kpis{display:grid;grid-template-columns:repeat(5,minmax(0,1fr));padding:24px 0;gap:12px}.kpis>div{border-right:1px solid #e1e8eb;padding:0 12px}.kpis>div:first-child{padding-left:0}.kpis>div:last-child{border:0}.kpis span,.kpis small{display:block;color:#7a8a92;font-size:11px}.kpis strong{display:block;font-size:23px;margin:5px 0}.visual{border-block:1px solid #e1e8eb;padding:18px 0;margin-bottom:20px}.visual-heading{display:flex;justify-content:space-between;gap:12px;align-items:center;margin-bottom:16px}.visual-heading h3{display:flex;gap:8px;align-items:center;margin:0;font-size:14px}.visual-heading>span{color:#7a8a92;font-size:11px}.matrix-scroll{overflow:auto;max-height:420px}.probe-matrix{min-width:960px}.probe-row{display:grid;grid-template-columns:220px 80px 80px 80px 70px minmax(360px,1fr);align-items:center;gap:12px;min-height:44px;border-bottom:1px solid #edf0f1;padding:6px 8px}.matrix-head{position:sticky;top:0;background:#f5f8f9;color:#829198;font-size:11px;z-index:1}.axis{display:flex;justify-content:space-between;gap:10px}.axis i{font-style:normal}.row-name{display:flex;align-items:center;gap:7px;min-width:0}.row-name strong{font-size:12px;overflow:hidden;text-overflow:ellipsis}.row-name small{display:block;font-weight:400;color:#7a8a92;font-size:10px;overflow-wrap:anywhere}.row-name em{font-style:normal}.dot{display:inline-block;width:7px;height:7px;border-radius:50%;flex-shrink:0}.healthy{background:#1bbf69}.warning{background:#efb830}.critical{background:#ef6672}.unknown{background:#c9d0d7}.pulse-track{display:grid;gap:2px;height:16px}.pulse-cell{display:block;height:16px;min-width:0;border-radius:2px;outline-offset:2px}.legend{display:flex;flex-wrap:wrap;gap:16px;margin-top:16px;font-size:11px;color:#7a8a92}.legend span{display:flex;align-items:center;gap:5px}.chart{height:320px;max-width:100%}.chart-metric{margin-bottom:12px}.errors h3{font-size:14px;margin:0}.errors p{color:#7a8a92;font-size:11px}.table-scroll{overflow:auto}table{width:100%;min-width:560px;border-collapse:collapse;text-align:left;font-size:12px}th,td{padding:12px;border-bottom:1px solid #e6ecee}th{font-weight:500;color:#829198;background:#f5f8f9}td ul{margin:0;padding:0;list-style:none}td li{display:flex;gap:16px;justify-content:space-between;padding:7px 0;overflow-wrap:anywhere}td li b{white-space:nowrap}.empty{padding:30px;text-align:center;color:#87969c}.alert{color:#a66b27;background:#fff8e9;padding:10px;margin:10px 0}input{accent-color:#0d9488}@media(max-width:640px){.kpis{grid-template-columns:repeat(2,minmax(0,1fr));gap:16px}.kpis>div{padding:0;border:0}.kpis strong{font-size:21px}.board-header{align-items:flex-start}.refresh{flex-wrap:wrap;justify-content:flex-end}.controls select{max-width:100%}.board-header p{gap:5px}.row-name strong{font-size:11px}}
</style>
<style scoped>
.probe-board{--monitor-bg:#fff;--monitor-soft:#f5f8fa;--monitor-line:#e5ebef;--monitor-muted:#71818d;color:#253542}.board-header{padding-top:6px}.refresh button{display:inline-flex;align-items:center;gap:6px;border-radius:9px;padding:8px 10px}.refresh .add-button{background:#0d9488;border-color:#0d9488;color:white}.refresh .manage-button{color:#0f766e}.kpis>div{padding:16px!important;background:var(--monitor-soft);border:1px solid var(--monitor-line)!important;border-radius:14px}.kpis{padding:20px 0}.visual{padding:20px 16px;border:1px solid var(--monitor-line);border-radius:16px;background:var(--monitor-bg)}.probe-matrix{min-width:1160px;padding-bottom:84px}.probe-row{grid-template-columns:210px 70px 80px 85px 70px minmax(360px,1fr) 90px;min-height:68px}.matrix-head{min-height:38px;background:var(--monitor-soft)}.source-badge{display:inline-block;margin-top:5px;padding:2px 6px;border-radius:5px;font-size:10px;font-weight:500}.source-local{color:#13736b;background:#e8f8f3}.source-independent{color:#6a58a4;background:#f2edfc}.row-actions{display:flex;align-items:center;gap:5px}.row-actions>button{color:#0f766e;border:0;background:#edf8f5;font-size:11px;border-radius:7px}.row-more{position:relative}.row-more summary{cursor:pointer;list-style:none;padding:3px 6px;font-size:17px;line-height:20px;border-radius:6px}.row-more summary::-webkit-details-marker{display:none}.row-more[open]{z-index:3}.row-menu{position:absolute;right:0;top:30px;display:grid;min-width:168px;padding:5px;background:var(--monitor-bg);border:1px solid var(--monitor-line);border-radius:10px;box-shadow:0 8px 24px #15293c20}.row-menu button{text-align:left;border:0;padding:9px;font-size:12px;background:transparent}.row-menu button:hover{background:var(--monitor-soft)}.row-menu .remove-action{color:#dc5262}.errors{border:1px solid var(--monitor-line);border-radius:16px;padding:18px}.errors th,.matrix-head{background:var(--monitor-soft)}.controls{border-color:var(--monitor-line)}.dark .probe-board{--monitor-bg:#182231;--monitor-soft:#1d2a3b;--monitor-line:#2c3a4c;--monitor-muted:#9baab8;color:#dce6ed}.dark .probe-board button,.dark .probe-board select,.dark .controls input{background:var(--monitor-bg);border-color:var(--monitor-line);color:#c9d7e2}.dark .refresh .add-button{background:#0f766e;color:#fff}.dark .segments{background:var(--monitor-soft)}.dark .segments button.active{color:#72d9c5;background:#28413f}.dark .probe-row,.dark td,.dark th{border-color:var(--monitor-line)}.dark .source-local{color:#75d7c6;background:#183e3b}.dark .source-independent{color:#c4b5fd;background:#302a48}.dark .row-actions>button{color:#75d7c6;background:#183e3b}.dark .row-menu .remove-action{color:#f58b9b}@media(max-width:640px){.board-header{flex-wrap:wrap}.refresh{justify-content:flex-start}.visual,.errors{padding:14px 10px}.kpis>div{padding:12px!important}.refresh label{font-size:11px}}
</style>
<style scoped>
.board-header{padding:4px 0 10px}.controls{padding:8px 0}.kpis{gap:10px;padding:12px 0}.kpis>div{padding:10px 12px!important;border-radius:8px}.kpis strong{font-size:20px;margin:2px 0}.kpis small{line-height:1.3}.visual{padding:12px;margin-bottom:14px;border-radius:8px}.visual-heading{margin-bottom:10px}.matrix-scroll{max-height:clamp(440px,62vh,760px);scrollbar-gutter:stable}.probe-matrix{min-width:1080px;padding-bottom:0}.probe-row{grid-template-columns:224px 64px 70px 76px 62px minmax(320px,1fr) 80px;gap:10px;min-height:48px;padding:5px 8px;position:relative}.probe-row:not(.matrix-head):hover,.probe-row:not(.matrix-head):focus-within{background:#f0faf7;box-shadow:inset 0 0 0 1px #71bbaa;border-radius:4px}.matrix-head{position:sticky;min-height:32px}.row-name{gap:8px}.row-identity{min-width:0;flex:1}.row-name strong{display:block;font-size:13px;font-weight:700;line-height:18px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;color:#172e3b}.row-meta{display:flex;align-items:center;gap:6px;min-width:0;line-height:16px}.row-model{min-width:0;max-width:145px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;color:var(--monitor-muted);font-size:10px}.source-badge{flex-shrink:0;margin:0;padding:0 4px;font-size:9px;line-height:15px;border-radius:3px}.row-meta em{font-size:9px;color:#a16b32;font-style:normal;white-space:nowrap}.pulse-track,.pulse-cell{height:14px}.pulse-cell:hover,.pulse-cell:focus-visible{outline:2px solid #166b60;outline-offset:1px}.row-actions>button{padding:4px 7px}.legend{margin-top:10px;gap:12px}.errors{border-radius:8px}.dark .probe-row:not(.matrix-head):hover,.dark .probe-row:not(.matrix-head):focus-within{background:#183731;box-shadow:inset 0 0 0 1px #3b8f7e}.dark .row-name strong{color:#edf5f6}.dark .pulse-cell:hover,.dark .pulse-cell:focus-visible{outline-color:#a3ecdc}@media(max-width:640px){.matrix-scroll{max-height:480px}.kpis{gap:8px}.kpis>div{padding:8px 10px!important}.kpis strong{font-size:19px}.visual{padding:10px 8px}.row-name strong{font-size:13px}}
</style>
