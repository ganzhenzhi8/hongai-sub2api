<template>
  <AppLayout>
    <div class="space-y-5" data-testid="routing-management">
      <header class="flex flex-wrap items-start justify-between gap-3">
        <div><h1 class="text-2xl font-semibold text-gray-900 dark:text-gray-100">调度管理</h1><p class="mt-1 text-sm text-gray-500">分组策略、用户专属上游、调度解释，在这里统一管理。</p></div>
        <span class="rounded-full bg-emerald-50 px-3 py-1.5 text-xs text-emerald-700 dark:bg-emerald-900/20 dark:text-emerald-300">设置保存后对新请求生效</span>
      </header>
      <p v-if="groupError" role="alert" class="rounded-xl bg-red-50 p-4 text-red-700">{{ groupError }} <button class="underline" @click="loadGroups">重新加载分组</button></p>
      <div class="grid items-start gap-5 lg:grid-cols-[240px_minmax(0,1fr)]">
        <aside class="rounded-2xl border border-gray-200 bg-white p-3 dark:border-dark-700 dark:bg-dark-800">
          <input v-model="groupQuery" class="input w-full" placeholder="搜索分组名称 / ID" aria-label="搜索分组" />
          <p class="px-2 py-3 text-xs text-gray-400">OpenAI 分组 · {{ groups.length }} 个</p>
          <p v-if="groupsLoading" class="p-3 text-sm text-gray-500">正在加载分组…</p>
          <div class="max-h-[65vh] space-y-1 overflow-y-auto">
            <button v-for="item in filteredGroups" :key="item.id" type="button" :disabled="saving" class="w-full rounded-xl px-3 py-3 text-left transition-colors disabled:opacity-50" :class="item.id===group?.id ? 'bg-primary-50 text-primary-700 dark:bg-primary-900/20 dark:text-primary-300' : 'hover:bg-gray-50 dark:hover:bg-dark-700'" @click="selectGroup(item)">
              <span class="flex items-center justify-between gap-2"><span class="break-words text-sm font-medium">{{ item.name }}</span><span v-if="groupStates[item.id]?.active" class="h-2 w-2 shrink-0 rounded-full bg-emerald-500" title="智能调度正式启用" role="img" aria-label="智能调度正式启用" /></span>
              <span v-if="groupStates[item.id]?.dedicated" class="mt-1 block text-xs text-emerald-600 dark:text-emerald-400">用户专属已开启</span>
            </button>
          </div>
        </aside>
        <main v-if="group" class="min-w-0 space-y-4">
          <div class="rounded-2xl border border-gray-200 bg-white p-5 dark:border-dark-700 dark:bg-dark-800">
            <h2 class="text-lg font-semibold">{{ group.name }}</h2><p class="mt-1 text-xs text-gray-500">先确定用户能用哪些上游，再在允许的范围内选择。计费仍按这个分组。</p>
            <nav class="mt-5 flex gap-2 overflow-x-auto" aria-label="调度管理栏目">
              <button v-for="item in tabs" :key="item.id" type="button" class="whitespace-nowrap rounded-lg px-4 py-2 text-sm font-medium" :class="tab===item.id ? 'bg-primary-600 text-white' : 'bg-gray-50 text-gray-600 dark:bg-dark-700 dark:text-gray-300'" :aria-pressed="tab===item.id" @click="tab=item.id">{{ item.name }}</button>
            </nav>
          </div>
          <section v-show="tab==='policy'" class="rounded-2xl border border-gray-200 bg-white p-5 dark:border-dark-700 dark:bg-dark-800">
            <GroupRoutingPolicyModal :key="group.id" :show="true" :group="group" embedded @busy="policyBusy=$event" @state="updatePolicyState" @saved="refresh" />
          </section>
          <section v-show="tab==='policy'" class="rounded-2xl border border-gray-200 bg-white p-5 dark:border-dark-700 dark:bg-dark-800">
            <UserUpstreamRoutesModal :key="group.id" :show="true" :group="group" embedded @busy="rulesBusy=$event" @state="updateDedicatedState" @changed="refresh" />
          </section>
          <section class="space-y-3">
            <details v-if="tab==='policy'" class="routing-disclosure rounded-2xl border border-gray-200 bg-white dark:border-dark-700 dark:bg-dark-800" @toggle="automationVisited=true"><summary><span class="disclosure-icon">◷</span><span><span class="block font-semibold">账号自动规则 · 定时 / 成功率</span><span class="mt-1 block text-xs font-normal text-gray-500">全局账号规则，对账号所在的所有分组生效</span></span><span class="disclosure-chevron">⌄</span></summary><AccountDispatchRulesPanel v-if="automationVisited" class="border-t border-gray-100 p-5 dark:border-dark-700" @busy="automationBusy=$event" /></details>
            <component :is="tab==='policy'?'details':'div'" :key="tab" class="routing-disclosure rounded-2xl border border-gray-200 bg-white dark:border-dark-700 dark:bg-dark-800" data-testid="routing-preview-disclosure" @toggle="onPreviewToggle">
            <summary v-if="tab==='policy'" aria-controls="routing-preview" :aria-expanded="previewOpen"><span class="disclosure-icon">◎</span><span><span class="block font-semibold">上游状态与规则预览</span><span class="mt-1 block text-xs font-normal text-gray-500">查看可用账号与选路原因，不发送请求、不扣费</span></span><span class="disclosure-chevron">⌄</span></summary>
            <div v-else class="flex items-center justify-between p-5"><h3 class="font-semibold">真实调度记录</h3></div>
            <div id="routing-preview" class="border-t border-gray-100 p-5 dark:border-dark-700">
            <div class="flex flex-wrap items-center justify-between gap-3"><p class="text-xs leading-6 text-gray-500">预览不发上游请求，不占用客户并发，不扣费。不是一次完整请求的最终选路保证。</p><button class="btn btn-secondary" :disabled="loading" @click="refresh">{{ loading ? '读取中…' : '刷新状态' }}</button></div>
            <form class="mt-4 flex flex-wrap items-end gap-3" @submit.prevent="applyFilters">
              <label class="min-w-[150px] flex-1 text-xs text-gray-500">模型<input v-model="model" maxlength="128" class="input mt-1 w-full" placeholder="留空看全部模型" /></label>
              <label class="w-36 text-xs text-gray-500">用户 ID<input v-model="userId" type="number" min="1" class="input mt-1 w-full" placeholder="留空看普通池" /></label>
              <template v-if="tab==='events'"><label class="w-36 text-xs text-gray-500">上游 ID<input v-model="accountId" type="number" min="1" class="input mt-1 w-full" placeholder="全部上游" /></label><label class="text-xs text-gray-500">记录时间<select v-model="minutes" class="input mt-1 block"><option value="15">最近15分钟</option><option value="30">最近30分钟</option><option value="120">最近2小时</option><option value="custom">自选开始时间</option></select></label><input v-if="minutes==='custom'" v-model="sinceCustom" type="datetime-local" class="input" aria-label="开始时间" /></template>
              <button class="btn btn-primary" :disabled="loading">{{ tab==='events' ? '查询记录' : '检查规则' }}</button>
            </form>
            <p v-if="error" role="alert" class="mt-4 rounded-lg bg-red-50 p-3 text-sm text-red-700 dark:bg-red-900/20">{{ error }} · 保留上次数据，请重试。</p>
            <div v-if="data" class="mt-4 flex flex-wrap gap-2 text-xs text-gray-500"><span class="rounded-full bg-gray-100 px-3 py-1 dark:bg-dark-700">{{ data.user_id ? `用户 #${data.user_id}` : '普通用户' }} · {{ data.pool==='dedicated' ? '专属上游池' : '原分组账号池' }}</span><span class="px-2 py-1">更新于 {{ formatTime(data.generated_at) }}</span><span v-if="!data.advanced_enabled" class="px-2 py-1 text-amber-600">全局高级调度未开启，暂无该调度器记录</span></div>
            <template v-if="tab==='policy'">
              <p class="mt-3 text-xs leading-5 text-gray-500">质量来自此实例最近约2分钟的真实调用，账号跨分组共享质量；选择模型后按该账号实际映射模型统计。没有样本显示“样本不足”，不当成100%成功。降权仍可能兜底使用。</p>
              <p v-if="data?.pool==='dedicated'" class="mt-2 text-xs text-amber-600">专属池不可用时不回普通池。此处检查账号与模型资格，不模拟客户余额、API Key权限、会话绑定和最终抢槽。</p>
              <div class="mt-4 overflow-x-auto"><table class="w-full min-w-[720px] text-left text-sm"><thead class="text-xs text-gray-500"><tr><th class="p-3">上游账户</th><th class="p-3">可用状态</th><th class="p-3">成功率 / 样本</th><th class="p-3">平均首字</th><th class="p-3">并发 / 排队</th></tr></thead><tbody><tr v-for="a in sortedAccounts" :key="a.id" class="border-t border-gray-100 dark:border-dark-700"><td class="p-3"><div class="font-medium">{{ a.name }}</div><div class="mt-1 text-xs text-gray-400">#{{ a.id }} · {{ a.source==='group' ? '本组账户' : '组外专属账户' }}</div></td><td class="p-3"><span :class="!a.eligible ? 'text-red-600' : a.degraded ? 'text-amber-600' : 'text-emerald-600'">{{ !a.eligible ? reasonText(a.reason) : a.degraded ? '质量告警 · 启用时降权' : a.samples<5 ? '样本不足' : '正常' }}</span></td><td class="p-3">{{ a.failure_rate===null ? '—' : `${((1-a.failure_rate)*100).toFixed(1)}%` }}<span class="ml-2 text-xs text-gray-400">{{ a.samples }}次</span></td><td class="p-3">{{ a.ttft_ms===null ? '—' : `${(a.ttft_ms/1000).toFixed(2)}秒` }}</td><td class="p-3">{{ a.load ? `${a.load.CurrentConcurrency} / ${a.concurrency>0?a.concurrency:'不限'} · ${a.load.WaitingCount}排队` : '暂不可用' }}</td></tr></tbody></table><p v-if="data&&!data.accounts.length" class="p-8 text-center text-sm text-gray-400">当前账号池为空，请检查账号或专属规则。</p></div>
            </template>
            <template v-if="tab==='events'">
              <p class="mt-3 rounded-lg bg-gray-50 p-3 text-xs leading-5 text-gray-500 dark:bg-dark-700">记录的是调度器选路，不代表请求最终成功或扣费。保留当前实例最近2小时、最多20,000条，重启后重新积累；高流量时实际可查看时间会更短。观察建议与实际选择分开显示；未经过此调度器的生图、视频等不在这里。</p>
              <div class="mt-4 space-y-3"><details v-for="event in data?.events || []" :key="event.id" class="rounded-xl border border-gray-200 p-3 dark:border-dark-700"><summary class="cursor-pointer list-none"><div class="flex flex-wrap justify-between gap-2 text-sm"><span class="font-medium">{{ event.account_name || '未选到可用上游' }} <span v-if="event.account_id" class="font-normal text-gray-400">#{{ event.account_id }}</span></span><span class="text-xs text-gray-400">{{ formatTime(event.time) }}</span></div><div class="mt-2 flex flex-wrap gap-3 text-xs text-gray-500"><span>用户 #{{ event.user_id }}</span><span>{{ event.model }}</span><span>{{ event.pool==='dedicated'?'专属池':'普通池' }}</span><span>{{ outcomeText(event.outcome) }}</span><span>{{ layerText(event.layer) }}</span></div></summary><div class="mt-3 space-y-2 border-t border-gray-100 pt-3 text-xs leading-5 text-gray-500 dark:border-dark-700"><p>{{ explanation(event) }}</p><p>候选数量：{{ event.candidates }} · 本次调度耗时：{{ event.latency_ms }}ms</p><p v-if="event.observation.proposed_account_id">原排序首选 #{{ event.observation.original_account_id }}；新策略建议 #{{ event.observation.proposed_account_id }}；实际分配 {{ event.account_id ? `#${event.account_id}` : '无' }}。</p><div v-for="rank in event.observation.ranks || []" :key="rank.account_id">候选 #{{ rank.account_id }} · 评分 {{ rank.score.toFixed(2) }} · {{ rank.samples }}个样本 · {{ rank.samples ? `失败率 ${(rank.failure_rate*100).toFixed(1)}%` : '样本不足' }} · {{ rank.degraded?'降权':'正常排序' }}</div><p v-if="event.observation.ranks?.length">仅展示排序前5个候选；最终还会检查容量与资格，评分第一不保证实际选中。</p></div></details><p v-if="data&&!data.events.length" class="p-8 text-center text-sm text-gray-400">当前条件下暂无调度记录；不会将无记录显示成零错误或100%成功。</p></div>
              <div v-if="data" class="mt-4 flex items-center justify-between text-sm"><span class="text-gray-500">匹配 {{ data.total }} 条 · 第 {{ page }} 页</span><div class="flex gap-2"><button class="btn btn-secondary" :disabled="page<=1||loading" @click="turnPage(-1)">上一页</button><button class="btn btn-secondary" :disabled="page*50>=data.total||loading" @click="turnPage(1)">下一页</button></div></div>
            </template>
            </div>
            </component>
          </section>
        </main>
        <p v-else-if="!groupsLoading" class="p-8 text-sm text-gray-500">请选择一个分组。</p>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import GroupRoutingPolicyModal from '@/components/admin/group/GroupRoutingPolicyModal.vue'
