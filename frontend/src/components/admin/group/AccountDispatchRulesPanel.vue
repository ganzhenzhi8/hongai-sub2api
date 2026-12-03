<template>
  <div class="adr space-y-5" data-testid="account-dispatch-rules">
    <header class="adr-hero">
      <div class="adr-hero-accent" aria-hidden="true" />
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div class="min-w-0">
          <div class="flex flex-wrap items-center gap-2">
            <h3 class="text-base font-semibold tracking-tight text-gray-900 dark:text-gray-50">{{ titleText }}</h3>
            <span v-if="accountName && !groupMode" class="truncate rounded-full bg-gray-100 px-2.5 py-0.5 text-xs text-gray-600 dark:bg-dark-700 dark:text-gray-300">{{ accountName }}</span>
            <span class="adr-badge" :class="modeBadgeClass">{{ modeBadgeLabel }}</span>
          </div>
          <p class="mt-2 max-w-3xl text-xs leading-6 text-gray-500 dark:text-gray-400">
            {{ helpText }}只限制新请求，不截断已有回答，不修改原来的手动开关。带代理的账号支持定时和仅观察，正式自动暂停仅支持直连账号。暂停后优先看真实调用成功率回升再自动恢复；没有流量时才用主动探测兜底。
          </p>
        </div>
        <div v-if="draft" class="adr-stat-pills">
          <span class="adr-pill">定时 {{ draft.schedule.enabled ? '开' : '关' }}</span>
          <span class="adr-pill" :class="healthPillClass">健康 {{ healthShort }}</span>
        </div>
      </div>
    </header>

    <div v-if="!scoped && !accountId" class="adr-segment" role="radiogroup" aria-label="规则作用范围">
      <button type="button" class="adr-segment-btn" :class="{ active: targetKind==='account' }" :disabled="busy" @click="targetKind='account'">按账号</button>
      <button type="button" class="adr-segment-btn" :class="{ active: targetKind==='group' }" :disabled="busy" @click="targetKind='group'">按分组</button>
    </div>

    <div v-if="!accountId && !groupMode" class="adr-card">
      <p class="adr-card-label">选择上游账号</p>
      <Select v-model="selected" :options="options" remote :loading="searching" :disabled="busy" placeholder="搜索并选择本站上游账号" @search="search" />
    </div>
    <div v-if="groupMode && !fixedGroup" class="adr-card">
      <p class="adr-card-label">选择 OpenAI 分组</p>
      <Select v-if="true" v-model="selectedGroup" :options="groupOptions" remote :loading="searchingGroups" :disabled="busy" placeholder="搜索并选择 OpenAI 分组" @search="searchGroups" />
    </div>

    <p v-if="loading" class="text-sm text-gray-500">正在读取规则…</p>
    <p v-if="error" role="alert" class="rounded-xl border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700 dark:border-red-900/50 dark:bg-red-950/40 dark:text-red-300">{{ error }}</p>

    <form v-if="draft" class="space-y-5" @submit.prevent="save">
      <fieldset :disabled="busy" class="space-y-5">
        <!-- Schedule -->
        <section class="adr-card">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <label class="flex items-center gap-3 text-sm font-medium text-gray-900 dark:text-gray-100">
              <input v-model="draft.schedule.enabled" type="checkbox" class="adr-check" />
              <span>
                <span class="block">定时开放</span>
                <span class="mt-0.5 block text-xs font-normal text-gray-500">可多段、可按星期；跨午夜取并集</span>
              </span>
            </label>
            <span class="adr-chip" :class="draft.schedule.enabled ? 'on' : 'off'">{{ draft.schedule.enabled ? '已启用' : '全天可用' }}</span>
          </div>

          <div v-if="draft.schedule.enabled" class="mt-4 space-y-4 border-t border-gray-100 pt-4 dark:border-dark-700">
            <label class="block text-xs font-medium text-gray-600 dark:text-gray-300">时区
              <select v-model="draft.schedule.timezone" class="input mt-1.5">
                <option>Asia/Shanghai</option>
                <option>Asia/Taipei</option>
                <option>UTC</option>
                <option>America/Los_Angeles</option>
              </select>
            </label>

            <div>
              <p class="mb-2 text-xs font-medium text-gray-600 dark:text-gray-300">生效星期 <span class="font-normal text-gray-400">不勾选 = 每天</span></p>
              <div class="flex flex-wrap gap-2">
                <label v-for="d in weekdayOptions" :key="d.value" class="adr-day" :class="{ on: (draft.schedule.weekdays||[]).includes(d.value) }">
                  <input type="checkbox" class="sr-only" :value="d.value" :checked="(draft.schedule.weekdays||[]).includes(d.value)" @change="toggleWeekday(d.value, $event)" />
                  {{ d.label }}
                </label>
              </div>
            </div>

            <div class="space-y-3">
              <p class="text-xs font-medium text-gray-600 dark:text-gray-300">开放时段</p>
              <div v-for="(w, i) in scheduleWindows" :key="i" class="adr-window">
                <div class="adr-window-idx">{{ i + 1 }}</div>
                <label class="text-xs text-gray-500">开始<input v-model="w.start" required type="time" class="input mt-1" /></label>
                <label class="text-xs text-gray-500">停止<input v-model="w.end" required type="time" class="input mt-1" /></label>
                <button type="button" class="btn btn-secondary self-end text-xs" :disabled="scheduleWindows.length<=1" @click="removeWindow(i)">删除</button>
              </div>
              <button type="button" class="btn btn-secondary text-xs" :disabled="scheduleWindows.length>=8" @click="addWindow">＋ 加时段</button>
            </div>
            <p class="text-xs leading-5 text-gray-500">支持跨午夜；多段取并集。全天使用请关闭此项。</p>
          </div>
        </section>

        <section v-if="groupMode" class="adr-card">
          <label class="flex items-start gap-3 text-sm text-gray-800 dark:text-gray-200">
            <input v-model="draft.include_dedicated" type="checkbox" class="adr-check mt-0.5" />
            <span>
              <span class="font-medium">同时覆盖专属 / 组外账号</span>
              <span class="mt-0.5 block text-xs text-gray-500">勾选后，该分组规则也会作用于专属绑定账号</span>
            </span>
          </label>
        </section>

        <!-- Health -->
        <section class="adr-card">
          <div class="mb-4">
            <p class="text-sm font-medium text-gray-900 dark:text-gray-100">低成功率处理</p>
            <p class="mt-1 text-xs text-gray-500">客户取消、参数错误不计；只统计可归因上游的 429 / 5xx。样本不足不会暂停。</p>
          </div>

          <!-- keep a real select for tests / a11y baseline; visually use cards -->
          <label class="sr-only" for="adr-health-mode">健康模式</label>
          <select id="adr-health-mode" v-model="draft.health.mode" class="input mb-3 sm:hidden">
            <option value="off">关闭</option>
            <option value="observe">仅观察，记录但不暂停</option>
            <option value="active">正式启用，达到条件暂停</option>
          </select>

          <div class="hidden gap-3 sm:grid sm:grid-cols-3" role="radiogroup" aria-label="健康模式">
            <button v-for="m in modeCards" :key="m.value" type="button" class="adr-mode" :class="[m.tone, { active: draft.health.mode===m.value }]" @click="draft.health.mode=m.value">
              <span class="adr-mode-dot" />
              <span class="font-medium">{{ m.title }}</span>
              <span class="mt-1 block text-[11px] leading-4 opacity-80">{{ m.desc }}</span>
            </button>
          </div>

          <div v-if="draft.health.mode!=='off'" class="mt-5 space-y-4 border-t border-gray-100 pt-5 dark:border-dark-700">
            <label class="block text-xs font-medium text-gray-600 dark:text-gray-300">模型名（每行一个，最多 20 个）
              <textarea v-model="modelText" required rows="3" class="input mt-1.5 font-mono text-[13px]" placeholder="gpt-5.1" />
            </label>
            <p class="text-xs leading-6 text-gray-500">{{ scoped ? '仅统计这个用户在当前分组使用该账号的调用。' : groupMode ? '按分组内各账号和模型分别统计；' : '按账号和模型统计，' }}映射到同一上游模型的别名共用结果。</p>

            <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
              <label class="adr-field">统计最近几分钟<input v-model.number="draft.health.window_minutes" type="number" min="1" max="60" required class="input mt-1.5" /></label>
              <label class="adr-field">至少多少次请求<input v-model.number="draft.health.min_samples" type="number" min="10" max="100000" required class="input mt-1.5" /></label>
              <label class="adr-field">成功率低于 %（关停）<input v-model.number="draft.health.min_success_rate" type="number" step="0.1" min="0.1" max="99.9" required class="input mt-1.5" /></label>
              <label class="adr-field">恢复成功率 ≥ %<input v-model.number="draft.health.recover_min_success_rate" type="number" step="0.1" min="0.1" max="99.9" required class="input mt-1.5" /></label>
              <label class="adr-field">持续多少秒<input v-model.number="draft.health.bad_seconds" type="number" min="30" max="3600" required class="input mt-1.5" /></label>
              <label class="adr-field">暂停后等待多少秒<input v-model.number="draft.health.cooldown_seconds" type="number" min="60" max="86400" required class="input mt-1.5" /></label>
              <label class="adr-field">连续确认多少次恢复<input v-model.number="draft.health.recovery_probes" type="number" min="2" max="10" required class="input mt-1.5" /></label>
              <label class="adr-field sm:col-span-2 lg:col-span-2">无流量时的恢复检测接口
                <select v-model="draft.health.recovery_api_mode" class="input mt-1.5">
                  <option value="responses">Responses</option>
                  <option value="chat_completions">Chat Completions</option>
                </select>
              </label>
            </div>
            <div class="rounded-xl bg-amber-50/80 px-3 py-2.5 text-xs leading-5 text-amber-800 dark:bg-amber-950/30 dark:text-amber-200">
              有真实流量时优先按成功率自动恢复；窗口内样本不够才走主动探测（可能产生少量上游费用）。原账号停用、到期或不在开放时段时不做恢复检测。
            </div>
          </div>
        </section>
      </fieldset>

      <div class="adr-actions">
        <div class="flex flex-wrap items-center gap-3">
          <button class="btn btn-primary" :disabled="busy">{{ busy ? '保存中…' : saveLabel }}</button>
          <button type="button" class="btn btn-secondary" :disabled="busy||loading" @click="load">重新读取</button>
          <span v-if="saved" role="status" class="inline-flex items-center gap-1.5 rounded-full bg-emerald-50 px-2.5 py-1 text-xs font-medium text-emerald-700 dark:bg-emerald-950/40 dark:text-emerald-300">已保存 · 其他实例最多 30 秒同步</span>
        </div>
        <p class="text-xs text-gray-500">保存规则会重新累计成功率，并按新规则判断是否暂停。</p>
      </div>

      <section v-if="status" class="adr-card space-y-3">
        <div class="flex flex-wrap items-center gap-2">
          <p class="text-sm font-medium text-gray-900 dark:text-gray-100">运行状态</p>
          <span class="adr-chip" :class="status.schedule_allowed || !draft.schedule.enabled ? 'on' : 'warn'">
            定时时段：{{ !draft.schedule.enabled ? '未限制' : status.schedule_allowed ? '当前允许新请求' : '当前暂停新请求' }}
          </span>
        </div>
        <p v-if="!status.runtime_available" class="rounded-lg bg-amber-50 px-3 py-2 text-xs text-amber-700 dark:bg-amber-950/30 dark:text-amber-200">实时状态暂不可用，不能据此判断账号正常。</p>
        <div v-for="(state, model) in status.states" :key="model" class="adr-state">
          <div class="flex flex-wrap items-center gap-2">
            <span class="font-medium text-gray-900 dark:text-gray-100">{{ model }}</span>
            <span class="adr-phase" :data-phase="state.phase">{{ phaseText(state.phase) }}</span>
            <span class="text-xs text-gray-500">{{ state.samples ? `${(100*state.success/state.samples).toFixed(1)}% / ${state.samples} 次` : '样本不足' }}</span>
          </div>
          <p class="mt-1.5 text-xs leading-5 text-gray-500">{{ state.reason }}<span v-if="state.next_probe_at"> · 下次恢复检测 {{ new Date(state.next_probe_at*1000).toLocaleString() }}</span></p>
        </div>
        <details v-if="status.events.length" class="rounded-xl border border-gray-100 dark:border-dark-700">
          <summary class="cursor-pointer px-3 py-2 text-xs font-medium text-gray-600 dark:text-gray-300">自动规则记录（最近 100 条）</summary>
          <div class="max-h-56 overflow-auto border-t border-gray-100 dark:border-dark-700">
            <div v-for="(event,i) in status.events" :key="i" class="border-b border-gray-50 px-3 py-2 text-xs text-gray-600 last:border-0 dark:border-dark-800 dark:text-gray-400">
              {{ new Date(event.updated_at*1000).toLocaleString() }} · {{ event.model }} · {{ phaseText(event.phase) }} · {{ event.reason }}
            </div>
          </div>
        </details>
      </section>
    </form>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch, onBeforeUnmount } from 'vue'
