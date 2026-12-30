<script setup>
import {computed, onActivated, onBeforeUnmount, onDeactivated, ref, watch} from 'vue'
import {ArrowUpRightIcon, ChevronDownIcon, RefreshCwIcon, SearchIcon, XIcon, CircleCheckIcon, CircleAlertIcon, MessagesSquareIcon, Link2Icon, GitBranchIcon, DatabaseIcon, Settings2Icon, ClockIcon, PackageIcon, ClipboardListIcon} from '@lucide/vue'
import {Accordion, AccordionContent, AccordionItem, AccordionTrigger, Button, Checkbox, Empty, EmptyDescription, EmptyHeader, EmptyTitle, Input, Spinner} from '../../shared/shadcn-ui.js'
import {associationResult,defaultSelection,pendingDraft,sessionRequest} from '../sessionAssociation.js'
import DevelopmentReport from './DevelopmentReport.vue'
import {codeReview} from '../developmentReport.js'
import WorkItemPicker from '../../deploy/components/WorkItemPicker.vue'
import ChangeEventList from '../../workbench/ChangeEventList.vue'
import {toast} from '../../shared/composables/toast.js'
import {api, openWorkspace, post, stamp} from '../api.js'
import {changeKinds} from '../workChangeOverview.js'
const props=defineProps({pending:Boolean,me:Object,workItemId:[Number,String]})
const ignored=ref(false),updating=ref('')
const search=ref(''),query=ref('')
const skipped=computed(()=>notice.value?.skipped||[])
const emit=defineEmits(['linked'])
const debugPath=(location.pathname.startsWith('/api/plugins/')?'/api/plugins/dbms':'')+'/api/workbench/dbms/debug-sql'
const debugRequest=(path,body)=>body===undefined?api(debugPath+path):post(debugPath+path,body)
const rows=ref([]),offset=ref(0),total=ref(0),expanded=ref(''),chosen=ref([]),picking=ref(false)
const error=ref(''),notice=ref(null),loading=ref(false),saving=ref(false),uncertain=ref(false)
const active=computed(()=>rows.value.find(row=>row.ref===expanded.value))
const reviews=computed(()=>new Map((active.value?.changes||[]).map(c=>[c.id,codeReview(active.value,c)])))
const eligible=c=>!ignored.value&&!props.workItemId&&pendingDraft(c)
const candidates=computed(()=>new Map(rows.value.map(row=>[row.ref,row.changes.filter(eligible).map(c=>c.id)])))
const pendingIDs=row=>candidates.value.get(row.ref)||[]
const disabled=computed(()=>loading.value||saving.value||uncertain.value)
const selection=computed(()=>active.value?pendingIDs(active.value).filter(id=>chosen.value.includes(id)):[])
const icons={code:GitBranchIcon,mysql:DatabaseIcon,redis:DatabaseIcon,nacos:Settings2Icon,elasticsearch:DatabaseIcon,xxl_job:ClockIcon,artifact:PackageIcon}
const status={draft:'草稿',ready:'已就绪',archived:'已归档'}
let request,hidden=false
function show(row){
 expanded.value=row?.ref||''
 chosen.value=row&&!props.workItemId?defaultSelection(row):[]
 picking.value=false
}
function choose(id,checked){
 chosen.value=checked?[...new Set([...chosen.value,id])]:chosen.value.filter(v=>v!==id)
}
async function load(start=0,keep=''){
 if(saving.value)return
 request?.abort()
 const current=request=new AbortController()
 loading.value=true;error.value=''
 try{
  const params=new URLSearchParams({offset:start,ignored:ignored.value,pending:props.pending,q:query.value})
  if(props.workItemId)params.set('work_item_id',props.workItemId)
  const response=await api('work-loops/sessions?'+params,{signal:current.signal})
  if(current.signal.aborted)return
  if(!Array.isArray(response.items))throw Error('当前平台未返回开发会话')
  if(start&&!response.items.length)return load(0)
  rows.value=response.items
  total.value=response.total
  offset.value=start
  const previous=active.value?.ref===keep?new Set(chosen.value):null
  show(rows.value.find(v=>v.ref===keep)||(!ignored.value&&!keep?rows.value[0]:null))
  if(keep)chosen.value=chosen.value.filter(id=>previous?.has(id)&&!skipped.value.some(s=>s.id===id))
  uncertain.value=false
 }catch(e){if(!current.signal.aborted){error.value=e.message;rows.value=[];total.value=0}}
 finally{if(request===current)loading.value=false}
}
function work(id){openWorkspace('research','#/work/'+id+'?action=preview')}
function change(id){openWorkspace('deploy','#/changes?tab=changes&item='+id)}
async function attach(id){
 picking.value=false
 if(!id||disabled.value||!selection.value.length||selection.value.length>100)return
 const {ref}=active.value
 saving.value=true;error.value='';notice.value=null
 try{
  const request=sessionRequest(active.value,selection.value,id)
  const result=await post('work-loops/sessions/attach',request)
  const receipt=associationResult(request,result)
  notice.value=receipt
  if(result.change_ids.length)emit('linked')
 }catch(e){uncertain.value=true;error.value=e.message+'。请刷新核对归属后再操作。';return}
 finally{saving.value=false}
 await load(offset.value,ref)
}
async function changeVisibility(row){
 if(disabled.value)return
 const next=!ignored.value
 saving.value=true;updating.value=row.ref;error.value='';notice.value=null
 try{
  const result=await post('work-loops/sessions/visibility',{ref:row.ref,revision:row.revision,ignored:next})
  if(result.ref!==row.ref||result.revision!==row.revision||result.ignored!==next)throw Error('未收到会话可见性回执')
  toast(next?'已忽略，可在「已忽略」中恢复。原变更保留。':'已恢复会话','success')
 }catch(e){uncertain.value=true;error.value=e.message+'。请刷新核对会话状态。';return}
 finally{saving.value=false;updating.value=''}
 await load(offset.value,expanded.value||row.ref)
}
function filter(){
 if(saving.value)return
 query.value=search.value.trim()
 notice.value=null;rows.value=[];show();load()
}
watch([()=>props.pending,()=>props.workItemId],()=>{ignored.value=false;search.value='';filter()},{immediate:true})
onDeactivated(()=>{hidden=true;request?.abort()})
onActivated(()=>{if(hidden){hidden=false;load(offset.value,expanded.value)}})
onBeforeUnmount(()=>request?.abort())
</script>

