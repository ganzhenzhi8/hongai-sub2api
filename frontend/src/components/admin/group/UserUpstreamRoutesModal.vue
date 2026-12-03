<template>
  <component :is="embedded ? RoutingPanelShell : BaseDialog" :show="show" :title="t('admin.userUpstreamRoutes.title')" width="wide" @close="close">
    <div v-if="group" class="space-y-4" data-testid="user-upstream-routes">
      <div v-if="!embedded" class="rounded-xl bg-primary-50 p-4 text-sm dark:bg-primary-900/20">
        <p class="font-medium">{{ group.name }}</p>
        <p class="mt-2">{{ t('admin.userUpstreamRoutes.hint') }}</p>
        <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.userUpstreamRoutes.strict') }}</p>
        <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.userUpstreamRoutes.websocket') }}</p>
      </div>
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div><h4 class="font-semibold">{{ embedded ? '用户专属' : t(editing ? 'admin.userUpstreamRoutes.edit' : 'admin.userUpstreamRoutes.add') }}</h4><p v-if="embedded" class="mt-1 text-xs leading-6 text-gray-500">为指定用户选择独立账号池，计费仍按当前分组。定时与成功率规则只影响该用户的新请求。</p></div>
        <button v-if="embedded" type="button" class="btn btn-primary ml-auto" :disabled="busy || automationBusy" @click="openNewRule">添加用户专属</button>
        <button type="button" class="btn btn-secondary" :disabled="busy || automationBusy || loading" @click="loadRules">
          {{ t('admin.userUpstreamRoutes.reload') }}
        </button>
      </div>
      <p v-if="error && !(embedded && formOpen)" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
      <p v-if="loading" class="text-sm text-gray-500">{{ t('common.loading') }}</p>
      <component :is="embedded ? BaseDialog : 'div'" v-if="loaded" :show="!embedded || formOpen" :title="editing ? '编辑用户专属' : '添加用户专属'" width="wide" :close-on-escape="!busy && !automationBusy" @close="closeEditor">
      <template v-if="!embedded || formOpen">
      <div v-if="embedded" class="mb-5 rounded-2xl border border-primary-100 bg-primary-50/60 p-4 dark:border-primary-900/40 dark:bg-primary-900/10"><div class="text-sm font-semibold">{{ selectedUser?.email || '选择指定用户' }}</div><p class="mt-1 text-xs leading-6 text-gray-500">{{ group.name }} · 只影响新请求，正在生成的回答不会被切断。</p><div class="mt-4 flex gap-2"><button type="button" class="rounded-lg px-4 py-2 text-sm font-medium" :class="editorTab==='accounts'?'bg-white text-primary-700 shadow-sm dark:bg-dark-700':'text-gray-500'" :disabled="busy || automationBusy" @click="editorTab='accounts'">专属账号</button><button type="button" class="rounded-lg px-4 py-2 text-sm font-medium" :class="editorTab==='automation'?'bg-white text-primary-700 shadow-sm dark:bg-dark-700':'text-gray-500'" :disabled="busy || automationBusy" @click="editorTab='automation'">定时 / 成功率</button></div></div>
      <p v-if="embedded && error" role="alert" class="mb-4 rounded-xl bg-red-50 p-3 text-sm text-red-700">{{ error }}</p>
      <form v-show="!embedded || editorTab==='accounts'" class="space-y-5" @submit.prevent="saveForm">
        <fieldset :disabled="busy" class="grid gap-4 sm:grid-cols-2">
          <div>
            <label class="mb-2 block text-sm" for="route-user-search">{{ t('admin.userUpstreamRoutes.user') }}</label>
            <div v-if="selectedUser" class="flex items-center justify-between rounded-lg bg-gray-50 p-2 text-sm dark:bg-dark-700">
              <span class="min-w-0 break-all">{{ selectedUser.email }} #{{ selectedUser.id }}</span>
              <button v-if="!editing" type="button" class="btn btn-secondary" :aria-label="t('common.remove')" @click="selectedUser = null">×</button>
            </div>
            <template v-else>
              <input id="route-user-search" v-model="userQuery" class="input w-full" :placeholder="t('admin.userUpstreamRoutes.userSearch')" autocomplete="off" />
              <div v-if="userQuery.trim()" class="mt-1 max-h-40 overflow-y-auto rounded-lg border border-gray-200 dark:border-dark-600">
                <button v-for="user in userResults" :key="user.id" type="button" class="block w-full px-3 py-2 text-left text-sm hover:bg-gray-100 dark:hover:bg-dark-700" @click="selectUser(user)">{{ user.email }} #{{ user.id }}</button>
                <p v-if="searchingUsers" role="status" class="p-2 text-xs text-gray-500">{{ t('common.loading') }}</p>
                <p v-if="!searchingUsers && !userResults.length" class="p-2 text-xs text-gray-500">{{ t('admin.userUpstreamRoutes.emptySearch') }}</p>
                <button v-if="userHasMore" type="button" class="w-full p-2 text-sm text-primary-600" :disabled="searchingUsers" @click="moreUsers">加载更多用户</button>
              </div>
            </template>
          </div>
          <div>
            <label class="mb-2 block text-sm" for="route-account-search">{{ t('admin.userUpstreamRoutes.accounts') }}</label>
            <div class="mb-2 flex flex-wrap gap-2">
              <button v-for="account in selectedAccounts" :key="account.id" type="button" class="rounded-lg bg-primary-50 px-2 py-1 text-xs dark:bg-primary-900/20" :aria-label="`${t('common.remove')} ${account.name}`" @click="selectedAccounts = selectedAccounts.filter(a => a.id !== account.id)">{{ account.name }} #{{ account.id }} ×</button>
            </div>
            <input id="route-account-search" v-model="accountQuery" class="input w-full" :placeholder="t('admin.userUpstreamRoutes.accountSearch')" autocomplete="off" />
            <div v-if="accountQuery.trim()" class="mt-1 max-h-40 overflow-y-auto rounded-lg border border-gray-200 dark:border-dark-600">
              <button v-for="account in accountResults" :key="account.id" type="button" :disabled="selectedAccounts.length >= 20 || selectedAccounts.some(a => a.id === account.id) || isUnsupportedAccount(account)" class="block w-full px-3 py-2 text-left text-sm hover:bg-gray-100 disabled:opacity-50 dark:hover:bg-dark-700" @click="selectedAccounts.push(account)">
                <span>{{ account.name }} #{{ account.id }}</span>
                <span v-if="isGroupAccount(account)" class="ml-2 text-xs text-gray-500">{{ t('admin.userUpstreamRoutes.originalPool') }}</span>
                <span v-if="isUnsupportedAccount(account)" class="mt-1 block text-xs text-amber-600">{{ t('admin.userUpstreamRoutes.sameGroupNeedsUpdate', '已在本组账号池，需后端更新后才能指定；当前未改动调度。') }}</span>
              </button>
              <p v-if="searchingAccounts" role="status" class="p-2 text-xs text-gray-500">{{ t('common.loading') }}</p>
              <p v-if="!searchingAccounts && !accountResults.length" class="p-2 text-xs text-gray-500">{{ t('admin.userUpstreamRoutes.emptySearch') }}</p>
              <button v-if="accountHasMore" type="button" class="w-full p-2 text-sm text-primary-600" :disabled="searchingAccounts" @click="moreAccounts">加载更多上游</button>
            </div>
            <p class="mt-2 text-xs text-gray-500">{{ supportsSameGroupAccounts ? t('admin.userUpstreamRoutes.accountHint') : t('admin.userUpstreamRoutes.legacyAccountHint', '当前在线后端暂时只支持组外账户。本组已有账户会显示原因，不再隐藏为“没有匹配结果”。') }}</p>
          </div>
        </fieldset>
        <div class="flex flex-wrap items-center justify-between gap-3">
          <label class="flex items-center gap-2 text-sm"><input v-model="enabled" type="checkbox" :disabled="busy" />{{ t('admin.userUpstreamRoutes.enableOnSave') }}</label>
          <div class="flex gap-2">
            <button v-if="editing || embedded" type="button" class="btn btn-secondary" :disabled="busy" @click="embedded ? closeEditor() : resetForm()">{{ t('common.cancel') }}</button>
            <button type="submit" class="btn btn-primary" data-testid="save-user-route" :disabled="busy || !selectedUser || !selectedAccounts.length || busyRows.has(selectedUser.id)">{{ t('common.save') }}</button>
          </div>
        </div>
        <div class="rounded-xl border border-gray-200 p-3 dark:border-dark-600">
          <label class="flex items-center gap-2 text-sm"><input v-model="allowPausedAccounts" data-testid="allow-paused-accounts" type="checkbox" :disabled="busy || !supportsPausedAccounts" />{{ t('admin.userUpstreamRoutes.allowPausedAccounts') }}</label>
          <p class="mt-2 text-xs leading-6 text-gray-500">{{ t('admin.userUpstreamRoutes.allowPausedHint') }}</p>
          <p v-if="!supportsPausedAccounts" class="mt-1 text-xs text-amber-600">{{ t('admin.userUpstreamRoutes.pausedNeedsUpdate') }}</p>
        </div>
      </form>
      <div v-if="embedded && editorTab==='automation'" class="space-y-4">
        <template v-if="editing">
          <p class="rounded-xl bg-amber-50 p-3 text-xs leading-6 text-amber-800 dark:bg-amber-900/10 dark:text-amber-300">以下是已保存的专属账号。新增或移除账号后，请先在“专属账号”保存。这里的规则单独保存，不会修改账号的全局调度开关。</p>
          <div class="flex flex-wrap gap-2" aria-label="选择专属账号规则"><button v-for="id in editing.account_ids" :key="id" type="button" class="rounded-xl border px-3 py-2 text-sm" :class="automationAccount===id?'border-primary-300 bg-primary-50 text-primary-700 dark:bg-primary-900/20':'border-gray-200 dark:border-dark-600'" :disabled="automationBusy" @click="automationAccount=id">{{ editing.account_names?.[id] || '账号' }} <span class="text-xs opacity-60">#{{ id }}</span></button></div>
          <AccountDispatchRulesPanel v-if="automationAccount" :key="`${group.id}:${editing.user_id}:${automationAccount}`" :account-id="automationAccount" :account-name="editing.account_names?.[automationAccount]" :group-id="group.id" :user-id="editing.user_id" @busy="automationBusy=$event" />
        </template>
        <div v-else class="rounded-2xl border border-dashed border-gray-200 p-8 text-center text-sm leading-7 text-gray-500">请先选择用户和账号并保存，然后在这里设置每个专属账号的开放时间和成功率门槛。<button type="button" class="btn btn-secondary mx-auto mt-4 block" @click="editorTab='accounts'">返回选择账号</button></div>
      </div>
      </template>
      </component>
      <div v-if="embedded && loaded" class="flex flex-wrap gap-3"><input v-model="ruleQuery" class="input flex-1" placeholder="搜索已配置的用户、上游名称或 ID" /><select v-model="ruleStatus" class="input"><option value="all">全部规则（{{ rules.length }}）</option><option value="enabled">已开启</option><option value="disabled">已关闭</option></select></div>
      <div v-if="loaded" class="overflow-x-auto">
        <table class="w-full min-w-[36rem] whitespace-nowrap text-left text-sm">
          <thead><tr class="border-b border-gray-200 dark:border-dark-600"><th class="p-3">{{ t('admin.userUpstreamRoutes.user') }}</th><th class="p-3">{{ t('admin.userUpstreamRoutes.accounts') }}</th><th class="p-3">{{ t('common.status') }}</th><th class="p-3">{{ t('common.actions') }}</th></tr></thead>
          <tbody>
            <tr v-for="rule in pagedRules" :key="rule.id" class="border-b border-gray-100 dark:border-dark-700">
              <td class="p-3">{{ rule.user_email || `#${rule.user_id}` }}</td>
              <td class="p-3"><div v-for="id in rule.account_ids" :key="id">{{ rule.account_names?.[id] || t('admin.userUpstreamRoutes.missingAccount') }} #{{ id }}</div></td>
              <td class="p-3"><button type="button" :disabled="busy || busyRows.has(rule.user_id)" :aria-pressed="rule.enabled" class="rounded-full px-3 py-1 text-xs" :class="rule.enabled ? 'bg-green-100 text-green-700 dark:bg-green-900/30 dark:text-green-400' : 'bg-gray-100 text-gray-500 dark:bg-dark-700'" @click="toggleRule(rule)">{{ t(rule.enabled ? 'common.enabled' : 'common.disabled') }}</button></td>
              <td class="p-3"><div class="flex gap-2"><button type="button" class="btn btn-secondary" :disabled="busy || busyRows.has(rule.user_id)" @click="editRule(rule)">{{ t('common.edit') }}</button><button type="button" class="btn btn-secondary text-red-600" :disabled="busy || busyRows.has(rule.user_id)" @click="deleteRule = rule">{{ t('common.delete') }}</button></div></td>
            </tr>
          </tbody>
        </table>
        <p v-if="!rules.length" class="py-6 text-center text-sm text-gray-500">{{ t('admin.userUpstreamRoutes.empty') }}</p>
      </div>
      <div v-if="embedded && filteredRules.length>20" class="flex items-center justify-between text-sm"><span>共 {{ filteredRules.length }} 条规则 · 第 {{ rulePage }} 页</span><div class="flex gap-2"><button class="btn btn-secondary" :disabled="rulePage<=1" @click="rulePage--">上一页</button><button class="btn btn-secondary" :disabled="rulePage*20>=filteredRules.length" @click="rulePage++">下一页</button></div></div>
    </div>
  </component>
  <ConfirmDialog :show="!!deleteRule" :title="t('common.delete')" :message="t('admin.userUpstreamRoutes.deleteConfirm')" danger @confirm="removeRule" @cancel="!busy && (deleteRule = null)" />
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import RoutingPanelShell from './RoutingPanelShell.vue'
import AccountDispatchRulesPanel from './AccountDispatchRulesPanel.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import { useAppStore } from '@/stores/app'
import * as routesAPI from '@/api/admin/userUpstreamRoutes'
import * as usersAPI from '@/api/admin/users'
import * as accountsAPI from '@/api/admin/accounts'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { AdminGroup } from '@/types'
import type { UserUpstreamRoute } from '@/api/admin/userUpstreamRoutes'