import Select from '@/components/common/Select.vue'
import * as accounts from '@/api/admin/accounts'
import * as groupsAPI from '@/api/admin/groups'
import * as dispatch from '@/api/admin/accountDispatch'
import { extractApiErrorMessage } from '@/utils/apiError'
const emit=defineEmits<{(e:'busy',value:boolean):void}>()
const props=defineProps<{accountId?:number;accountName?:string;groupId?:number;userId?:number}>()
const scoped=computed(()=>!!props.groupId&&!!props.userId)
const fixedGroup=computed(()=>!!props.groupId&&!props.userId&&!props.accountId)
const targetKind=ref<'account'|'group'>(fixedGroup.value?'group':'account')
const groupMode=computed(()=>!scoped.value && (fixedGroup.value || targetKind.value==='group'))
const titleText=computed(()=>scoped.value?'专属账号自动规则':groupMode.value?'分组自动规则':'账号自动规则')
const helpText=computed(()=>scoped.value?'只限制当前分组中这个用户使用此账号，不影响其他用户。账号原有全局限制仍然有效。':groupMode.value?'规则对分组内可调度的 OpenAI API Key 账号生效（可勾选含专属账号）；':'独立 OpenAI API Key 文本账号。规则对该账号所在的所有分组生效；')
const saveLabel=computed(()=>groupMode.value?'保存分组规则':'保存账号规则')
const selected=ref(''), selectedGroup=ref(''), options=ref<{value:string;label:string}[]>([]), groupOptions=ref<{value:string;label:string}[]>([])
const searching=ref(false), searchingGroups=ref(false), loading=ref(false), busy=ref(false), saved=ref(false), error=ref(''), modelText=ref('')
const draft=ref<dispatch.DispatchPolicy|null>(null),status=ref<dispatch.DispatchView|null>(null)
const scheduleWindows=ref<dispatch.DispatchWindow[]>([{start:'08:00',end:'02:00'}])
const weekdayOptions=[{value:1,label:'一'},{value:2,label:'二'},{value:3,label:'三'},{value:4,label:'四'},{value:5,label:'五'},{value:6,label:'六'},{value:0,label:'日'}]
const modeCards=[
  { value:'off' as const, title:'关闭', desc:'不自动处理成功率', tone:'tone-off' },
  { value:'observe' as const, title:'仅观察', desc:'记录达标但不暂停', tone:'tone-observe' },
  { value:'active' as const, title:'正式启用', desc:'达标后自动暂停派发', tone:'tone-active' },
]
const modeBadgeLabel=computed(()=>{
  const m=draft.value?.health.mode
  if(m==='observe') return '观察'
  if(m==='active') return '正式'
  if(m==='off') return '关闭'
  return '未载入'
})
const modeBadgeClass=computed(()=>{
  const m=draft.value?.health.mode
  if(m==='observe') return 'badge-observe'
  if(m==='active') return 'badge-active'
  if(m==='off') return 'badge-off'
  return 'badge-off'
})
const healthShort=computed(()=>{
  const m=draft.value?.health.mode
  if(m==='observe') return '观察'
  if(m==='active') return '正式'
  return '关闭'
})
const healthPillClass=computed(()=>{
  const m=draft.value?.health.mode
  if(m==='active') return 'pill-active'
  if(m==='observe') return 'pill-observe'
  return ''
})
let searchRequest:AbortController|undefined,groupSearchRequest:AbortController|undefined,readRequest:AbortController|undefined,disposed=false
function ensureRecoverRate(p:dispatch.DispatchPolicy){
  if(!p.health.recover_min_success_rate||p.health.recover_min_success_rate<=0){
    const v=(p.health.min_success_rate||85)+5
    p.health.recover_min_success_rate=v>=100?99.9:v
  }
}
function syncWindowsFromDraft(){
  if(!draft.value)return
  const s=draft.value.schedule
  if(s.windows&&s.windows.length){scheduleWindows.value=s.windows.map(w=>({start:w.start,end:w.end}));return}
  scheduleWindows.value=[{start:s.start||'08:00',end:s.end||'02:00'}]
}
function applyWindowsToPolicy(policy:dispatch.DispatchPolicy){
  const windows=scheduleWindows.value.map(w=>({start:w.start,end:w.end}))
  policy.schedule.windows=windows
  policy.schedule.start=windows[0]?.start||'08:00'
  policy.schedule.end=windows[0]?.end||'02:00'
}
function addWindow(){if(scheduleWindows.value.length<8)scheduleWindows.value.push({start:'09:00',end:'17:00'})}
function removeWindow(i:number){if(scheduleWindows.value.length>1)scheduleWindows.value.splice(i,1)}
function toggleWeekday(day:number, ev:Event){
  if(!draft.value)return
  const checked=(ev.target as HTMLInputElement).checked
  const cur=new Set(draft.value.schedule.weekdays||[])
  if(checked)cur.add(day);else cur.delete(day)
  draft.value.schedule.weekdays=[...cur].sort((a,b)=>a-b)
}
async function search(query=''){
  searchRequest?.abort();const current=new AbortController();searchRequest=current;searching.value=true
  try{const res=await accounts.list(1,50,{platform:'openai',type:'apikey',search:query,lite:'true'},{signal:current.signal});if(!current.signal.aborted)options.value=res.items.map(a=>({value:String(a.id),label:`${a.name} (#${a.id})`}))}catch(e){if(!current.signal.aborted)error.value=extractApiErrorMessage(e,'账号搜索失败')}finally{if(searchRequest===current)searching.value=false}
}
async function searchGroups(query=''){
  groupSearchRequest?.abort();const current=new AbortController();groupSearchRequest=current;searchingGroups.value=true
  try{
    const res=await groupsAPI.getAllIncludingInactive()
    if(current.signal.aborted)return
    const q=query.trim().toLowerCase()
    groupOptions.value=res.filter(g=>g.platform==='openai').filter(g=>!q||`${g.name} ${g.id}`.toLowerCase().includes(q)).slice(0,50).map(g=>({value:String(g.id),label:`${g.name} (#${g.id})`}))
  }catch(e){if(!current.signal.aborted)error.value=extractApiErrorMessage(e,'分组搜索失败')}
  finally{if(groupSearchRequest===current)searchingGroups.value=false}
}
async function load(){
  readRequest?.abort();draft.value=null;status.value=null;error.value='';saved.value=false
  const current=new AbortController();readRequest=current;loading.value=true
  try{
    let res:dispatch.DispatchView
    if(scoped.value){
      if(!selected.value)return
      res=await dispatch.getScoped(Number(selected.value),props.groupId!,props.userId!,current.signal)
    }else if(groupMode.value){
      const gid=fixedGroup.value?props.groupId!:Number(selectedGroup.value)
      if(!gid)return
      res=await dispatch.getGroup(gid,current.signal)
    }else{
      if(!selected.value)return
      res=await dispatch.get(Number(selected.value),current.signal)
    }
    if(!current.signal.aborted){
      ensureRecoverRate(res.policy)
      status.value=res;draft.value=structuredClone(res.policy);modelText.value=res.policy.health.models.join('\n');syncWindowsFromDraft()
    }
  }catch(e){if(!current.signal.aborted)error.value=extractApiErrorMessage(e,'规则读取失败')}
  finally{if(readRequest===current)loading.value=false}
}
async function save(){
  if(!draft.value||busy.value)return;busy.value=true;emit('busy',true);error.value='';saved.value=false
  try{
    const policy=JSON.parse(JSON.stringify(draft.value)) as dispatch.DispatchPolicy
    policy.health.models=modelText.value.split(/\n|,/).map(s=>s.trim()).filter(Boolean)
    applyWindowsToPolicy(policy)
    ensureRecoverRate(policy)
    let result:dispatch.DispatchView
    if(scoped.value){result=await dispatch.saveScoped(policy)}
    else if(groupMode.value){
      policy.target_type='group'
      policy.account_id=0
      policy.target_group_id=fixedGroup.value?props.groupId!:Number(selectedGroup.value)
      policy.group_id=undefined;policy.user_id=undefined
      result=await dispatch.saveGroup(policy)
    }else{
      policy.target_type='account'
      policy.target_group_id=undefined
      policy.include_dedicated=undefined
      result=await dispatch.save(policy)
    }
    if(disposed)return
    ensureRecoverRate(result.policy)
    status.value=result;draft.value=structuredClone(result.policy);syncWindowsFromDraft();saved.value=true
  }catch(e){if(!disposed)error.value=extractApiErrorMessage(e,'保存失败，输入已保留；版本冲突时请重新读取')}
  finally{busy.value=false;emit('busy',false)}
}
function phaseText(phase:string){return ({warming:'样本不足',healthy:'正常',warning:'持续观察',would_pause:'已达到暂停条件（仅观察）',paused:'自动暂停',recovering:'恢复中（真实流量或探测）'} as Record<string,string>)[phase]||phase}
watch(selected,()=>{if(!busy.value&&!groupMode.value)void load()})
watch(selectedGroup,()=>{if(!busy.value&&groupMode.value)void load()})
watch(targetKind,()=>{draft.value=null;status.value=null;error.value='';if(groupMode.value){if(!fixedGroup.value)void searchGroups();void load()}else{if(!props.accountId)void search();void load()}})
onBeforeUnmount(()=>{disposed=true;searchRequest?.abort();groupSearchRequest?.abort();readRequest?.abort()})
watch(()=>[props.accountId,props.groupId,props.userId],()=>{
  if(fixedGroup.value){targetKind.value='group';selectedGroup.value=String(props.groupId);void load();return}
  if(props.accountId){if(selected.value===String(props.accountId))void load();else selected.value=String(props.accountId)}
},{immediate:true})
if(!props.accountId&&!fixedGroup.value)void search()
if(fixedGroup.value||(!props.accountId&&!scoped.value)){/* group search lazy on toggle */}
</script>

