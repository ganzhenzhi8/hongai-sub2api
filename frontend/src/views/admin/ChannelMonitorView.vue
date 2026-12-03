<template>
  <AppLayout>
    <div class="w-full min-w-0 space-y-6 pb-8">
      <header
        class="page-header mb-0 border-b border-gray-200 pb-4 dark:border-dark-700"
      >
        <div class="flex flex-wrap items-center justify-between gap-3">
        <h1 class="page-title flex items-center gap-2 text-xl font-black text-gray-900 dark:text-white">
          <span class="inline-flex h-8 w-8 items-center justify-center rounded-xl bg-blue-50 text-blue-500 dark:bg-blue-900/30 dark:text-blue-400">
            <Icon name="chart" size="sm" />
          </span>
          {{ liveOnly ? t('channelMonitorV2.admin.tabLive') : t('channelMonitorV2.admin.upstreamTitle') }}
          <span class="rounded bg-teal-50 px-1.5 py-0.5 text-xs font-semibold text-teal-700 dark:bg-teal-900/30 dark:text-teal-300">V2</span>
        </h1>
        <div class="flex flex-wrap items-center gap-3">
          <span class="flex items-center gap-1 text-xs text-gray-500"><Icon name="lock" size="sm" />{{ t('channelMonitorV2.admin.adminOnly') }}</span>
          <button v-if="liveOnly" type="button" class="btn btn-secondary" data-testid="admin-v2-settings" @click="showTrafficSettings = true"><Icon name="cog" size="sm" />{{ t('channelMonitorV2.settings.adminTitle') }}</button>
          <button type="button" class="btn btn-secondary" data-testid="manage-monitoring" @click="showManagement = true"><Icon name="cog" size="sm" />{{ t('channelMonitorV2.management.title') }}</button>
          <button v-if="liveOnly && trafficTab === 'upstream'" type="button" class="btn btn-secondary" :aria-expanded="showAccountList" @click="showAccountList = !showAccountList"><Icon name="menu" size="sm" />{{ t('channelMonitorV2.admin.accountList') }}</button>
          <button v-if="!liveOnly || trafficTab === 'upstream'" type="button" class="btn btn-primary" data-testid="add-upstream" @click="openPrivateCreateDialog">
            <Icon name="plus" size="sm" />{{ t('channelMonitorV2.admin.addUpstream') }}
          </button>
        </div>
        </div>
        <div v-if="liveOnly" class="mt-4 tabs inline-flex" role="tablist" :aria-label="t('channelMonitorV2.admin.tabAria')">
          <button type="button" role="tab" class="tab" :class="{ 'tab-active': trafficTab === 'site' }" :aria-selected="trafficTab === 'site'" @click="trafficTab = 'site'">{{ t('channelMonitorV2.admin.tabSite') }}</button>
          <button type="button" role="tab" class="tab" :class="{ 'tab-active': trafficTab === 'upstream' }" :aria-selected="trafficTab === 'upstream'" @click="trafficTab = 'upstream'">{{ t('channelMonitorV2.admin.tabUpstream') }}</button>
        </div>
        <div v-if="!liveOnly" class="mt-4 border-t border-gray-100 pt-4 dark:border-dark-700">
          <div
            class="tabs inline-flex w-full max-w-xl flex-wrap sm:w-auto"
            role="tablist"
            :aria-label="t('channelMonitorV2.admin.tabAria')"
          >
            <router-link class="tab flex-1 sm:flex-none" to="/admin/channels/traffic">
              {{ t('channelMonitorV2.admin.tabLive') }}
            </router-link>
            <button
              type="button"
              role="tab"
              class="tab flex-1 sm:flex-none"
              :class="adminMonitorTab === 'v2' ? 'tab-active' : ''"
              :aria-selected="adminMonitorTab === 'v2'"
              @click="adminMonitorTab = 'v2'"
            >
              {{ t('channelMonitorV2.admin.tabV2') }}
            </button>
            <button
              type="button"
              role="tab"
              class="tab flex-1 sm:flex-none"
              :class="adminMonitorTab === 'legacy' ? 'tab-active' : ''"
              :aria-selected="adminMonitorTab === 'legacy'"
              @click="adminMonitorTab = 'legacy'"
            >
              {{ isV1Mode ? t('channelMonitorV2.admin.tabV1Active') : t('channelMonitorV2.admin.tabV1History') }}
            </button>
          </div>
        </div>
      </header>

      <template v-if="liveOnly">
        <div v-show="trafficTab === 'site'">
          <AdminV2MonitorPanel :key="`site-${monitorRevision}`" :active="trafficTab === 'site'" :source="adminV2Source" groups-only />
        </div>
        <div v-if="upstreamVisited" v-show="trafficTab === 'upstream'">
          <UpstreamProbeDashboard :key="`upstream-${monitorRevision}`" :active="trafficTab === 'upstream'" @create="openPrivateCreateDialog" @manage="showManagement = true" @edit-monitor="editMonitorById" @remove-monitor="removeMonitorById" @edit-account="requestAccountById" />
        </div>
      </template>
      <MonitorSettingsPanel v-else-if="!liveOnly && adminMonitorTab === 'v2'" admin-only />

      <TablePageLayout v-if="upstreamVisible && (!liveOnly || showAccountList)">
      <template #filters>
        <MonitorFiltersBar
          v-model:search="searchQuery"
          v-model:provider="providerFilter"
          v-model:enabled="enabledFilter"
          :loading="loading"
          @reload="reload"
          @create="openCreateDialog"
          @manage-templates="showTemplateManager = true"
          @search-input="handleSearch"
        />
      </template>

      <template #table>
        <DataTable :columns="columns" :data="monitors" :loading="loading">
          <template #cell-name="{ row, value }">
            <div class="flex items-center gap-1.5">
              <span class="font-medium text-gray-900 dark:text-white">{{ value }}</span>
              <span v-if="row.admin_only" class="rounded bg-teal-50 px-1.5 py-0.5 text-xs text-teal-700 dark:bg-teal-900/30 dark:text-teal-300">{{ t('channelMonitorV2.admin.adminOnly') }}</span>
              <span v-if="row.use_local_account" class="rounded bg-blue-50 px-1.5 py-0.5 text-xs text-blue-700">本站账号 #{{ row.account_id }}</span>
              <HelpTooltip v-if="row.api_key_decrypt_failed" :content="t('admin.channelMonitor.apiKeyDecryptFailed')">
                <Icon name="exclamationTriangle" size="sm" class="text-red-500" />
              </HelpTooltip>
            </div>
          </template>

          <template #cell-provider="{ row }">
            <div v-if="row.use_local_account" class="mb-1 text-xs text-gray-400">{{ row.endpoint || '关联账号不可用' }} · Key 跟随本站账号</div>
            <span class="inline-flex items-center rounded-md px-2 py-0.5 text-xs font-medium" :class="providerBadgeClass(row.provider)">
              {{ providerLabel(row.provider) }}
            </span>
            <!-- 三种检测模式并列展示，quota 系配额数据源与纯探活一眼可分 -->
            <span class="ml-1 inline-flex items-center rounded-md px-2 py-0.5 text-xs font-medium" :class="checkModeBadgeClass(row.check_mode)">
              {{ checkModeLabel(row.check_mode) }}
            </span>
          </template>

          <template #cell-primary_model="{ row }">
            <MonitorPrimaryModelCell :row="row" />
          </template>

          <template #cell-availability_7d="{ row }">
            <span class="text-sm text-gray-900 dark:text-gray-100">{{ formatAvailability(row) }}</span>
          </template>

          <template #cell-latency="{ row }">
            <span class="text-sm text-gray-900 dark:text-gray-100">{{ formatLatency(row.primary_latency_ms) }}</span>
          </template>

          <template #cell-primary_status="{ row }">
            <span class="inline-flex rounded px-2 py-0.5 text-xs" :class="statusBadgeClass(row.primary_status)">{{ statusLabel(row.primary_status) }}</span>
            <div v-if="row.last_checked_at" class="mt-1 text-xs text-gray-500">{{ new Date(row.last_checked_at).toLocaleString() }}</div>
          </template>

          <template #cell-enabled="{ row }">
            <Toggle :modelValue="row.enabled" @update:modelValue="toggleEnabled(row)" />
          </template>

          <template #cell-actions="{ row }">
            <button v-if="row.use_local_account" class="mb-1 text-xs text-primary-600" @click="requestAccountEdit(row)">编辑正式账号</button>
            <MonitorActionsCell
              :row="row"
              :running="runningId === row.id"
              :duplicating="duplicatingIds.has(row.id)"
              @run="handleRunNow"
              @duplicate="handleDuplicate"
              @edit="openEditDialog"
              @delete="handleDelete"
            />
          </template>

          <template #empty>
            <EmptyState
              :title="t('admin.channelMonitor.noMonitorsYet')"
              :description="t('admin.channelMonitor.createFirstMonitor')"
              :action-text="t('admin.channelMonitor.createButton')"
              @action="openCreateDialog"
            />
          </template>
        </DataTable>
      </template>

      <template #pagination>
        <Pagination
          v-if="pagination.total > 0"
          :page="pagination.page"
          :total="pagination.total"
          :page-size="pagination.page_size"
          @update:page="onPageChange"
          @update:pageSize="onPageSizeChange"
        />
      </template>
      </TablePageLayout>
    </div>

    <BaseDialog v-if="showTrafficSettings" :show="showTrafficSettings" :title="t('channelMonitorV2.settings.adminTitle')" width="extra-wide" @close="showTrafficSettings = false">
      <MonitorSettingsPanel admin-only scope="admin-traffic" @saved="handleManagementChanged" />
    </BaseDialog>
    <MonitorManagementDialog :show="showManagement" :config-scope="liveOnly ? 'admin-traffic' : 'site'" :scope="liveOnly ? (trafficTab === 'site' ? 'groups' : 'accounts') : undefined" @close="showManagement = false" @changed="handleManagementChanged" @create="showManagement = false; openPrivateCreateDialog()" @edit="editMonitorById" @remove="removeMonitorById" @edit-account="requestAccountById" />
    <MonitorFormDialog
      :show="showDialog"
      :monitor="editing"
      :admin-only="createAdminOnly"
      @close="closeDialog"
      @saved="handleMonitorSaved"
      @create-account="createLocalAccount"
      @edit-account="requestAccountEdit"
    />

    <MonitorTemplateManagerDialog
      :show="showTemplateManager"
      @close="showTemplateManager = false"
      @updated="reload"
    />
    <CreateAccountModal v-if="showCreateAccount" :show="showCreateAccount" :proxies="accountProxies" :groups="accountGroups" @close="showCreateAccount=false" @created="onLocalAccountCreated" />
    <EditAccountModal v-if="showEditAccount" :show="showEditAccount" :account="editingAccount" :proxies="accountProxies" :groups="accountGroups" @close="showEditAccount=false" @updated="onLocalAccountUpdated" />

    <MonitorRunResultDialog
      :show="showRunResult"
      :results="runResults"
      @close="showRunResult = false"
    />

    <ConfirmDialog
      :show="!!pendingAccountEdit"
      title="修改正式账号"
      :message="`即将修改「${pendingAccountEdit?.name || ''}」绑定的正式账号。URL、Key 和名称会影响该正式账号后续的新请求，以及所有使用它的分组；这不是仅修改监控。当前请求不会因打开此表单而中断。是否继续？`"
      confirm-text="继续编辑正式账号"
      :cancel-text="t('common.cancel')"
      @confirm="confirmAccountEdit"
      @cancel="pendingAccountEdit = null"
    />
    <ConfirmDialog
      :show="showDeleteDialog"
      :title="t('common.delete')"
      :message="deleteConfirmMessage"
      :confirm-text="t('common.delete')"
      :cancel-text="t('common.cancel')"
      :danger="true"
      @confirm="confirmDelete"
      @cancel="showDeleteDialog = false"
    />
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, reactive, computed, onMounted, onUnmounted, watch, defineAsyncComponent } from 'vue'
import type { Account, Proxy, AdminGroup } from '@/types'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import { adminAPI } from '@/api/admin'
import type {
  ChannelMonitor,
  CheckResult,
  ListParams,
  Provider,
} from '@/api/admin/channelMonitor'
import type { Column } from '@/components/common/types'
import AppLayout from '@/components/layout/AppLayout.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import DataTable from '@/components/common/DataTable.vue'
import Pagination from '@/components/common/Pagination.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import Icon from '@/components/icons/Icon.vue'
import Toggle from '@/components/common/Toggle.vue'
import MonitorFiltersBar from '@/components/admin/monitor/MonitorFiltersBar.vue'
import MonitorFormDialog from '@/components/admin/monitor/MonitorFormDialog.vue'
import MonitorTemplateManagerDialog from '@/components/admin/monitor/MonitorTemplateManagerDialog.vue'
import MonitorRunResultDialog from '@/components/admin/monitor/MonitorRunResultDialog.vue'
import MonitorPrimaryModelCell from '@/components/admin/monitor/MonitorPrimaryModelCell.vue'
import MonitorActionsCell from '@/components/admin/monitor/MonitorActionsCell.vue'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import { useChannelMonitorFormat } from '@/composables/useChannelMonitorFormat'
import MonitorSettingsPanel from '@/features/channel-monitor-v2/MonitorSettingsPanel.vue'
import AdminV2MonitorPanel from '@/features/upstream-monitor/AdminV2MonitorPanel.vue'
import MonitorManagementDialog from '@/features/upstream-monitor/MonitorManagementDialog.vue'
import { adminV2Source } from '@/features/upstream-monitor/adminV2Source'
import { isChannelMonitorV1Mode } from '@/utils/featureFlags'
import { getDisplayOrder, inDisplayOrder } from '@/features/upstream-monitor/managementApi'
import UpstreamProbeDashboard from '@/features/upstream-monitor/UpstreamProbeDashboard.vue'
const CreateAccountModal=defineAsyncComponent(()=>import('@/components/account/CreateAccountModal.vue'))
const EditAccountModal=defineAsyncComponent(()=>import('@/components/account/EditAccountModal.vue'))
const showCreateAccount=ref(false),showEditAccount=ref(false),editingAccount=ref<Account|null>(null)
const showTrafficSettings = ref(false)
const pendingAccountEdit = ref<ChannelMonitor | null>(null)
const monitorOpening = ref(false)
const accountGroups=ref<AdminGroup[]>([]),accountProxies=ref<Proxy[]>([])
async function loadAccountOptions(){const [groups,proxies]=await Promise.all([adminAPI.groups.getAllIncludingInactive(),adminAPI.proxies.getAll()]);accountGroups.value=groups;accountProxies.value=proxies}
async function createLocalAccount(){try{await loadAccountOptions();showDialog.value=false;showCreateAccount.value=true}catch(e){appStore.showError(extractApiErrorMessage(e,'账号表单加载失败'))}}
async function editLocalAccount(row:ChannelMonitor){if(!row.account_id)return;try{const [account]=await Promise.all([adminAPI.accounts.getById(row.account_id),loadAccountOptions()]);editingAccount.value=account;showEditAccount.value=true}catch(e){appStore.showError(extractApiErrorMessage(e,'账号读取失败'))}}
function requestAccountEdit(row: ChannelMonitor) { if (row.use_local_account && row.account_id) pendingAccountEdit.value = row }
async function confirmAccountEdit() { const row = pendingAccountEdit.value; pendingAccountEdit.value = null; if (!row) return; await editLocalAccount(row); if (showEditAccount.value) { showDialog.value = false; showManagement.value = false } }
async function withMonitor(id: number, action: (row: ChannelMonitor) => void) {
  if (monitorOpening.value) return
  monitorOpening.value = true
  try { const row = await adminAPI.channelMonitor.get(id); if (props.liveOnly && !row.admin_only) throw new Error('此监控不属于管理员上游监控'); action(row) }
  catch (e) { appStore.showError(extractApiErrorMessage(e, '监控读取失败，请刷新后重试')) }
  finally { monitorOpening.value = false }
}
function editMonitorById(id: number) { return withMonitor(id, row => { showManagement.value = false; openEditDialog(row) }) }
function removeMonitorById(id: number) { return withMonitor(id, row => { showManagement.value = false; handleDelete(row) }) }
function requestAccountById(id: number) { return withMonitor(id, requestAccountEdit) }
function onLocalAccountCreated(){showCreateAccount.value=false;openPrivateCreateDialog();appStore.showSuccess('账号已创建，请选择该账号并保存监控')}
function onLocalAccountUpdated(){showEditAccount.value=false;handleManagementChanged()}

