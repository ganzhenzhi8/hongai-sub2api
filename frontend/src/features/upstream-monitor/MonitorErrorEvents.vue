<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { getErrorEvents, type ErrorEvent } from './managementApi'
import { errorEntities } from './errorEvents'
const { t } = useI18n()
const view = ref<'group' | 'account'>('group')
const range = ref('90m')
const start = ref('')
const end = ref('')
const events = ref<ErrorEvent[]>([])
const loading = ref(false)
const error = ref('')
const truncated = ref(false)
const expanded = ref<number | null>(null)
let request: AbortController | undefined
let sequence = 0
const rows = computed(() => errorEntities(events.value, view.value))
function localInput(time: Date) { return new Date(time.getTime() - time.getTimezoneOffset() * 60000).toISOString().slice(0,16) }
async function load() {
  request?.abort(); request = new AbortController(); const current = ++sequence
  loading.value = true; error.value = ''; expanded.value = null
  try {
    const finish = range.value === 'custom' ? new Date(end.value) : new Date()
    const begin = range.value === 'custom' ? new Date(start.value) : range.value === 'today' ? new Date(new Date().setHours(0,0,0,0)) : new Date(finish.getTime() - ({'90m':90*60000,'24h':86400000,'7d':7*86400000}[range.value] || 90*60000))
    if (!Number.isFinite(begin.getTime()) || !Number.isFinite(finish.getTime()) || begin >= finish || finish.getTime()-begin.getTime()>31*86400000) throw new Error('请选择有效时间段，最长31天')
    const result = await getErrorEvents(begin.toISOString(), finish.toISOString(), request.signal)
    if (current !== sequence) return
    events.value = result.items; truncated.value = result.truncated
  } catch (e) { if (current === sequence && !request.signal.aborted) { events.value = []; error.value = e instanceof Error ? e.message : '错误统计加载失败' } }
  finally { if (current === sequence) loading.value = false }
}
watch(range, value => { if (value === 'custom') { const now = new Date(); end.value = localInput(now); start.value = localInput(new Date(now.getTime()-90*60000)) } else void load() }, { immediate: true })
watch(view, () => { expanded.value = null })
onBeforeUnmount(() => { sequence++; request?.abort() })
</script>
<template>
  <section class="mt-5 border-t border-gray-200 pt-4 dark:border-dark-700">
    <div class="flex flex-wrap items-center gap-2">
      <h3 class="mr-2 text-sm font-semibold">分组 / 账号报错</h3>
      <div class="v2-segments" role="group" aria-label="报错维度"><button :class="{active:view==='group'}" @click="view='group'">分组</button><button :class="{active:view==='account'}" @click="view='account'">账号</button></div>
      <select v-model="range" aria-label="报错时间段"><option value="90m">最近90分钟</option><option value="today">今天</option><option value="24h">最近24小时</option><option value="7d">最近7天</option><option value="custom">自定义时间</option></select>
      <template v-if="range==='custom'"><input v-model="start" type="datetime-local" aria-label="开始时间" /><input v-model="end" type="datetime-local" aria-label="结束时间" /></template>
      <button :disabled="loading" aria-label="查询报错" title="查询报错" @click="load"><Icon name="refresh" /></button>
    </div>
    <p class="mt-2 text-xs text-gray-500">已配置监控分组的客户请求最终失败记录；此处独立选择时间，不跟随上方平台或模型筛选。同一请求去重，不包含主动探测和重试后成功的上游尝试。</p>
    <div v-if="error" role="alert" class="mt-2 text-sm text-red-600">{{ error }}</div>
    <div v-if="truncated" role="status" class="mt-2 text-sm text-amber-600">明细过多，当前结果不完整，请缩短时间段。</div>
    <div v-if="loading" class="py-6 text-center text-sm text-gray-500">正在统计…</div>
    <div v-else class="v2-table-scroll"><table><thead><tr><th>{{ view === 'group' ? '分组' : '账号' }}</th><th>报错次数</th><th>详情</th></tr></thead><tbody><template v-for="row in rows" :key="row.id"><tr><td>{{ row.name }} <small>#{{ row.id }}</small></td><td>{{ row.count }}</td><td><button :aria-label="`${row.name}报错详情`" :aria-expanded="expanded===row.id" @click="expanded=expanded===row.id?null:row.id"><Icon :name="expanded===row.id?'chevronUp':'chevronDown'" /></button></td></tr><tr v-if="expanded===row.id"><td colspan="3"><table><thead><tr><th>分类 / 模型</th><th>HTTP / 上游</th><th>原因</th><th>次数</th></tr></thead><tbody><tr v-for="(detail,index) in row.details" :key="index"><td>{{ t(`channelMonitorV2.errorCategories.${detail.category}`) }} / {{ detail.model }}<small class="block">{{ view==='group' ? detail.account_name : detail.group_name }}</small></td><td>{{ detail.status_code }} / {{ detail.upstream_status_code || '—' }}</td><td>{{ detail.message }}</td><td>{{ detail.count }}</td></tr></tbody></table></td></tr></template><tr v-if="!rows.length && !error"><td colspan="3" class="v2-empty">该时间段没有最终失败记录</td></tr></tbody></table></div>
  </section>
</template>
<style scoped>
select,input{max-width:100%;border:1px solid #dbe3e6;border-radius:5px;padding:6px;background:#fff;font:inherit}.v2-table-scroll{overflow:auto;margin-top:12px}table{width:100%;min-width:640px;text-align:left;border-collapse:collapse;font-size:12px}th,td{padding:10px;border-bottom:1px solid #e6ecee;overflow-wrap:anywhere}th{background:#f5f8f9;color:#829198;font-weight:500}.v2-empty{padding:24px;text-align:center;color:#87969c}.v2-segments{display:flex;gap:3px}.active{color:#0c8176}td small{color:#829198}td table{table-layout:fixed}td table th:first-child{width:24%}td table th:nth-child(2){width:15%}td table th:last-child{width:10%}
</style>