<template>
 <section aria-label="我的开发会话" class="sessions min-w-0 text-sm" :aria-busy="saving||loading">
  <div class="flex flex-wrap items-center gap-x-4 gap-y-2 pb-3">
   <h3 class="mr-auto flex items-center gap-2 font-semibold">
    {{ignored?'已忽略会话':workItemId?'我参与的开发会话':pending?'待归属会话':'我的开发会话'}}
    <span class="text-muted-foreground text-xs font-normal tabular-nums">{{total}} 组</span>
   </h3>
   <Button v-if="!workItemId" type="button" size="sm" :variant="ignored?'secondary':'ghost'" :aria-pressed="ignored" :disabled="saving" @click="ignored=!ignored;filter()">{{ignored?'返回会话':'已忽略'}}</Button>
   <form class="flex min-w-0 items-center gap-2" role="search" @submit.prevent="filter">
    <div class="relative min-w-0">
     <SearchIcon aria-hidden="true" class="absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground"/>
     <Input v-model="search" class="w-64 max-w-full bg-card pl-8 pr-8" aria-label="搜索会话" placeholder="搜索摘要或会话标识" :disabled="saving"/>
     <Button v-if="query||search" type="button" size="icon-sm" variant="ghost" class="absolute right-0.5 top-1/2 -translate-y-1/2" aria-label="清空搜索" :disabled="saving" @click="search='';filter()"><XIcon/></Button>
    </div>
    <Button variant="outline" type="submit" :disabled="saving">搜索</Button>
    <Button variant="ghost" size="icon" type="button" aria-label="刷新会话" title="刷新会话" :disabled="loading||saving" @click="load(offset,expanded)"><Spinner v-if="loading"/><RefreshCwIcon v-else/></Button>
   </form>
  </div>
  <div v-if="error" class="flex flex-wrap items-center gap-2 pb-3 text-destructive" role="alert">
   <CircleAlertIcon class="size-4"/><span class="min-w-0 break-words">{{error}}</span>
   <Button variant="outline" size="sm" :disabled="loading" @click="load(offset,expanded)">重新读取</Button>
  </div>
  <div v-if="notice" role="status" class="mb-3 flex items-start gap-2 rounded-lg border bg-card px-4 py-3">
   <div class="min-w-0 flex-1 space-y-1">
    <div v-if="notice.saved.length" class="flex flex-wrap items-center gap-x-2">
     <CircleCheckIcon class="size-4 text-emerald-700 dark:text-emerald-400"/>
     <strong>{{notice.saved.length}} 项已关联</strong>
     <Button size="sm" variant="link" class="h-auto px-0" @click="work(notice.target)">工作项 #{{notice.target}}<ArrowUpRightIcon/></Button>
     <span class="text-muted-foreground break-words">变更 {{notice.saved.map(id=>'#'+id).join('、')}}</span>
    </div>
    <div v-if="skipped.length" class="flex flex-wrap items-baseline gap-x-2">
     <strong class="flex items-center gap-2 text-amber-800 dark:text-amber-300"><CircleAlertIcon class="size-4"/>{{skipped.length}} 项待核对</strong>
     <span v-for="s in skipped" :key="s.id" class="break-words text-muted-foreground">变更 #{{s.id}} · {{s.reason}}</span>
    </div>
   </div>
   <Button size="icon-sm" variant="ghost" aria-label="收起结果" title="收起结果" @click="notice=null"><XIcon/></Button>
  </div>
  <Empty v-if="!rows.length&&!error" class="border bg-card"><EmptyHeader>
   <Spinner v-if="loading"/><MessagesSquareIcon v-else class="size-6 text-muted-foreground"/>
   <EmptyTitle>{{loading?'正在读取会话':query?'没有匹配的会话':ignored?'没有已忽略的会话':workItemId?'此工作项暂无我的开发会话':pending?'暂无待归属的会话草稿':'暂无可见会话'}}</EmptyTitle>
   <EmptyDescription v-if="!loading&&!query&&!workItemId&&!ignored">新上报的会话会显示在这里。已忽略的会话可从「已忽略」中恢复。</EmptyDescription>
   <Button v-if="!loading&&query" variant="outline" size="sm" @click="search='';filter()">清空搜索</Button>
  </EmptyHeader></Empty>
  <div v-if="rows.length" class="divide-y rounded-xl border bg-card text-card-foreground">
   <article v-for="row in rows" :key="row.ref" class="min-w-0">
    <div class="flex items-center pr-2">
    <button class="session-heading flex min-w-0 flex-1 items-center gap-3 px-4 py-3 text-left hover:bg-muted/50 focus-visible:outline-ring" type="button" :aria-expanded="row.ref===expanded" :disabled="saving" @click="show(row.ref===expanded?null:row)">
     <ChevronDownIcon class="size-4 shrink-0 text-muted-foreground motion-safe:transition-transform" :class="{'-rotate-90':row.ref!==expanded}"/>
     <span class="min-w-0 flex-1">
      <span class="block font-semibold [overflow-wrap:anywhere]">{{row.summary}}</span>
      <span v-if="row.ref===expanded" class="mt-1 block break-all text-xs text-muted-foreground">会话 {{row.ref}}</span>
     </span>
     <span class="session-meta flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground tabular-nums">
      <span v-if="row.ref!==expanded&&(row.report?.missing||row.report?.review)" class="text-amber-800 dark:text-amber-300">{{row.report.missing+row.report.review}} 项需处理</span>
      <span v-if="row.ref!==expanded&&row.suggested_work_item_id&&pendingIDs(row).length">建议关联 #{{row.suggested_work_item_id}}</span>
      <span v-if="pendingIDs(row).length" class="font-medium text-amber-800 dark:text-amber-300">{{pendingIDs(row).length}} 项待归属</span>
      <span v-if="pendingIDs(row).length!==row.changes.length||!row.changes.length">{{row.changes.length}} 项变更</span>
      <span>{{stamp(row.updated_at,{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit'})}}</span>
     </span>
    </button>
    <Button v-if="!workItemId" size="sm" variant="ghost" class="shrink-0 text-muted-foreground" :disabled="disabled" :title="ignored?'恢复到我的会话':'仅隐藏此会话，保留变更。新上报会自动恢复。'" :aria-label="(ignored?'恢复会话 ':'忽略会话 ')+row.ref" @click="changeVisibility(row)"><Spinner v-if="updating===row.ref"/>{{ignored?'恢复':'忽略'}}</Button>
    </div>
    <DevelopmentReport v-if="row.ref===expanded" :key="row.ref+'-'+row.revision" :row="row" :work-item-id="workItemId"/>
    <div v-if="row.ref===expanded" class="session-body border-t" :class="{'has-actions':pendingIDs(row).length}">
     <div class="change-list min-w-0">
      <p v-if="!row.changes.length" class="p-4 text-sm text-muted-foreground">尚未登记变更</p>
      <template v-else>
      <div v-if="pendingIDs(row).length" aria-hidden="true" class="change-entry selectable column-labels text-xs text-muted-foreground">
       <span class="change-title">变更内容</span><span class="change-kind">类型</span><span class="change-service">应用</span>
      </div>
      <ul class="divide-y">
       <li v-for="c in row.changes" :key="c.id" class="change-entry hover:bg-muted/40" :class="{'selectable':pendingIDs(row).length}">
        <div v-if="pendingIDs(row).length" class="tick">
         <Checkbox v-if="eligible(c)" :aria-label="'选择变更 #'+c.id" :model-value="chosen.includes(c.id)" :disabled="disabled||chosen.length>=100&&!chosen.includes(c.id)" @update:model-value="v=>choose(c.id,v===true)"/>
        </div>
        <div class="change-title min-w-0">
         <Button variant="link" class="h-auto max-w-full justify-start gap-2 px-0 py-0.5 text-left whitespace-normal [overflow-wrap:anywhere]" @click="change(c.id)">
          <span class="shrink-0 text-xs font-normal text-muted-foreground tabular-nums">#{{c.id}}</span>
          <span class="min-w-0">{{c.title}}</span>
         </Button>
         <p v-if="c.kind==='code'" class="mt-0.5 flex flex-wrap items-baseline gap-1.5 text-xs text-muted-foreground">
          <span class="shrink-0">登记分支</span>
          <code class="min-w-0 [overflow-wrap:anywhere]">{{c.source_branch||'待核对'}}</code>
          <span v-if="c.branch_issue" class="font-medium text-amber-800 dark:text-amber-300">{{c.branch_issue}}</span>
         </p>
         <Accordion v-if="reviews.get(c.id)?.length" type="single" collapsible class="mt-1 text-amber-800 dark:text-amber-300">
          <AccordionItem value="review">
           <AccordionTrigger class="max-w-fit gap-1 py-0.5 text-xs">{{c.branch_issue?'需求来源待核对':'代码待核对'}} · {{reviews.get(c.id).length}} 项</AccordionTrigger>
           <AccordionContent class="pb-1 text-xs">
            <p v-for="reason in reviews.get(c.id)" :key="reason" class="mt-1 leading-relaxed [overflow-wrap:anywhere]">{{reason}}</p>
           </AccordionContent>
          </AccordionItem>
         </Accordion>
         <div v-if="eligible(c)&&c.changed" class="flex items-center gap-1 text-xs text-amber-800 dark:text-amber-300">
          <CircleAlertIcon class="size-3.5 shrink-0"/>登记后有修改，请核对后勾选
         </div>
        </div>
        <div class="change-kind flex items-center gap-1.5 text-xs text-muted-foreground">
         <component :is="icons[c.kind]||ClipboardListIcon" class="size-3.5 shrink-0" aria-hidden="true"/>{{changeKinds[c.kind]||c.kind}}
        </div>
        <span class="change-service text-xs text-muted-foreground [overflow-wrap:anywhere]">{{c.service||'未指定应用'}}</span>
        <div v-if="!eligible(c)" class="change-state flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
         <template v-if="!workItemId"><Button v-for="id in c.work_item_ids" :key="id" variant="link" size="sm" class="h-auto p-0" @click="work(id)">工作项 #{{id}}<ArrowUpRightIcon/></Button></template>
         <span>{{status[c.status]||c.status}}</span>
        </div>
       </li>
      </ul>
      </template>
     </div>
     <aside v-if="pendingIDs(row).length" class="assignment min-w-0 bg-muted/40" aria-label="关联工作项">
      <div class="assignment-content px-4 py-3">
      <div class="flex flex-wrap items-center gap-2 text-xs">
       <span class="mr-auto inline-flex items-center gap-1.5 font-medium"><Link2Icon class="size-4"/>{{row.suggested_work_item_id?'Agent 建议关联':'关联工作项'}}</span>
       <span class="text-muted-foreground tabular-nums">已选 {{selection.length}} / {{pendingIDs(row).length}} 项</span>
       <Button v-if="selection.length||defaultSelection(row).length" size="sm" variant="link" class="h-auto p-0" :disabled="disabled" @click="chosen=selection.length?[]:defaultSelection(row)">{{selection.length?'取消选择':pendingIDs(row).length>100?'选前 100 项未修改草稿':'选择未修改项'}}</Button>
      </div>
      <template v-if="row.suggested_work_item_id">
       <Button variant="link" class="mt-2 h-auto max-w-full justify-start px-0 py-0.5 text-left font-semibold whitespace-normal [overflow-wrap:anywhere]" @click="work(row.suggested_work_item_id)">
        <span class="min-w-0">#{{row.suggested_work_item_id}} {{row.suggested_title}}</span><ArrowUpRightIcon/>
       </Button>
       <p v-if="row.reason" class="mt-1 text-xs leading-relaxed text-muted-foreground [overflow-wrap:anywhere]">{{row.reason}}</p>
      </template>
      <div class="mt-3 flex flex-wrap items-center gap-2">
       <Button v-if="row.suggested_work_item_id" :disabled="disabled||!selection.length" @click="attach(row.suggested_work_item_id)"><Spinner v-if="saving"/>关联至 #{{row.suggested_work_item_id}}</Button>
       <Button :variant="row.suggested_work_item_id?'outline':'default'" :disabled="disabled||!selection.length" @click="picking=true">{{row.suggested_work_item_id?'选择其他工作项':'关联需求或 Bug'}}</Button>
      </div>
      </div>
     </aside>
    </div>
   </article>
  </div>
  <div v-if="total>20" class="flex items-center justify-end gap-3 py-3">
   <Button size="sm" variant="outline" :disabled="loading||saving||!offset" @click="load(offset-20)">上一页</Button>
   {{offset/20+1}} / {{Math.ceil(total/20)}}
   <Button size="sm" variant="outline" :disabled="loading||saving||offset+20>=total" @click="load(offset+20)">下一页</Button>
  </div>
  <ChangeEventList v-if="pending&&!ignored" class="mt-4" :request="debugRequest"/>
  <WorkItemPicker :show="picking" purpose="session" :me="me" @close="picking=false" @confirm="items=>attach(items[0]?.id)"/>
 </section>
</template>
<style scoped>
.sessions { container: sessions / inline-size; }
.session-body { display:grid; grid-template-columns:minmax(0,1fr); }
.change-list { container: changes / inline-size; }
.change-entry {
 display:grid;
 grid-template-columns:minmax(0,1fr) 6rem minmax(6rem,22%) auto;
 grid-template-areas:"title kind service status";
 align-items:center;
 column-gap:1rem;
 row-gap:.25rem;
 padding:var(--console-table-cell-y,.75rem) 1rem;
}
.change-entry.selectable {
 grid-template-columns:1rem minmax(0,1fr) 6rem minmax(6rem,22%);
 grid-template-areas:"tick title kind service" ". status status status";
}
.change-entry.selectable:not(:has(.change-state)) {row-gap:0}
.change-entry.column-labels {padding-block:.5rem; background:color-mix(in oklab,var(--muted) 45%,transparent)}
.tick {grid-area:tick; display:flex}
.change-title {grid-area:title}
.change-kind {grid-area:kind}
.change-service {grid-area:service}
.change-state {grid-area:status}
.assignment {border-top:1px solid var(--border)}
@container sessions (min-width: 55rem) {
 .has-actions {grid-template-columns:minmax(0,1fr) minmax(21rem,32%)}
 .assignment {border-top:0; border-inline-start:1px solid var(--border)}
 .assignment-content {position:sticky; top:0}
}
@container sessions (max-width: 34rem) {
 .session-heading {display:grid; grid-template-columns:1rem minmax(0,1fr); row-gap:.5rem}
 .session-meta {grid-column:2}
 form {flex:1 1 100%}
 form>div {flex:1}
 form input {width:100%}
}
@container changes (max-width: 34rem) {
 .column-labels {display:none}
 .change-entry,.change-entry.selectable {
  grid-template-columns:auto minmax(0,1fr) minmax(0,35%);
  grid-template-areas:"title title title" "kind service status";
  column-gap:.75rem
 }
 .change-entry.selectable {
  grid-template-columns:1rem auto minmax(0,1fr);
  grid-template-areas:"tick title title" ". kind service" ". status status"
 }
 .change-entry.selectable:not(:has(.change-state)) {row-gap:.25rem; grid-template-areas:"tick title title" ". kind service"}
 .change-state {justify-self:end}
 .selectable .change-state {justify-self:start}
}
</style>