const { t } = useI18n()
const appStore = useAppStore()
const isV1Mode = computed(() => isChannelMonitorV1Mode())
const props = defineProps<{ liveOnly?: boolean }>()
const trafficTab = ref<'site' | 'upstream'>('site')
const upstreamVisited = ref(false)
watch(trafficTab, value => { if (value === 'upstream') upstreamVisited.value = true })
const showAccountList = ref(false)
const upstreamVisible = computed(() => props.liveOnly ? trafficTab.value === 'upstream' : adminMonitorTab.value === 'legacy')
const adminMonitorTab = ref<'v2' | 'legacy'>('v2')
const showManagement = ref(false)
const monitorRevision = ref(0)
const createAdminOnly = ref(false)
const {
  providerLabel,
  providerBadgeClass,
  checkModeLabel,
  checkModeBadgeClass,
  formatLatency,
  formatAvailability,
  statusLabel,
  statusBadgeClass,
} = useChannelMonitorFormat()

const monitors = ref<ChannelMonitor[]>([])
const loading = ref(false)
const runningId = ref<number | null>(null)
const searchQuery = ref('')
const providerFilter = ref<Provider | ''>('')
const enabledFilter = ref<'' | 'true' | 'false'>('')
const pagination = reactive({ page: 1, page_size: getPersistedPageSize(), total: 0 })

