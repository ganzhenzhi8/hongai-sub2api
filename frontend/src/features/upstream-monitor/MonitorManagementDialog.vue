<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Toggle from '@/components/common/Toggle.vue'
import { adminAPI } from '@/api/admin'
import { getConfig, updateConfig, type MonitorConfig, type MonitorConfigScope } from '@/api/channelMonitorV2'
import type { ChannelMonitor } from '@/api/admin/channelMonitor'
import type { AdminGroup } from '@/types'
import { extractApiErrorMessage } from '@/utils/apiError'
import Icon from '@/components/icons/Icon.vue'
import { VueDraggable } from 'vue-draggable-plus'
import { getDisplayOrder, saveDisplayOrder, inDisplayOrder } from './managementApi'

const props = withDefaults(defineProps<{ show: boolean; scope?: 'groups' | 'accounts'; configScope?: MonitorConfigScope }>(), { configScope: 'site' })
const emit = defineEmits<{ close: []; changed: []; create: []; edit: [id: number]; remove: [id: number]; 'edit-account': [id: number] }>()
const { t } = useI18n()
const tab = ref<'groups' | 'accounts'>('groups')
const search = ref('')
const loading = ref(false)
const busy = ref(false)
const error = ref('')
const config = ref<MonitorConfig | null>(null)
const groups = ref<AdminGroup[]>([])
const monitors = ref<ChannelMonitor[]>([])
const sorting = ref(false)
const sortRows = ref<Array<{id: number; name: string}>>([])
const modelDrafts = ref<Record<number, string>>({})
let sequence = 0
const visibleGroups = computed(() => groups.value.filter(g => g.name.toLowerCase().includes(search.value.toLowerCase())))
const visibleMonitors = computed(() => monitors.value.filter(m => m.name.toLowerCase().includes(search.value.toLowerCase())))
function groupEnabled(id: number) {
  return !!config.value?.enabled && (!config.value.group_ids.length || config.value.group_ids.includes(id))
}
async function load() {
  const current = ++sequence
  loading.value = true; error.value = ''
  try {
    const [value, rows, order] = await Promise.all([
      props.scope === 'accounts' ? Promise.resolve(null) : getConfig(props.configScope),
      props.scope === 'accounts' ? Promise.resolve([]) : adminAPI.groups.getAllIncludingInactive(),
      getDisplayOrder(),
    ])
    const items: ChannelMonitor[] = []
    for (let page = 1; props.scope !== 'groups'; page++) {
      const result = await adminAPI.channelMonitor.list({ page, page_size: 200 })
      items.push(...result.items)
      if (items.length >= result.total || !result.items.length) break
    }
    if (current !== sequence || !props.show) return
    const scopedItems = props.scope === 'accounts' ? items.filter(item => item.admin_only) : items
    config.value = value; groups.value = inDisplayOrder(rows, order.group_ids, g => g.id); monitors.value = inDisplayOrder(scopedItems, order.monitor_ids, m => m.id)
    modelDrafts.value = Object.fromEntries(items.map(m => [m.id, m.primary_model]))
  } catch (e) {
    if (current === sequence) error.value = extractApiErrorMessage(e, t('common.error'))
  } finally { if (current === sequence) loading.value = false }
}
function openSort() { sorting.value = true; sortRows.value = (tab.value === 'groups' ? groups.value : monitors.value).map(row => ({id: row.id, name: row.name})) }
async function saveSort() {
  busy.value = true; error.value = ''
  try {
    const order = await getDisplayOrder()
    const ids = sortRows.value.map(row => row.id)
    await saveDisplayOrder({ ...order, [tab.value === 'groups' ? 'group_ids' : 'monitor_ids']: ids })
    if (tab.value === 'groups') groups.value = inDisplayOrder(groups.value, ids, g => g.id)
    else monitors.value = inDisplayOrder(monitors.value, ids, m => m.id)
    sorting.value = false; emit('changed')
  } catch (e) { error.value = extractApiErrorMessage(e, t('common.error')) }
  finally { busy.value = false }
}
async function saveModel(row: ChannelMonitor) {
  const model = modelDrafts.value[row.id]?.trim()
  if (busy.value || !model) return
  busy.value = true; error.value = ''
  try { const value = await adminAPI.channelMonitor.update(row.id, { primary_model: model }); monitors.value = monitors.value.map(m => m.id === row.id ? value : m); modelDrafts.value[row.id] = value.primary_model; emit('changed') }
  catch (e) { error.value = extractApiErrorMessage(e, t('common.error')) }
  finally { busy.value = false }
}
async function setGroup(id: number, enabled: boolean) {
  if (busy.value || !config.value) return
  busy.value = true; error.value = ''
  try {
    // Re-read versioned config so unrelated settings are never overwritten by a stale dialog.
    const fresh = await getConfig(props.configScope)
    const selected = new Set(fresh.enabled ? (fresh.group_ids.length ? fresh.group_ids : groups.value.map(g => g.id)) : [])
    if (enabled) selected.add(id); else selected.delete(id)
    const next = { ...fresh, enabled: selected.size > 0, group_ids: selected.size ? [...selected].sort((a, b) => a - b) : fresh.group_ids }
    config.value = await updateConfig(next, props.configScope)
    emit('changed')
  } catch (e) { const message = extractApiErrorMessage(e, t('common.error')); await load(); error.value = message }
  finally { busy.value = false }
}
async function setMonitor(row: ChannelMonitor, enabled: boolean) {
  if (busy.value) return
  busy.value = true; error.value = ''
  try {
    const value = await adminAPI.channelMonitor.update(row.id, { enabled })
    monitors.value = monitors.value.map(m => m.id === row.id ? value : m)
    emit('changed')
  } catch (e) { error.value = extractApiErrorMessage(e, t('common.error')) }
  finally { busy.value = false }
}
watch(() => props.show, show => { if (show) { tab.value = props.scope || 'groups'; search.value = ''; sorting.value = false; void load() } else sequence++ })
</script>