const props = defineProps<{ show: boolean; group: AdminGroup | null; embedded?: boolean }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'changed'): void; (e: 'busy', value: boolean): void; (e: 'state', groupId: number, enabled: boolean): void }>()
const { t } = useI18n()
const app = useAppStore()
type UserOption = { id: number; email: string }
type AccountOption = { id: number; name: string; group_ids?: number[] }
const rules = ref<UserUpstreamRoute[]>([])
const loading = ref(false)
const loaded = ref(false)
const busy = ref(false)
const busyRows = ref(new Set<number>())
const formOpen = ref(false), ruleQuery = ref(''), ruleStatus = ref('all')
const editorTab = ref<'accounts'|'automation'>('accounts'), automationBusy = ref(false), automationAccount = ref<number|null>(null)
function openNewRule() { resetForm(); editorTab.value='accounts'; formOpen.value=true }
function closeEditor() { if (busy.value || automationBusy.value) return; formOpen.value=false; resetForm() }
const rulePage = ref(1)
const filteredRules = computed(() => rules.value.filter(rule => (ruleStatus.value === 'all' || rule.enabled === (ruleStatus.value === 'enabled')) && `${rule.user_email} ${rule.user_id} ${Object.values(rule.account_names || {}).join(' ')} ${rule.account_ids.join(' ')}`.toLocaleLowerCase().includes(ruleQuery.value.trim().toLocaleLowerCase())))
const pagedRules = computed(()=>props.embedded ? filteredRules.value.slice((rulePage.value-1)*20,rulePage.value*20) : filteredRules.value)
watch([ruleQuery,ruleStatus,()=>rules.value.length],()=>{rulePage.value=1})
const error = ref('')
const selectedUser = ref<UserOption | null>(null)
const selectedAccounts = ref<AccountOption[]>([])
const editing = ref<UserUpstreamRoute | null>(null)
const enabled = ref(false)
const allowPausedAccounts = ref(false)
const supportsPausedAccounts = ref(false)
const deleteRule = ref<UserUpstreamRoute | null>(null)
const userQuery = ref('')
const accountQuery = ref('')
const userResults = ref<UserOption[]>([])
const userHasMore = ref(false)
let userPage = 1
let userSearchController: AbortController | null = null
const remoteAccountResults = ref<AccountOption[]>([])
const accountHasMore = ref(false)
let accountPage = 1
let accountSearchController: AbortController | null = null
const accountCatalog = ref<AccountOption[]>([])
const accountCatalogComplete = ref(false)
const accountCatalogLoading = ref(false)
const supportsSameGroupAccounts = ref(false)
let accountCatalogAt = 0
let catalogController: AbortController | null = null
const accountResults = computed(() => {
  const terms = accountQuery.value.trim().toLocaleLowerCase().split(/\s+/).filter(Boolean)
  if (!terms.length) return []
  const local = accountCatalog.value.filter(a => terms.every(term => `${a.name} #${a.id}`.toLocaleLowerCase().includes(term)))
  return [...new Map([...local, ...remoteAccountResults.value].map(a => [a.id, a])).values()]
})
const searchingUsers = ref(false)
const searchingRemoteAccounts = ref(false)
const searchingAccounts = computed(() => accountCatalogLoading.value || searchingRemoteAccounts.value)
let loadController: AbortController | null = null
onUnmounted(() => { loadController?.abort(); catalogController?.abort(); accountSearchController?.abort(); userSearchController?.abort() })