const showDialog = ref(false)
const showTemplateManager = ref(false)
const editing = ref<ChannelMonitor | null>(null)
const showDeleteDialog = ref(false)
const deleting = ref<ChannelMonitor | null>(null)
const showRunResult = ref(false)
const runResults = ref<CheckResult[]>([])
const duplicatingIds = reactive(new Set<number>())

let abortController: AbortController | null = null
let searchTimeout: ReturnType<typeof setTimeout> | null = null
let refreshTimer: ReturnType<typeof setTimeout> | undefined
let disposed = false

const columns = computed<Column[]>(() => [
  { key: 'name', label: t('admin.channelMonitor.columns.name'), sortable: false },
  { key: 'provider', label: t('admin.channelMonitor.columns.provider'), sortable: false },
  { key: 'primary_model', label: t('admin.channelMonitor.columns.primaryModel'), sortable: false },
  { key: 'availability_7d', label: t('admin.channelMonitor.columns.availability7d'), sortable: false },
  { key: 'latency', label: t('admin.channelMonitor.columns.latency'), sortable: false },
  ...(props.liveOnly ? [{ key: 'primary_status', label: t('channelMonitorV2.admin.latestProbe'), sortable: false }] : []),
  { key: 'enabled', label: t('admin.channelMonitor.columns.enabled'), sortable: false },
  { key: 'actions', label: t('admin.channelMonitor.columns.actions'), sortable: false },
])