<style scoped>
.adr-hero {
  position: relative;
  overflow: hidden;
  border-radius: 1rem;
  border: 1px solid rgb(229 231 235);
  background: linear-gradient(135deg, rgba(99,91,255,0.08), rgba(122,240,196,0.06) 45%, rgba(255,255,255,0.9));
  padding: 1.1rem 1.15rem 1.15rem;
}
.dark .adr-hero {
  border-color: rgb(55 65 81);
  background: linear-gradient(135deg, rgba(99,91,255,0.16), rgba(15,23,42,0.92) 55%, rgba(30,41,59,0.9));
}
.adr-hero-accent {
  position: absolute;
  inset: 0 auto 0 0;
  width: 4px;
  background: linear-gradient(180deg, #635bff, #7af0c4);
}
.adr-badge {
  display: inline-flex;
  align-items: center;
  border-radius: 999px;
  padding: 0.15rem 0.55rem;
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.02em;
}
.badge-off { background: rgb(243 244 246); color: rgb(75 85 99); }
.badge-observe { background: rgb(254 243 199); color: rgb(146 64 14); }
.badge-active { background: rgb(209 250 229); color: rgb(4 120 87); }
.dark .badge-off { background: rgb(31 41 55); color: rgb(209 213 219); }
.dark .badge-observe { background: rgba(146, 64, 14, 0.35); color: rgb(253 230 138); }
.dark .badge-active { background: rgba(4, 120, 87, 0.35); color: rgb(167 243 208); }
.adr-stat-pills { display: flex; flex-wrap: wrap; gap: 0.4rem; }
.adr-pill {
  border-radius: 999px;
  border: 1px solid rgb(229 231 235);
  background: rgba(255,255,255,0.75);
  padding: 0.2rem 0.6rem;
  font-size: 11px;
  color: rgb(75 85 99);
}
.dark .adr-pill { border-color: rgb(55 65 81); background: rgba(15,23,42,0.6); color: rgb(209 213 219); }
.pill-observe { border-color: rgb(252 211 77); color: rgb(146 64 14); }
.pill-active { border-color: rgb(110 231 183); color: rgb(4 120 87); }
.adr-segment {
  display: inline-flex;
  border-radius: 0.9rem;
  border: 1px solid rgb(229 231 235);
  background: rgb(249 250 251);
  padding: 0.25rem;
  gap: 0.25rem;
}
.dark .adr-segment { border-color: rgb(55 65 81); background: rgb(17 24 39); }
.adr-segment-btn {
  border-radius: 0.7rem;
  padding: 0.45rem 0.9rem;
  font-size: 0.8125rem;
  font-weight: 500;
  color: rgb(75 85 99);
}
.adr-segment-btn.active {
  background: white;
  color: rgb(17 24 39);
  box-shadow: 0 1px 2px rgba(0,0,0,0.06);
}
.dark .adr-segment-btn { color: rgb(156 163 175); }
.dark .adr-segment-btn.active { background: rgb(31 41 55); color: rgb(243 244 246); }
.adr-card {
  border-radius: 1rem;
  border: 1px solid rgb(229 231 235);
  background: white;
  padding: 1rem 1.1rem;
}
.dark .adr-card { border-color: rgb(55 65 81); background: rgb(17 24 39); }
.adr-card-label { margin-bottom: 0.5rem; font-size: 0.75rem; font-weight: 600; color: rgb(75 85 99); }
.dark .adr-card-label { color: rgb(209 213 219); }
.adr-check { width: 1rem; height: 1rem; accent-color: #635bff; }
.adr-chip {
  display: inline-flex;
  align-items: center;
  border-radius: 999px;
  padding: 0.15rem 0.55rem;
  font-size: 11px;
  font-weight: 600;
}
.adr-chip.on { background: rgb(209 250 229); color: rgb(4 120 87); }
.adr-chip.off { background: rgb(243 244 246); color: rgb(107 114 128); }
.adr-chip.warn { background: rgb(254 243 199); color: rgb(146 64 14); }
.dark .adr-chip.on { background: rgba(4,120,87,0.3); color: rgb(167 243 208); }
.dark .adr-chip.off { background: rgb(31 41 55); color: rgb(156 163 175); }
.dark .adr-chip.warn { background: rgba(146,64,14,0.35); color: rgb(253 230 138); }
.adr-day {
  display: inline-flex;
  min-width: 2rem;
  cursor: pointer;
  align-items: center;
  justify-content: center;
  border-radius: 0.65rem;
  border: 1px solid rgb(229 231 235);
  padding: 0.35rem 0.55rem;
  font-size: 12px;
  color: rgb(75 85 99);
  user-select: none;
}
.adr-day.on {
  border-color: #635bff;
  background: rgba(99,91,255,0.12);
  color: #4338ca;
  font-weight: 600;
}
.dark .adr-day { border-color: rgb(55 65 81); color: rgb(209 213 219); }
.dark .adr-day.on { border-color: #7a73ff; background: rgba(122,115,255,0.18); color: #c7d2fe; }
.adr-window {
  display: grid;
  gap: 0.75rem;
  grid-template-columns: auto 1fr 1fr auto;
  align-items: end;
  border-radius: 0.85rem;
  background: rgb(249 250 251);
  padding: 0.75rem;
}
.dark .adr-window { background: rgb(15 23 42); }
.adr-window-idx {
  display: flex;
  height: 2.35rem;
  width: 2.35rem;
  align-items: center;
  justify-content: center;
  border-radius: 0.7rem;
  background: white;
  font-size: 12px;
  font-weight: 700;
  color: #635bff;
  border: 1px solid rgb(229 231 235);
}
.dark .adr-window-idx { background: rgb(31 41 55); border-color: rgb(55 65 81); color: #a5b4fc; }
.adr-mode {
  text-align: left;
  border-radius: 0.9rem;
  border: 1px solid rgb(229 231 235);
  padding: 0.85rem 0.9rem;
  transition: border-color .15s, box-shadow .15s, background .15s;
}
.dark .adr-mode { border-color: rgb(55 65 81); }
.adr-mode-dot {
  display: inline-block;
  width: 0.5rem;
  height: 0.5rem;
  margin-bottom: 0.45rem;
  border-radius: 999px;
  background: currentColor;
}
.adr-mode.tone-off { color: rgb(107 114 128); }
.adr-mode.tone-observe { color: rgb(180 83 9); }
.adr-mode.tone-active { color: rgb(4 120 87); }
.adr-mode.active.tone-off { border-color: rgb(156 163 175); background: rgb(249 250 251); box-shadow: inset 0 0 0 1px rgb(156 163 175); }
.adr-mode.active.tone-observe { border-color: rgb(245 158 11); background: rgb(255 251 235); box-shadow: inset 0 0 0 1px rgb(245 158 11); }
.adr-mode.active.tone-active { border-color: rgb(16 185 129); background: rgb(236 253 245); box-shadow: inset 0 0 0 1px rgb(16 185 129); }
.dark .adr-mode.active.tone-off { background: rgb(31 41 55); }
.dark .adr-mode.active.tone-observe { background: rgba(146,64,14,0.25); }
.dark .adr-mode.active.tone-active { background: rgba(4,120,87,0.22); }
.adr-field { display: block; font-size: 12px; font-weight: 500; color: rgb(75 85 99); }
.dark .adr-field { color: rgb(209 213 219); }
.adr-actions {
  display: flex;
  flex-direction: column;
  gap: 0.6rem;
  border-radius: 1rem;
  border: 1px solid rgb(229 231 235);
  background: rgb(249 250 251);
  padding: 0.9rem 1rem;
}
.dark .adr-actions { border-color: rgb(55 65 81); background: rgb(15 23 42); }
.adr-state {
  border-radius: 0.85rem;
  background: rgb(249 250 251);
  padding: 0.75rem 0.9rem;
}
.dark .adr-state { background: rgb(15 23 42); }
.adr-phase {
  display: inline-flex;
  border-radius: 999px;
  padding: 0.1rem 0.5rem;
  font-size: 11px;
  font-weight: 600;
  background: rgb(229 231 235);
  color: rgb(55 65 81);
}
.adr-phase[data-phase='healthy'] { background: rgb(209 250 229); color: rgb(4 120 87); }
.adr-phase[data-phase='warning'],
.adr-phase[data-phase='would_pause'],
.adr-phase[data-phase='recovering'] { background: rgb(254 243 199); color: rgb(146 64 14); }
.adr-phase[data-phase='paused'] { background: rgb(254 226 226); color: rgb(185 28 28); }
.adr-phase[data-phase='warming'] { background: rgb(224 231 255); color: rgb(67 56 202); }
.sr-only {
  position: absolute;
  width: 1px;
  height: 1px;
  padding: 0;
  margin: -1px;
  overflow: hidden;
  clip: rect(0,0,0,0);
  white-space: nowrap;
  border: 0;
}
@media (max-width: 640px) {
  .adr-window { grid-template-columns: 1fr 1fr; }
  .adr-window-idx { display: none; }
}
</style>