function isGroupAccount(account: AccountOption) { return !!props.group && !!account.group_ids?.includes(props.group.id) }
function isUnsupportedAccount(account: AccountOption) { return !supportsSameGroupAccounts.value && isGroupAccount(account) }

// The current site has fewer than 100 OpenAI accounts: one bounded lite read
// replaces a network round trip for every keystroke. Large catalogs fall back
// to paginated server search rather than truncating matches silently.
async function loadAccountCatalog() {
  if (accountCatalogComplete.value && Date.now() - accountCatalogAt < 60_000) return
  catalogController?.abort()
  const controller = new AbortController(); catalogController = controller
  accountCatalogLoading.value = true; accountCatalogComplete.value = false
  try {
    const result = await accountsAPI.list(1, 100, { platform: 'openai', lite: 'true' }, { signal: controller.signal })
    if (controller.signal.aborted) return
    accountCatalog.value = result.items.map(a => ({ id: a.id, name: a.name, group_ids: a.group_ids }))
    accountCatalogComplete.value = typeof result.total === 'number' && result.total <= result.items.length
    accountCatalogAt = Date.now()
  } catch { /* Server search remains available if the preload fails. */ }
  finally { if (catalogController === controller) accountCatalogLoading.value = false }
}

function resetForm() {
  selectedUser.value = null; selectedAccounts.value = []; editing.value = null
  enabled.value = false; allowPausedAccounts.value = false; userQuery.value = ''; accountQuery.value = ''
}
function close() { if (!busy.value && !busyRows.value.size) emit('close') }
function selectUser(user: UserOption) {
  const existing = rules.value.find(rule => rule.user_id === user.id)
  if (existing) { editRule(existing); return }
  selectedUser.value = user; userQuery.value = ''
}
function editRule(rule: UserUpstreamRoute) {
  editorTab.value = 'accounts'; automationAccount.value = rule.account_ids[0] || null
  formOpen.value = true
  editing.value = rule
  selectedUser.value = { id: rule.user_id, email: rule.user_email || `#${rule.user_id}` }
  selectedAccounts.value = rule.account_ids.map(id => ({ id, name: rule.account_names?.[id] || t('admin.userUpstreamRoutes.missingAccount') }))
  enabled.value = rule.enabled; allowPausedAccounts.value = !!rule.allow_paused_accounts; userQuery.value = ''; accountQuery.value = ''
}
async function loadRules() {
  loadController?.abort()
  if (!props.show || !props.group) return
  const controller = new AbortController(); loadController = controller
  loading.value = true; loaded.value = false; error.value = ''
  try {
    const result = await routesAPI.list(props.group.id, controller.signal)
    if (!controller.signal.aborted) { rules.value = result.rules; supportsSameGroupAccounts.value = result.supportsSameGroupAccounts; supportsPausedAccounts.value = !!result.supportsPausedAccounts; loaded.value = true }
  } catch (e) {
    if (!controller.signal.aborted) error.value = extractApiErrorMessage(e, t('admin.userUpstreamRoutes.loadFailed'))
  } finally { if (loadController === controller) loading.value = false }
}
async function mutate(action: () => Promise<UserUpstreamRoute>, message: string) {
  if (busy.value || automationBusy.value || !props.group || !loaded.value) return
  busy.value = true; error.value = ''
  try {
    const user = selectedUser.value, accounts = [...selectedAccounts.value]
    const result = await action()
    const enriched = { ...result, user_email: user?.email, account_names: Object.fromEntries(accounts.map(a => [a.id,a.name])) }
    const index = rules.value.findIndex(r => r.user_id === result.user_id)
    if (index < 0) rules.value.push(enriched); else rules.value[index] = enriched
    if (props.embedded) {
      editing.value=enriched; automationAccount.value=accounts[0]?.id || null
      userQuery.value='';accountQuery.value='';formOpen.value=true
    } else { resetForm(); formOpen.value=false }
    app.showSuccess(message); emit('changed')
  }
  catch (e) { error.value = extractApiErrorMessage(e, t('common.error')) }
  finally { busy.value = false }
}
async function saveForm() {
  if (!props.group || !selectedUser.value || !selectedAccounts.value.length || busyRows.value.has(selectedUser.value.id)) return
  const groupId = props.group.id; const userId = selectedUser.value.id
  const rule = { account_ids: selectedAccounts.value.map(a => a.id), enabled: enabled.value, revision: editing.value?.revision || 0, allow_paused_accounts: supportsPausedAccounts.value && allowPausedAccounts.value }
  await mutate(() => routesAPI.save(groupId, userId, rule), t('admin.userUpstreamRoutes.saved'))
}
async function toggleRule(rule: UserUpstreamRoute) {
  if (!props.group || busyRows.value.has(rule.user_id) || busy.value || automationBusy.value) return
  const groupId = props.group.id
  busyRows.value.add(rule.user_id); error.value = ''
  try {
    const updated = await routesAPI.save(groupId, rule.user_id, { account_ids: [...rule.account_ids], enabled: !rule.enabled, revision: rule.revision, allow_paused_accounts: !!rule.allow_paused_accounts })
    const index = rules.value.findIndex(r => r.user_id === rule.user_id)
    if (props.group?.id === groupId && index >= 0) rules.value[index] = { ...rule, ...updated, user_email: rule.user_email, account_names: rule.account_names }
    if (editing.value?.user_id === rule.user_id) resetForm()
    app.showSuccess(t('admin.userUpstreamRoutes.saved')); emit('changed')
  } catch (e) { error.value = extractApiErrorMessage(e,t('common.error')) }
  finally { busyRows.value.delete(rule.user_id) }
}
async function removeRule() {
  const rule = deleteRule.value
  if (!props.group || !rule) return
  const groupId = props.group.id
  if (busyRows.value.has(rule.user_id)) return
  busyRows.value.add(rule.user_id); error.value = ''
  try {
    await routesAPI.remove(groupId,rule.user_id,rule.revision)
    rules.value=rules.value.filter(r=>r.user_id!==rule.user_id);deleteRule.value=null
    if (editing.value?.user_id===rule.user_id) resetForm()
    app.showSuccess(t('admin.userUpstreamRoutes.deleted'));emit('changed')
  } catch(e) { error.value=extractApiErrorMessage(e,t('common.error')) }
  finally {busyRows.value.delete(rule.user_id)}
}
watch(() => busy.value || automationBusy.value || busyRows.value.size > 0,value=>emit('busy',value))
watch(() => loaded.value ? rules.value.some(rule => rule.enabled) : undefined, value => {
  if (value !== undefined && props.group) emit('state', props.group.id, value)
})