const deleteConfirmMessage = computed(() => {
  const name = deleting.value?.name || ''
  return `${t('admin.channelMonitor.deleteConfirm', { name })} 仅移除监控及其监控历史，不会删除正式账号，也不会停止客户转发。`
})

async function reload() {
  clearTimeout(refreshTimer)
  if (abortController) abortController.abort()
  const ctrl = new AbortController()
  abortController = ctrl
  loading.value = true
  try {
    const params: ListParams = {
      page: pagination.page,
      page_size: pagination.page_size,
    }
    if (providerFilter.value) params.provider = providerFilter.value
    if (enabledFilter.value === 'true') params.enabled = true
    if (enabledFilter.value === 'false') params.enabled = false
    if (searchQuery.value.trim()) params.search = searchQuery.value.trim()

    let res = await adminAPI.channelMonitor.list(props.liveOnly ? { ...params, page: 1, page_size: 100 } : params, { signal: ctrl.signal })
    if (props.liveOnly) {
      const items = [...res.items]
      for (let page = 2; items.length < res.total && res.items.length; page++) {
        res = await adminAPI.channelMonitor.list({ ...params, page, page_size: 100 }, { signal: ctrl.signal })
        items.push(...res.items)
      }
      const order = await getDisplayOrder()
      const scopedItems = items.filter(row => row.admin_only)
      const sorted = inDisplayOrder(scopedItems, order.monitor_ids, row => row.id)
      const offset = (pagination.page - 1) * pagination.page_size
      res = { ...res, items: sorted.slice(offset, offset + pagination.page_size), total: scopedItems.length }
    }
    if (ctrl.signal.aborted || abortController !== ctrl) return
    monitors.value = res.items || []
    pagination.total = res.total
  } catch (err: unknown) {
    const e = err as { name?: string; code?: string }
    if (e?.name === 'AbortError' || e?.code === 'ERR_CANCELED') return
    appStore.showError(extractApiErrorMessage(err, t('admin.channelMonitor.loadError')))
  } finally {
    if (abortController === ctrl) {
      loading.value = false
      abortController = null
      if (!disposed && props.liveOnly && upstreamVisible.value) refreshTimer = setTimeout(reload, 60000)
    }
  }
}