import UserUpstreamRoutesModal from '@/components/admin/group/UserUpstreamRoutesModal.vue'
import AccountDispatchRulesPanel from '@/components/admin/group/AccountDispatchRulesPanel.vue'
import * as groupsAPI from '@/api/admin/groups'
import * as diagnostics from '@/api/admin/routingDiagnostics'
import * as policyAPI from '@/api/admin/groupRoutingPolicy'
import * as routesAPI from '@/api/admin/userUpstreamRoutes'
import type { GroupRoutingPolicy } from '@/api/admin/groupRoutingPolicy'
import type { RoutingEvent } from '@/api/admin/routingDiagnostics'
import type { AdminGroup } from '@/types'
import { extractApiErrorMessage } from '@/utils/apiError'
const route=useRoute(),router=useRouter()
const groups=ref<AdminGroup[]>([]),group=ref<AdminGroup|null>(null),groupQuery=ref(''),groupError=ref(''),groupsLoading=ref(false)
const tabs=[{id:'policy',name:'分组调度'},{id:'events',name:'调度记录'}]
const tab=ref('policy'),previewOpen=ref(false),policyBusy=ref(false),rulesBusy=ref(false)
const automationBusy=ref(false)
const automationVisited=ref(false)
function onPreviewToggle(event: Event) { previewOpen.value=(event.currentTarget as HTMLDetailsElement).open }
const groupStates=ref<Record<number,{active?:boolean;dedicated?:boolean}>>({})
const stateVersions=new Map<string,number>()
const statusController=new AbortController()
function updatePolicyState(value:GroupRoutingPolicy){
  const key=`${value.group_id}:policy`;stateVersions.set(key,(stateVersions.get(key)||0)+1)
  groupStates.value[value.group_id]={...groupStates.value[value.group_id],active:value.mode==='active'&&value.advanced_scheduler_enabled}
}
function updateDedicatedState(id:number,enabled:boolean){
  const key=`${id}:rules`;stateVersions.set(key,(stateVersions.get(key)||0)+1)
  groupStates.value[id]={...groupStates.value[id],dedicated:enabled}
}
async function loadGroupStates(){
  const pending=groups.value.filter(g=>g.id!==group.value?.id)
  // Three bounded workers; only read small configuration endpoints, never probe upstreams.
  await Promise.all(Array.from({length:3},async()=>{
    while(pending.length&&!statusController.signal.aborted){
      const next=pending.shift();if(!next)return
      const id=next.id,pk=`${id}:policy`,rk=`${id}:rules`
      const pv=stateVersions.get(pk)||0
      try{const value=await policyAPI.get(id,statusController.signal);if(!disposed&&!statusController.signal.aborted&&(stateVersions.get(pk)||0)===pv)updatePolicyState(value)}catch{/* Unknown states must never appear enabled. */}
      if(statusController.signal.aborted)return
      const rv=stateVersions.get(rk)||0
      try{const value=await routesAPI.list(id,statusController.signal);if(!disposed&&!statusController.signal.aborted&&(stateVersions.get(rk)||0)===rv)updateDedicatedState(id,value.rules.some(r=>r.enabled))}catch{/* Retain the last confirmed state. */}
    }
  }))
}
const saving=computed(()=>policyBusy.value||rulesBusy.value||automationBusy.value)
const filteredGroups=computed(()=>groups.value.filter(g=>`${g.name} ${g.id}`.toLowerCase().includes(groupQuery.value.trim().toLowerCase())))
const model=ref(''),userId=ref(''),accountId=ref(''),minutes=ref('30'),sinceCustom=ref(''),page=ref(1)
const applied=ref<{user_id?:number;account_id?:number;model?:string;since?:string}>({})
const data=ref<diagnostics.RoutingDiagnostics|null>(null),loading=ref(false),error=ref('')
const sortedAccounts=computed(()=>[...(data.value?.accounts||[])].sort((a,b)=>Number(!a.eligible)*2+Number(a.eligible&&a.degraded)-(Number(!b.eligible)*2+Number(b.eligible&&b.degraded))))
let controller:AbortController|null=null,disposed=false
async function loadGroups(){groupsLoading.value=true;groupError.value='';try{const result=await groupsAPI.getAllIncludingInactive();if(disposed)return;groups.value=result.filter(g=>g.platform==='openai'&&![57,58,43].includes(g.id));const id=Number(route.query.group);group.value=groups.value.find(g=>g.id===id)||groups.value[0]||null;void loadGroupStates()}catch(e){if(!disposed)groupError.value=extractApiErrorMessage(e,'分组读取失败')}finally{groupsLoading.value=false}}
function selectGroup(value:AdminGroup){if(saving.value||group.value?.id===value.id)return;group.value=value;void router.replace({query:{...route.query,group:value.id}})}
async function refresh(){
  controller?.abort();if(!group.value)return;const active=new AbortController();controller=active;loading.value=true;error.value=''
  try{const result=await diagnostics.get(group.value.id,{...applied.value,page:page.value},active.signal);if(!active.signal.aborted)data.value=result}catch(e){if(!active.signal.aborted)error.value=extractApiErrorMessage(e,'状态加载失败')}finally{if(controller===active)loading.value=false}
}
function applyFilters(){
  const u=userId.value?Number(userId.value):undefined,a=accountId.value?Number(accountId.value):undefined
  if((u!==undefined&&(!Number.isSafeInteger(u)||u<1))||(a!==undefined&&(!Number.isSafeInteger(a)||a<1))){error.value='请输入有效的用户或上游 ID';return}
  const since=minutes.value==='custom'?new Date(sinceCustom.value):new Date(Date.now()-Number(minutes.value)*60000)
  if(Number.isNaN(since.getTime())||since.getTime()>Date.now()){error.value='请选择有效的开始时间';return}
  applied.value={user_id:u,account_id:tab.value==='events'?a:undefined,model:model.value.trim()||undefined,since:since.toISOString()};page.value=1;void refresh()
}
function turnPage(delta:number){page.value+=delta;void refresh()}
function formatTime(value:string){return new Date(value).toLocaleString('zh-CN',{hour12:false})}
function layerText(layer:string){return ({previous_response_id:'保持原回答上游',guardian_parent:'保持任务所属上游',session_hash:'会话绑定',load_balance:'候选调度'} as Record<string,string>)[layer]||'未完成选路'}
function outcomeText(value:string){return ({selected:'已分配上游',waiting:'等待上游容量',unavailable:'选路失败'} as Record<string,string>)[value]||value}
function explanation(e:RoutingEvent){const pool=e.pool==='dedicated'?'命中用户专属规则，只在专属池内选择。':'没有启用的用户专属规则，使用普通账号池。';const mode=e.mode==='observe'?'仅观察：新策略只给建议，不改变实际选路。':e.mode==='active'?'已启用分组智能排序，仍遵守模型、并发和会话限制。':'沿用原版调度。';return `${pool}${mode}${layerText(e.layer)}。`}
function reasonText(reason:string){return ({not_schedulable:'账号已停用 / 冷却 / 到期',oauth_only:'分组仅允许 OAuth',privacy_not_set:'不满足隐私要求',runtime_blocked:'运行时暂时限制',proxy_stream_quarantined:'代理流异常隔离',model_not_supported:'不支持此模型',channel_upstream_restricted:'渠道限制该上游模型',capability_mismatch:'不支持 Responses 文本端点',shadow_parent_unhealthy:'母账号不可用',user_upstream_route_restricted:'不在专属池'} as Record<string,string>)[reason]||reason}
watch(tab,value=>{previewOpen.value=false;if(value==='events')void refresh()})
watch(()=>group.value?.id,()=>{controller?.abort();data.value=null;page.value=1;policyBusy.value=false;rulesBusy.value=false;void refresh()})
watch(()=>route.query.group,value=>{const next=groups.value.find(g=>g.id===Number(value));if(next&&!saving.value)group.value=next})
onBeforeRouteLeave(()=>!saving.value)
onBeforeUnmount(()=>{disposed=true;controller?.abort();statusController.abort()})
void loadGroups()
</script>

<style scoped>
.routing-disclosure > summary { display:flex; align-items:center; gap:12px; padding:18px 20px; cursor:pointer; list-style:none; border-radius:16px; transition:background-color .15s; }
.routing-disclosure > summary::-webkit-details-marker { display:none; }
.routing-disclosure > summary:hover { background:rgb(148 163 184 / .06); }
.routing-disclosure > summary:focus-visible { outline:2px solid rgb(99 102 241 / .5); outline-offset:3px; }
.disclosure-icon { display:grid; place-items:center; width:36px; height:36px; flex-shrink:0; border-radius:12px; background:rgb(99 102 241 / .08); color:rgb(99 102 241); font-size:20px; }
.disclosure-chevron { margin-left:auto; color:rgb(148 163 184); transition:transform .15s; }
.routing-disclosure[open] > summary .disclosure-chevron { transform:rotate(180deg); }
@media (prefers-reduced-motion:reduce) { .routing-disclosure > summary, .disclosure-chevron { transition:none; } }
</style>
