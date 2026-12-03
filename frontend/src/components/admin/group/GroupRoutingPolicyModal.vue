<template>
  <component :is="embedded ? RoutingPanelShell : BaseDialog" :show="show" :title="t('admin.groupRoutingPolicy.title')" width="wide" :close-on-escape="!saving" :close-on-click-outside="!saving" @close="close">
    <div v-if="group" class="space-y-5" data-testid="group-routing-policy">
      <div class="rounded-xl bg-primary-50 p-4 dark:bg-primary-900/20">
        <p class="font-semibold">{{ group.name }}</p>
        <p class="mt-1 text-sm text-gray-600 dark:text-gray-300">{{ t('admin.groupRoutingPolicy.subtitle') }}</p>
      </div>
      <p v-if="loading" role="status" class="text-sm text-gray-500">{{ t('common.loading') }}</p>
      <div v-if="error" role="alert" class="rounded-lg bg-red-50 p-3 text-sm text-red-700 dark:bg-red-900/20 dark:text-red-300">
        <p>{{ error }}</p>
        <button type="button" class="mt-2 underline" :disabled="saving || loading" @click="load">{{ t('admin.groupRoutingPolicy.retry') }}</button>
      </div>
      <form v-if="loaded" id="group-routing-policy-form" class="space-y-5" @submit.prevent="submit">
        <fieldset :disabled="saving">
          <legend class="sr-only">{{ t('admin.groupRoutingPolicy.strategy') }}</legend>
          <label for="group-routing-mode" class="mb-2 block text-sm font-medium">{{ t('admin.groupRoutingPolicy.mode') }}</label>
          <select id="group-routing-mode" v-model="mode" class="input w-full" @change="confirmed = false">
            <option value="original">{{ t('admin.groupRoutingPolicy.original') }}</option>
            <option value="observe" :disabled="!advancedEnabled">{{ t('admin.groupRoutingPolicy.observe') }}</option>
            <option value="active" :disabled="!advancedEnabled">{{ t('admin.groupRoutingPolicy.active') }}</option>
          </select>
          <p class="mt-2 text-sm text-gray-500">{{ t(`admin.groupRoutingPolicy.${mode}Hint`) }}</p>
          <p v-if="!advancedEnabled" class="mt-2 text-sm text-amber-700 dark:text-amber-300">{{ t('admin.groupRoutingPolicy.advancedOff') }}</p>
          <p class="mb-2 mt-5 text-sm font-medium">{{ t('admin.groupRoutingPolicy.strategy') }}</p>
          <div class="grid gap-3 sm:grid-cols-3">
            <label v-for="option in strategies" :key="option" class="cursor-pointer rounded-xl border p-4 transition-colors" :class="strategy === option ? 'border-primary-500 bg-primary-50 dark:bg-primary-900/20' : 'border-gray-200 dark:border-dark-600'">
              <span class="flex items-center gap-2 text-sm font-medium"><input v-model="strategy" type="radio" name="routing-strategy" :value="option" @change="confirmed = false" />{{ t(`admin.groupRoutingPolicy.${option}`) }}</span>
              <span class="mt-2 block text-xs leading-relaxed text-gray-500 dark:text-gray-400">{{ t(`admin.groupRoutingPolicy.${option}Hint`) }}</span>
            </label>
          </div>
          <div class="mt-4 space-y-2 rounded-xl bg-gray-50 p-4 text-xs leading-relaxed text-gray-500 dark:bg-dark-800 dark:text-gray-400">
            <p>{{ t('admin.groupRoutingPolicy.scope') }}</p><p>{{ t('admin.groupRoutingPolicy.samples') }}</p>
            <p v-if="strategy === 'cost_balanced'">{{ t('admin.groupRoutingPolicy.costScope') }}</p>
            <p>{{ t('admin.groupRoutingPolicy.safety') }}</p>
          </div>
          <label v-if="mode === 'active'" class="mt-4 flex items-start gap-2 text-sm"><input v-model="confirmed" type="checkbox" class="mt-1" data-testid="confirm-group-routing" />{{ t('admin.groupRoutingPolicy.confirm') }}</label>
        </fieldset>
        <p class="text-xs text-gray-400">{{ t('admin.groupRoutingPolicy.revision') }} #{{ revision }}</p>
      </form>
    </div>
    <template #footer>
      <div class="flex justify-end gap-3">
        <button v-if="!embedded" type="button" class="btn btn-secondary" :disabled="saving" @click="close">{{ t('common.cancel') }}</button>
        <button type="submit" form="group-routing-policy-form" class="btn btn-primary" data-testid="save-group-routing" :disabled="!loaded || loading || saving || (mode === 'active' && !confirmed) || (mode !== 'original' && !advancedEnabled)">{{ t('common.save') }}</button>
      </div>
    </template>
  </component>
</template>

<script setup lang="ts">
import { onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import RoutingPanelShell from './RoutingPanelShell.vue'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import * as policyAPI from '@/api/admin/groupRoutingPolicy'
import type { GroupRoutingMode, GroupRoutingStrategy } from '@/api/admin/groupRoutingPolicy'
import type { AdminGroup } from '@/types'

const props = defineProps<{ show: boolean; group: AdminGroup | null; embedded?: boolean }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'saved'): void; (e: 'busy', value: boolean): void; (e: 'state', value: policyAPI.GroupRoutingPolicy): void }>()
const { t } = useI18n()
const app = useAppStore()
const strategies: GroupRoutingStrategy[] = ['reliability', 'latency', 'cost_balanced']
const mode = ref<GroupRoutingMode>('original'), strategy = ref<GroupRoutingStrategy>('reliability')
const revision = ref(0), advancedEnabled = ref(false), confirmed = ref(false)
const loaded = ref(false), loading = ref(false), saving = ref(false), error = ref('')
let generation = 0
let controller: AbortController | null = null
function close() { if (!saving.value) emit('close') }
async function load() {
  controller?.abort()
  const token = ++generation, id = props.group?.id
  loaded.value = false; confirmed.value = false; error.value = ''
  if (!props.show || !id) { loading.value = false; return }
  controller = new AbortController(); loading.value = true
  try {
    const data = await policyAPI.get(id, controller.signal)
    if (token !== generation) return
    mode.value = data.mode; strategy.value = data.strategy; revision.value = data.revision
    advancedEnabled.value = data.advanced_scheduler_enabled; loaded.value = true
    emit('state', data)
  } catch (e) {
    if (token === generation) error.value = extractApiErrorMessage(e, t('admin.groupRoutingPolicy.loadingFailed'))
  } finally { if (token === generation) loading.value = false }
}
async function submit() {
  if (!loaded.value || saving.value || !props.group || (mode.value === 'active' && !confirmed.value) || (mode.value !== 'original' && !advancedEnabled.value)) return
  const id = props.group.id, token = generation
  saving.value = true; error.value = ''
  try {
    const result = await policyAPI.save(id, { mode: mode.value, strategy: strategy.value, revision: revision.value })
    if (token !== generation || props.group?.id !== id) return
    revision.value = result.revision; mode.value = result.mode; strategy.value = result.strategy
    advancedEnabled.value = result.advanced_scheduler_enabled; confirmed.value = false
    emit('state', result)
    app.showSuccess(t('admin.groupRoutingPolicy.saved'))
    emit('saved')
  } catch (e) { if (token === generation) error.value = extractApiErrorMessage(e, t('common.error')) }
  finally { saving.value = false }
}
watch(() => [props.show, props.group?.id], load, { immediate: true })
watch(saving, value => emit('busy',value))
onUnmounted(() => { generation++; controller?.abort() })
</script>
