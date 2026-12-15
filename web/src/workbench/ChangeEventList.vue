<script setup>
import {computed,ref,useId,onMounted,onBeforeUnmount,watch} from 'vue'
import {Accordion,AccordionContent,AccordionItem,AccordionTrigger,Badge,Button,Checkbox,Field,FieldLabel,Input} from '../shared/shadcn-ui.js'
import {formatUnixTime} from '../shared/datePresentation.js'
import SQLCode from '../shared/components/SQLCode.vue'
import {deliverySelection,receiptSummary,reviewState,sessionGroups} from './eventReview.js'

const props=defineProps({request:Function,workItemId:[Number,String],publication:Boolean,locked:Boolean,changes:Array})
const emit=defineEmits(['promoted','reviewed','writing'])
const events=ref([]), suggestions=ref({}), scripts=ref({}), selected=ref([]), separate=ref([])
const open=ref(props.publication?'events':''), history=ref(false), busy=ref(false), complete=ref(false)
const error=ref(''),notice=ref(''),destination=ref(''),intent=ref(''),verify=ref(''),reason=ref('')
const ignoring=ref(false)
const uid=useId()
const statuses={running:'执行中',success:'待整理',failed:'执行失败',partial:'部分生效',uncertain:'待核对'}
const summary=computed(()=>receiptSummary(events.value))
const hasPending=computed(()=>events.value.some(e=>['pending','uncertain'].includes(reviewState(e))||!props.workItemId&&!e.ignored_by))
const showAll=computed(()=>history.value || !hasPending.value)
const visible=computed(()=>events.value.filter(e=>showAll.value || (props.workItemId ? ['pending','uncertain'].includes(reviewState(e)) : !e.ignored_by)))
const groups=computed(()=>sessionGroups(visible.value,suggestions.value))
const selection=computed(()=>deliverySelection(events.value,selected.value,separate.value))
const changed=computed(()=>new Map((props.changes||[]).map(c=>[c.id,c])))
const chosen=computed(()=>events.value.filter(e=>selected.value.includes(e.operation_id)))
const canIgnore=computed(()=>chosen.value.every(e=>['success','failed'].includes(e.status)))
const eligible=e=>!e.promoted_change_id && !e.ignored_by && (!props.workItemId || e.status==='success')
const ids=rows=>rows.filter(eligible).map(e=>e.operation_id)
const all=rows=>ids(rows).every(id=>selected.value.includes(id))
const names=rows=>[...new Set(rows.map(e=>e.service+' / '+(e.tables?.join('、')||e.database)))].join('、')
const defaultIntent=computed(()=>('SQL 变更 · '+names(selection.value.chosen)).slice(0,300))
const overlaps=computed(()=>selection.value.chosen.some((e,i,rows)=>rows.slice(0,i).some(other=>
  e.digest!==other.digest && e.database===other.database && e.environment===other.environment &&
  e.tables?.some(table=>other.tables?.includes(table)))))