<template>
  <BaseDialog :show="show" :title="tab === 'accounts' ? '上游监控管理' : t('channelMonitorV2.management.title')" width="wide" @close="!busy && emit('close')">
    <div class="space-y-4">
      <div v-if="tab === 'accounts' && !sorting" class="management-intro"><div class="intro-icon"><Icon name="chart" /></div><div><strong>监控归监控，转发归转发</strong><p>这里管理监控开关、模型和连接。关闭或移除监控，不会关闭正式账号。</p></div><button class="btn btn-primary" :disabled="busy || loading" data-testid="management-create" @click="emit('create')"><Icon name="plus" size="sm" />添加上游</button></div>
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div v-if="!sorting && !scope" class="tabs inline-flex" role="tablist">
          <button class="tab" :class="tab === 'groups' ? 'tab-active' : ''" role="tab" :aria-selected="tab === 'groups'" @click="tab = 'groups'">{{ t('channelMonitorV2.management.groups') }}</button>
          <button class="tab" :class="tab === 'accounts' ? 'tab-active' : ''" role="tab" :aria-selected="tab === 'accounts'" @click="tab = 'accounts'">{{ t('channelMonitorV2.management.accounts') }}</button>
        </div>
        <h4 v-else-if="!sorting" class="text-sm font-semibold">{{ t(scope === 'groups' ? 'channelMonitorV2.admin.tabSite' : 'channelMonitorV2.admin.tabUpstream') }}</h4>
        <div v-if="!sorting" class="flex flex-wrap gap-2"><input v-model="search" class="input w-full sm:w-48" :placeholder="t('common.search')" :aria-label="t('common.search')" /><button class="btn btn-secondary" :disabled="loading || busy" @click="openSort"><Icon name="menu" size="sm" />{{ t('channelMonitorV2.management.sort') }}</button></div>
        <h4 v-else class="text-sm font-semibold">{{ t('channelMonitorV2.management.sort') }}</h4>
      </div>
      <div v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</div>
      <div v-if="loading" class="py-8 text-center text-sm text-gray-500">{{ t('common.loading') }}</div>
      <div v-else class="max-h-[55vh] overflow-y-auto" :aria-busy="busy">
        <VueDraggable v-if="sorting" v-model="sortRows" :animation="150" handle=".sort-handle" class="space-y-2">
          <div v-for="row in sortRows" :key="row.id" class="flex items-center gap-3 rounded-lg border border-gray-200 p-3 dark:border-dark-700"><span class="sort-handle cursor-grab" :aria-label="t('channelMonitorV2.management.sort')"><Icon name="menu" size="sm" /></span><span class="min-w-0 flex-1 break-words">{{ row.name }}</span><span class="text-xs text-gray-500">#{{ row.id }}</span></div>
        </VueDraggable>
        <template v-else-if="tab === 'groups'">
          <div v-for="group in visibleGroups" :key="group.id" class="flex items-center justify-between gap-4 border-b border-gray-100 py-3 dark:border-dark-700">
            <div class="min-w-0"><div class="break-words text-sm font-medium">{{ group.name }}</div><div class="text-xs text-gray-500">{{ group.platform }} · #{{ group.id }}</div></div>
            <Toggle :model-value="groupEnabled(group.id)" :disabled="busy" :aria-label="group.name" @update:model-value="setGroup(group.id, $event)" />
          </div>
        </template>
        <template v-else>
          <div v-for="row in visibleMonitors" :key="row.id" class="monitor-card">
            <div class="min-w-0 flex-1"><div class="flex flex-wrap items-center gap-2"><span class="status-dot" :class="{enabled:row.enabled}"></span><strong class="break-words text-sm">{{ row.name }}</strong><span class="source-label" :class="{local:row.use_local_account}">{{ row.use_local_account ? '本站账号 · 真实记录优先' : '独立上游 · 主动探测' }}</span></div><div class="mt-2 break-words text-xs text-gray-500">{{ row.use_local_account ? `绑定正式账号 #${row.account_id} · 连接跟随账号管理` : '独立连接 · 仅用于管理员监控' }} · {{ row.interval_seconds }}s</div><div v-if="row.check_mode !== 'quota'" class="mt-3 flex max-w-md gap-2"><input v-model="modelDrafts[row.id]" class="input min-w-0 flex-1" :disabled="busy" :aria-label="`${row.name} ${t('channelMonitorV2.management.model')}`" /><button class="btn btn-secondary" :disabled="busy || !modelDrafts[row.id]?.trim() || modelDrafts[row.id]?.trim() === row.primary_model" :aria-label="`${row.name} ${t('common.save')}`" @click="saveModel(row)"><Icon name="check" size="sm" /></button></div></div>
            <div class="card-actions"><label class="monitor-switch"><span>{{ row.enabled ? '监控中' : '已关闭' }}</span><Toggle :model-value="row.enabled" :disabled="busy" :aria-label="row.name" @update:model-value="setMonitor(row, $event)" /></label><div class="flex flex-wrap gap-2"><button class="action-edit" :disabled="busy" :aria-label="`编辑 ${row.name} 的监控`" @click="emit('edit',row.id)">编辑 / 换绑</button><button v-if="row.use_local_account && row.account_id" class="action-secondary" :disabled="busy" :aria-label="`修改 ${row.name} 的正式账号`" @click="emit('edit-account',row.id)">正式账号</button><button class="action-remove" :disabled="busy" :aria-label="`移除 ${row.name} 的监控`" @click="emit('remove',row.id)">移除</button></div></div>
          </div>
          <div v-if="!visibleMonitors.length" class="py-8 text-center text-sm text-gray-500">{{ t('channelMonitorV2.management.empty') }}</div>
        </template>
      </div>
    </div>
    <template v-if="sorting" #footer><div class="flex justify-end gap-2"><button class="btn btn-secondary" :disabled="busy" @click="sorting = false">{{ t('common.cancel') }}</button><button class="btn btn-primary" :disabled="busy" @click="saveSort">{{ t('common.save') }}</button></div></template>
  </BaseDialog>