watch(() => [props.show, props.group?.id], () => {
  loadController?.abort(); catalogController?.abort(); resetForm(); deleteRule.value = null; rules.value = []; loaded.value = false; supportsSameGroupAccounts.value = false; supportsPausedAccounts.value = false
  if (props.show && props.group) { void loadRules(); void loadAccountCatalog() }
}, { immediate: true })

const userSearchCache = new Map<string, { at: number; users: UserOption[]; more: boolean }>()
watch([userQuery, () => props.show, () => props.group?.id], ([query], _, cleanup) => {
  const controller = new AbortController(); let timer: ReturnType<typeof setTimeout> | undefined
  userSearchController=controller;userPage=1;userHasMore.value=false
  cleanup(() => { controller.abort(); clearTimeout(timer) })
  userResults.value = []; searchingUsers.value = false
  if (!props.show || !String(query).trim()) return
  const search = String(query).trim()
  const cached = userSearchCache.get(search.toLocaleLowerCase())
  if (cached && Date.now() - cached.at < 60_000) { userResults.value = cached.users; userHasMore.value=cached.more; return }
  searchingUsers.value = true
  timer = setTimeout(async () => {
    try {
      const result = await usersAPI.list(1, 20, { search }, { signal: controller.signal })
      if (!controller.signal.aborted) {
        userResults.value = result.items.map(u => ({ id: u.id, email: u.email }))
        userHasMore.value = result.total>result.items.length
        if (userSearchCache.size >= 50) userSearchCache.clear()
        userSearchCache.set(search.toLocaleLowerCase(), { at: Date.now(), users: userResults.value, more:userHasMore.value })
      }
    }
    catch (e) { if (!controller.signal.aborted) error.value = extractApiErrorMessage(e, t('common.error')) }
    finally { if (!controller.signal.aborted) searchingUsers.value = false }
  }, 150)
})
async function moreUsers() {
  const controller=userSearchController
  if(!controller||controller.signal.aborted||searchingUsers.value||!userHasMore.value)return
  searchingUsers.value=true
  try{const result=await usersAPI.list(userPage+1,20,{search:userQuery.value.trim()},{signal:controller.signal});if(!controller.signal.aborted){userPage++;userResults.value.push(...result.items.map(u=>({id:u.id,email:u.email})));userHasMore.value=result.total>userPage*20}}
  catch(e){if(!controller.signal.aborted)error.value=extractApiErrorMessage(e,t('common.error'))}
  finally{if(!controller.signal.aborted)searchingUsers.value=false}
}
watch([accountQuery, () => props.show, () => props.group?.id, accountCatalogLoading, accountCatalogComplete], ([query], _, cleanup) => {
  const controller = new AbortController(); let timer: ReturnType<typeof setTimeout> | undefined
  accountSearchController = controller; accountPage = 1; accountHasMore.value = false
  cleanup(() => { controller.abort(); clearTimeout(timer) })
  remoteAccountResults.value = []; searchingRemoteAccounts.value = false
  if (!props.show || !String(query).trim() || accountCatalogLoading.value || accountCatalogComplete.value) return
  searchingRemoteAccounts.value = true
  timer = setTimeout(async () => {
    try {
      const result = await accountsAPI.list(1, 100, { search: String(query).trim(), platform: 'openai', lite: 'true' }, { signal: controller.signal })
      if (!controller.signal.aborted) { remoteAccountResults.value = result.items.map(a => ({ id: a.id, name: a.name, group_ids: a.group_ids })); accountHasMore.value = result.total > result.items.length }
    } catch (e) { if (!controller.signal.aborted) error.value = extractApiErrorMessage(e, t('common.error')) }
    finally { if (!controller.signal.aborted) searchingRemoteAccounts.value = false }
  }, 150)
})
async function moreAccounts() {
  if (!accountHasMore.value || searchingRemoteAccounts.value) return
  const controller = accountSearchController; if (!controller || controller.signal.aborted) return
  const nextPage = accountPage + 1; searchingRemoteAccounts.value = true
  try {
    const result = await accountsAPI.list(nextPage,100,{ search:accountQuery.value.trim(), platform:'openai',lite:'true' },{signal:controller.signal})
    if (!controller.signal.aborted) { accountPage=nextPage;remoteAccountResults.value.push(...result.items.map(a=>({id:a.id,name:a.name,group_ids:a.group_ids})));accountHasMore.value=result.total>nextPage*100 }
  } catch(e) { if (!controller.signal.aborted) error.value=extractApiErrorMessage(e,t('common.error')) }
  finally { if (!controller.signal.aborted) searchingRemoteAccounts.value=false }
}
</script>