const defaultVerify='核对目标库执行回执、影响行数与预期数据'
const invalid=computed(()=>busy.value||props.locked||selected.value.length>100)
let disposed=false
onBeforeUnmount(()=>{disposed=true})
function clear(){
  selected.value=[];separate.value=[];ignoring.value=false;reason.value='';intent.value='';verify.value='';destination.value=''
}
function toggle(rows,checked){
  const toggled=new Set(ids(rows))
  selected.value=checked ? [...new Set([...selected.value,...toggled])] : selected.value.filter(id=>!toggled.has(id))
  separate.value=separate.value.filter(id=>selected.value.includes(id))
  if (!selected.value.length) clear()
  if (!canIgnore.value) ignoring.value=false
}
async function run(action){
  if (busy.value||props.locked) return
  busy.value=true;error.value=''
  try {await action()}
  catch (err){error.value=err.message}
  finally {busy.value=false}
}
async function fetchEvents(append=false){
  const params=new URLSearchParams(props.workItemId?{work_item_id:props.workItemId}:{unassigned_only:true,suggest:true})
  if (append) params.set('offset',events.value.length)
  const data=await props.request('?'+params)
  if(disposed)return
  const previous=append?events.value:[]
  events.value=[...new Map([...previous,...data.events].map(e=>[e.operation_id,e])).values()]
  suggestions.value={...(append?suggestions.value:{}),...data.suggestions}
  complete.value=!data.has_more
  if(!append){clear();scripts.value={}}
}
function refresh(){return run(()=>fetchEvents())}
onMounted(refresh)
watch(()=>props.changes,()=>{if(!selected.value.length)refresh()})
function expand(e){
  if(scripts.value[e.operation_id]!==undefined){delete scripts.value[e.operation_id];return}
  return run(async()=>{scripts.value[e.operation_id]=(await props.request('/'+e.operation_id)).sql})
}
function apply(action,operations=selected.value,work=Number(props.workItemId||destination.value)){
  if(!operations.length||operations.length>100)return
  return run(async()=>{
    notice.value=''
    const body={operation_ids:operations,work_item_id:work}
    if(action==='promote')Object.assign(body,{intent:intent.value.trim()||defaultIntent.value,verify:verify.value.trim()||defaultVerify,separate_operation_ids:separate.value})
    else if(action==='attach')body.unassigned_only=true
    else Object.assign(body,{decision:action,reason:reason.value.trim()})
    emit('writing',true)
    try{
      const result=await props.request(['ignore','restore'].includes(action)?'/review':'/'+action,body)
      const changes=[...new Set(result.events.map(e=>e.promoted_change_id).filter(Boolean))]
      notice.value=action==='promote'?'已定稿 '+changes.map(id=>'#'+id).join('、'):action==='attach'?'已关联到工作项 #'+work:action==='ignore'?'已忽略，执行回执已保留':'已恢复为候选'
      clear()
      if(action==='promote') emit('promoted',changes)
      await fetchEvents()
      if(complete.value)emit('reviewed',summary.value)
    } finally {emit('writing',false)}
  })
}
</script>