</template>

<style scoped>
.management-intro{display:flex;align-items:center;gap:12px;background:linear-gradient(115deg,#edf9f6,#f0f5ff);border:1px solid #d9eee8;border-radius:14px;padding:16px}.intro-icon{display:flex;align-items:center;justify-content:center;flex-shrink:0;width:40px;height:40px;border-radius:12px;background:white;color:#0d9488}.intro-icon svg{width:20px;height:20px}.management-intro strong{font-size:14px}.management-intro p{font-size:12px;line-height:1.7;color:#62788a;margin-top:4px}.management-intro>button{margin-left:auto;white-space:nowrap}.monitor-card{display:flex;gap:16px;justify-content:space-between;border:1px solid #e4ebf0;border-radius:13px;padding:16px;margin-bottom:10px;background:#fff}.source-label{font-size:10px;padding:3px 7px;border-radius:6px;background:#f2edfc;color:#7760a8}.source-label.local{background:#e9f7f3;color:#168071}.status-dot{width:7px;height:7px;border-radius:50%;background:#b8c4ce}.status-dot.enabled{background:#10b981}.card-actions{display:flex;flex-direction:column;align-items:flex-end;justify-content:space-between;gap:16px;flex-shrink:0}.monitor-switch{display:flex;align-items:center;gap:8px;font-size:11px;color:#718194}.card-actions button{font-size:12px;padding:5px 7px;border-radius:6px}.action-edit{color:#0f766e;background:#eff9f6}.action-secondary{color:#607387;background:#f4f6f9}.action-remove{color:#d75e71}.card-actions button:disabled{opacity:.5}.dark .management-intro{background:linear-gradient(115deg,#1a3436,#202b43);border-color:#30434f}.dark .intro-icon{background:#234146;color:#70d5c5}.dark .management-intro p{color:#a5b4c6}.dark .monitor-card{background:#182231;border-color:#2c3a4c}.dark .source-label{background:#302a48;color:#c4b5fd}.dark .source-label.local,.dark .action-edit{background:#183e3b;color:#75d7c6}.dark .action-secondary{background:#263346;color:#b1c3d6}@media(max-width:640px){.management-intro{flex-wrap:wrap}.management-intro>button{margin-left:52px}.monitor-card{flex-direction:column}.card-actions{align-items:stretch;flex-direction:row;flex-wrap:wrap}.monitor-switch{order:1}}
</style>