function handleSearch() {
  if (searchTimeout) clearTimeout(searchTimeout)
  searchTimeout = setTimeout(() => {
    pagination.page = 1
    reload()
  }, 300)
}

function onPageChange(page: number) {
  pagination.page = page
  reload()
}

function onPageSizeChange(size: number) {
  pagination.page_size = size
  pagination.page = 1
  reload()
}

function openCreateDialog() {
  createAdminOnly.value = !!props.liveOnly
  editing.value = null
  showDialog.value = true
}

function openPrivateCreateDialog() {
  createAdminOnly.value = true
  editing.value = null
  showDialog.value = true
}

function handleMonitorSaved() {
  const wasVisible = upstreamVisible.value
  trafficTab.value = 'upstream'
  adminMonitorTab.value = 'legacy'
  pagination.page = 1
  if (wasVisible) void reload()
  monitorRevision.value++
}

function handleManagementChanged() {
  monitorRevision.value++
  if (upstreamVisible.value) void reload()
}

function openEditDialog(row: ChannelMonitor) {
  createAdminOnly.value = row.admin_only ?? false
  editing.value = row
  showDialog.value = true
}

function closeDialog() {
  showDialog.value = false
  editing.value = null
}

async function toggleEnabled(row: ChannelMonitor) {
  const next = !row.enabled
  try {
    await adminAPI.channelMonitor.update(row.id, { enabled: next })
    row.enabled = next
  } catch (err: unknown) {
    appStore.showError(extractApiErrorMessage(err, t('common.error')))
  }
}