<template>
  <Accordion v-model="open" type="single" collapsible class="min-w-0 border-y text-sm" @update:model-value="v=>{if(v&&!selected.length)refresh()}">
    <AccordionItem value="events">
      <AccordionTrigger v-if="!publication" class="py-3">
        <span class="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
          <strong>{{workItemId?'SQL 调试记录':'待归属的调试记录'}}</strong>
          <span v-if="error" class="text-destructive">读取或操作失败，展开核对</span>
          <span v-else-if="busy&&!events.length">正在读取…</span>
          <template v-else>
            <span class="font-normal text-muted-foreground">
              {{complete?'':'已加载 '}}{{events.length}} 条
              <template v-if="workItemId"> · 定稿 {{summary.items}} 项<template v-if="summary.merged"> · 合并 {{summary.merged}} 次重复调试</template></template>
              <template v-else> · {{groups.length}} 组</template>
              <template v-if="summary.ignored"> · 已忽略 {{summary.ignored}} 条</template>
            </span>
            <Badge v-if="summary.pending" variant="secondary">{{summary.pending}} 条{{workItemId?'待整理':'待归属'}}</Badge>
            <span v-if="summary.uncertain">{{summary.uncertain}} 条执行结果待核对</span>
          </template>
        </span>
      </AccordionTrigger>
      <AccordionContent>
        <div class="max-h-[32rem] min-w-0 space-y-2 overflow-y-auto pr-1">
          <div class="flex flex-wrap items-center gap-2">
            <Button size="sm" variant="ghost" :disabled="busy||locked" @click="refresh">刷新</Button>
            <Button v-if="hasPending&&(summary.ignored||summary.promoted||workItemId&&summary.failed)" variant="ghost" size="sm" :disabled="busy||locked"
              @click="history=!history;clear()">{{showAll?'只看待处理':'查看全部记录'}}</Button>
            <span v-if="busy" role="status">处理中…</span>
            <span v-if="notice" role="status">{{notice}}</span>
          </div>
          <p v-if="error" role="alert" class="break-words text-destructive">{{error}}</p>
          <p v-if="!busy&&!error&&!events.length" class="text-muted-foreground">{{workItemId?'暂无开发 SQL 调试回执。':'暂无待关联记录。'}}</p>
          <section v-for="group in groups" :key="group.key" class="border-t py-2">
            <div class="flex flex-wrap items-center gap-2">
              <strong class="break-all">{{group.name}}</strong>
              <span class="text-muted-foreground">{{group.actor}} · {{formatUnixTime(group.start)}} · {{group.events.length}} 条</span>
              <Button v-if="ids(group.events).length" size="sm" variant="ghost" :disabled="busy||locked" @click="toggle(group.events,!all(group.events))">{{all(group.events)?'取消整组':'选中整组'}}</Button>
            </div>
            <div v-if="!workItemId && group.hint && ids(group.events).length" class="flex flex-wrap items-center gap-2 py-1">
              <span class="break-words">同会话已关联 #{{group.hint.id}} {{group.hint.title}}</span>
              <Button variant="outline" size="sm" :disabled="busy||locked||!!selected.length||ids(group.events).length>100" @click="apply('attach',ids(group.events),group.hint.id)">关联这 {{ids(group.events).length}} 条</Button>
            </div>
            <div v-for="row in group.rows" :key="row.event.operation_id" class="space-y-2 py-2">
              <div class="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
                <Checkbox v-if="eligible(row.event)" :aria-label="'选中 '+row.event.service+' '+row.event.operation_id" :disabled="busy||locked" :model-value="all(row.events)" @update:model-value="v=>toggle(row.events,v===true)"/>
                <span class="break-all font-medium">{{row.event.service}} · {{row.event.environment}} / {{row.event.database}} · {{row.event.tables?.join('、')}}</span>
                <span v-if="row.state==='promoted'">{{row.events.length}} 次调试 · 定稿 {{new Set(row.events.map(e=>e.promoted_change_id)).size}} 项</span>
                <template v-else>
                  <span v-if="row.events.length>1">{{row.events.length}} 次调试</span>
                  <span>{{row.event.ignored_by?'已忽略':statuses[row.event.status]}}</span>
                </template>
                <Button variant="ghost" size="sm" :disabled="busy||locked" @click="expand(row.event)">{{scripts[row.event.operation_id]===undefined?'查看 SQL':'收起 SQL'}}</Button>
                <Button v-if="row.event.ignored_by" variant="outline" size="sm" :disabled="busy||locked||!!selected.length" @click="apply('restore',[row.event.operation_id])">恢复</Button>
              </div>
              <p v-if="row.event.ignored_by" class="break-words text-muted-foreground">{{row.event.ignored_by}} · {{row.event.ignore_reason}}</p>
              <p v-if="row.state==='promoted'&&changed.get(row.event.promoted_change_id)?.summary" class="break-words text-muted-foreground">{{changed.get(row.event.promoted_change_id).summary.split('\n')[0]}}</p>
              <SQLCode v-if="scripts[row.event.operation_id]!==undefined" :content="scripts[row.event.operation_id]"/>
              <Accordion v-if="row.events.length>1||row.state==='promoted'||row.state==='uncertain'" type="single" collapsible>
                <AccordionItem value="history">
                  <AccordionTrigger class="py-1 text-xs">执行历史{{eligible(row.event)?' · 选择部分记录':''}}</AccordionTrigger>
                  <AccordionContent>
                    <div v-for="e in row.events" :key="e.operation_id" class="flex flex-wrap items-center gap-2 py-1 text-xs">
                      <Checkbox v-if="eligible(e)" :aria-label="'选择回执 '+e.operation_id" :model-value="selected.includes(e.operation_id)" :disabled="busy||locked" @update:model-value="v=>toggle([e],v===true)"/>
                      <span>{{formatUnixTime(e.started_at)}}</span><span class="break-all">{{e.operation_id}}</span>
                      <span v-if="e.promoted_change_id">#{{e.promoted_change_id}} {{e.separate_delivery?'单独定稿':''}}</span>
                      <span v-else-if="e.detail" class="break-words">{{e.detail}}</span>
                    </div>
                  </AccordionContent>
                </AccordionItem>
              </Accordion>
            </div>
          </section>
          <Button v-if="!complete&&events.length" variant="outline" size="sm" :disabled="busy||locked" @click="run(()=>fetchEvents(true))">加载更多记录</Button>
        </div>
        <form v-if="selected.length" class="space-y-2 border-t py-2" @submit.prevent="apply(ignoring?'ignore':workItemId?'promote':'attach')">
          <div class="flex flex-wrap items-center gap-2">
            <strong>已选 {{selected.length}} 条<template v-if="workItemId&&!ignoring"> · 按 {{selection.count}} 项交付</template></strong>
            <Button v-if="canIgnore" type="button" size="sm" variant="ghost" :disabled="busy||locked" @click="ignoring=!ignoring">{{ignoring?'返回':'忽略调试记录'}}</Button>
            <Button type="button" size="sm" variant="ghost" :disabled="busy||locked" @click="clear">取消选择</Button>
          </div>
          <Field v-if="ignoring"><FieldLabel :for="uid+'-reason'">忽略原因</FieldLabel><Input :id="uid+'-reason'" v-model="reason" required maxlength="500" :disabled="busy||locked" placeholder="例如，临时测试数据已清理"/></Field>
          <template v-else-if="workItemId">
            <p v-if="overlaps">不同脚本涉及同一张表，请核对先后顺序。</p>
            <Accordion type="multiple">
              <AccordionItem v-if="selection.repeated.length" value="times">
                <AccordionTrigger class="py-2">相同 SQL 默认合并 · 调整次数</AccordionTrigger>
                <AccordionContent>
                  <p class="pb-2 text-muted-foreground">勾选独立批次，其余相同记录按一次交付。</p>
                  <label v-for="e in selection.repeated" :key="e.operation_id" class="grid grid-cols-[auto_minmax(0,1fr)] items-center gap-2 py-1.5">
                    <Checkbox :disabled="busy||locked" :model-value="separate.includes(e.operation_id)" @update:model-value="v=>separate=v?[...separate,e.operation_id]:separate.filter(id=>id!==e.operation_id)"/>
                    <span class="flex flex-wrap items-center gap-x-3 gap-y-0.5">
                      <span class="break-all">{{names([e])}}</span>
                      <span class="whitespace-nowrap tabular-nums">{{formatUnixTime(e.started_at)}}</span>
                      <span class="break-all text-muted-foreground">{{e.actor}}</span>
                      <span class="whitespace-nowrap font-mono text-xs text-muted-foreground">{{e.operation_id.slice(-8)}}</span>
                    </span>
                  </label>
                </AccordionContent>
              </AccordionItem>
              <AccordionItem value="description">
                <AccordionTrigger class="py-2"><span class="truncate">变更说明 · {{intent.trim()||defaultIntent}}</span></AccordionTrigger>
                <AccordionContent class="grid gap-3 sm:grid-cols-2">
                  <Field><FieldLabel :for="uid+'-intent'">变更意图</FieldLabel><Input :id="uid+'-intent'" v-model="intent" :placeholder="defaultIntent" maxlength="600" :disabled="busy||locked"/></Field>
                  <Field><FieldLabel :for="uid+'-verify'">验证方法</FieldLabel><Input :id="uid+'-verify'" v-model="verify" :placeholder="defaultVerify" maxlength="600" :disabled="busy||locked"/></Field>
                </AccordionContent>
              </AccordionItem>
            </Accordion>
          </template>
          <Field v-else><FieldLabel :for="uid+'-work'">关联需求或 Bug</FieldLabel><Input :id="uid+'-work'" v-model="destination" type="number" required min="1" :disabled="busy||locked" placeholder="平台工作项编号"/></Field>
          <p v-if="selected.length>100" role="alert">一次最多处理 100 条记录，请减少选择。</p>
          <Button size="sm" type="submit" :disabled="invalid">{{busy?'处理中…':ignoring?'忽略所选':publication?'定稿并加入本次发布':workItemId?'定稿为就绪变更':'批量关联'}}</Button>
        </form>
      </AccordionContent>
    </AccordionItem>
  </Accordion>
</template>