async function handleRunNow(row: ChannelMonitor) {
  if (!isV1Mode.value) {
    appStore.showError(t('admin.channelMonitor.runFailed'))
    return
  }
  if (runningId.value != null) return
  runningId.value = row.id
  try {
    const res = await adminAPI.channelMonitor.runNow(row.id)
    runResults.value = res.results || []
    showRunResult.value = true
    appStore.showSuccess(t('admin.channelMonitor.runSuccess'))
    // Refresh row to get latest status from backend
    void reload()
  } catch (err: unknown) {
    appStore.showError(extractApiErrorMessage(err, t('admin.channelMonitor.runFailed')))
  } finally {
    runningId.value = null
  }
}

async function handleDuplicate(row: ChannelMonitor) {
  if (row.api_key_decrypt_failed) {
    appStore.showError(t('admin.channelMonitor.duplicateKeyUnavailable'))
    return
  }
  if (duplicatingIds.has(row.id)) return

  duplicatingIds.add(row.id)
  try {
    const duplicate = await adminAPI.channelMonitor.duplicate(row.id)
    appStore.showSuccess(t('admin.channelMonitor.duplicateSuccess', { name: duplicate.name }))
    await reload()
  } catch (err: unknown) {
    appStore.showError(extractApiErrorMessage(err, t('admin.channelMonitor.duplicateFailed')))
  } finally {
    duplicatingIds.delete(row.id)
  }
}

function handleDelete(row: ChannelMonitor) {
  deleting.value = row
  showDeleteDialog.value = true
}

async function confirmDelete() {
  if (!deleting.value) return
  try {
    await adminAPI.channelMonitor.del(deleting.value.id)
    appStore.showSuccess(t('admin.channelMonitor.deleteSuccess'))
    showDeleteDialog.value = false
    deleting.value = null
    handleManagementChanged()
  } catch (err: unknown) {
    appStore.showError(extractApiErrorMessage(err, t('common.error')))
  }
}

watch(upstreamVisible, (visible) => {
  clearTimeout(refreshTimer)
  if (visible) void reload()
  else { abortController?.abort(); monitors.value = [] }
})
onMounted(() => {
  if (upstreamVisible.value) void reload()
})
onUnmounted(() => {
  disposed = true
  clearTimeout(refreshTimer)
  if (searchTimeout) clearTimeout(searchTimeout)
  abortController?.abort()
})
</script>
