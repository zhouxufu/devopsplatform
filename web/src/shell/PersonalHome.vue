<script setup>
import {formatUnixTime} from '../shared/datePresentation.js'
import {taskActionLabel} from './dailyWork.js'


import OptionPicker from '../shared/components/OptionPicker.vue'
import PageHeader from '../shared/components/PageHeader.vue'
import LoopProgress from '../research/components/LoopProgress.vue'
import {loopStatusText,loopTone} from '../research/workLoop.js'
import {statusTone} from '../deploy/statusTone.js'
import {ArrowRightIcon,PlusIcon,RefreshCwIcon,BotIcon,BugIcon,FileTextIcon,GitMergeIcon,CircleAlertIcon,ClipboardCheckIcon,SendIcon,SlidersHorizontalIcon,ActivityIcon,CheckIcon} from '@lucide/vue'
import {computed, onMounted, onBeforeUnmount, reactive, ref, watch} from 'vue'
import ConsoleIcon from './ConsoleIcon.vue'
const props=defineProps({me:Object,plugins:Array,workspaces:Array,active:Boolean})
const emit=defineEmits(['open','resume','platform','counts'])
const tasks=reactive({items:[],total:0,busy:false,error:'',at:0}),deliveries=reactive({items:[],total:0,busy:false,error:'',at:0})
const loops=reactive({items:[],total:0,busy:false,error:'',at:0})
const showFilters=ref(false)
const today=computed(()=>new Date(tasks.at||Date.now()).toLocaleDateString('zh-CN',{month:'long',day:'numeric',weekday:'long'}).replace('星期','  星期'))
const category=ref(''),search=ref(''),openingWork=ref('')
const assigned=reactive({items:[],total:0,busy:false,error:'',at:0,hasMore:false})
const research=computed(()=>props.plugins.find(p=>p.name==='research'))
const personal=computed(()=>props.me?.auth_enabled!==false&&!!props.me?.username)
const labels={'work-loop':'开发与交付跟进',approval:'待审批',manual:'待确认','code-conflict':'代码待处理',exception:'异常待处理'}
const taskTone=task=>task.work_loop_id?loopTone(task.status):['exception','code-conflict'].includes(task.kind)?'danger':task.kind==='manual'?'warn':'info'
const taskIcons={'work-loop':BotIcon,approval:SendIcon,manual:ClipboardCheckIcon,'code-conflict':GitMergeIcon,exception:CircleAlertIcon}
const states={blocked:'代码准备待处理',pending_approval:'待审批',waiting_confirmation:'待确认',waiting_next_batch:'待批次确认',approved:'待执行',running:'执行中',success:'执行完成',failed:'执行失败',rejected:'已拒绝',canceled:'已取消',rolled_back:'已回退',uncertain:'结果待核对',executing:'结果待核对',reviewing:'待会签'}
const state=t=>t.status==='success'&&t.stage?.includes('前置')?'前置完成 · 未发布':states[t.status]||t.status||'待处理'
const meta=t=>[t.environment,...(t.services||[t.service]).filter(Boolean),t.version].filter(Boolean).join(' · ')||'工作项协作'
const stamp=at=>formatUnixTime(at,{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit'})
let generation=0,controllers=new Set(),timer
async function load(which){
 if(!research.value||!personal.value||which.busy)return
 const seq=generation,controller=new AbortController();controllers.add(controller)
 which.busy=true;which.error=''
 const timeout=setTimeout(()=>controller.abort(),10000)
 try{
  const query=new URLSearchParams(which===assigned?{page:'1',page_size:'20',connection:'',mine:'1',person_role:'assigned_to',status:'active'}:{page:'1',...(which===tasks?{view:'todo',kind:category.value,q:search.value}:{scope:which===loops?'work-loop':'delivery',...(which===deliveries?{home:'1'}:{})})})
  const response=await fetch('/api/plugins/research/api/research/'+(which===assigned?'work-items/page?':which===tasks?'tasks?':'deliveries?')+query,{signal:controller.signal,cache:'no-store'})
  const body=await response.json()
  if(!response.ok)throw Error(body.error||'服务暂时不可用')
  if(!Array.isArray(body.items)||!Number.isFinite(body.total))throw Error('服务返回格式无效')
  if(seq!==generation)return
  if(which===loops&&body.items.some(task=>!task.work_loop_id))throw Error('当前服务未返回有效的跟进任务列表')
  which.items=body.items;which.total=which===assigned&&body.total_exact===false&&body.has_more?body.items.length:body.total;which.hasMore=body.has_more===true;which.at=Date.now()
 }catch(e){if(seq===generation)which.error=controller.signal.aborted?'读取超时，可重试':e.message}
 finally{clearTimeout(timeout);controllers.delete(controller);if(seq===generation)which.busy=false}
}
function openWork(quick='assigned'){emit('open',{plugin:'research',hash:'#/work?quick='+quick})}
function openTask(task,view='todo'){if(task.work_loop_id){emit('open',{plugin:'research',hash:'#/work/'+task.work_item_id+'?'+new URLSearchParams({loop:task.work_loop_id,return:'home'})});return}emit('open',{plugin:'research',hash:'#/?'+new URLSearchParams({view,task:task.id,return:'home'})})}
async function openAssigned(item){
 if(openingWork.value)return
 const key=item.source+':'+(item.external_id||item.id);openingWork.value=key
 try{
  let reference=item
  if(!reference.id&&item.source?.startsWith('zentao:')){const response=await fetch('/api/plugins/research/api/research/work-items/attach',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({connection:item.source.slice(7),external_id:item.external_id})});reference=await response.json();if(!response.ok)throw Error(reference.error||'工作项读取失败')}
  if(!reference.id)throw Error('工作项暂不可打开，请刷新后重试')
  emit('open',{plugin:'research',hash:'#/work/'+reference.id+'?'+new URLSearchParams({return_to:'/work?quick=assigned'})})
 }catch(e){sonner.error(e.message)}finally{openingWork.value=''}
}

function refresh(){load(tasks);load(assigned);load(deliveries);load(loops)}
watch(()=>[tasks.at,loops.at,tasks.error,loops.error,category.value,search.value,personal.value,research.value],()=>{
 emit('counts',{
  'research-inbox':personal.value&&research.value&&tasks.at&&!tasks.error&&!category.value&&!search.value?tasks.total:null,
  'ai-tasks':personal.value&&research.value&&loops.at&&!loops.error?loops.total:null,
 })
})
function openAI(){emit('open',{plugin:'research',hash:'#/ai-tasks'})}
function clearTaskFilters(){category.value='';search.value='';load(tasks)}
// The workspace tabs already name every open page, so this row only carries state the tabs cannot show.
const pendingWorkspaces=computed(()=>[...props.workspaces].reverse().filter(workspace=>workspace.busy||workspace.dirty).slice(0,5))
watch(()=>props.active,value=>{if(value)refresh()})
watch(()=>props.me?.username,()=>{generation++;controllers.forEach(c=>c.abort());for(const section of [tasks,assigned,deliveries,loops])Object.assign(section,{items:[],total:0,error:'',busy:false,at:0});if(props.active)refresh()})
onMounted(()=>{refresh();timer=setInterval(()=>{if(props.active&&!document.hidden)refresh()},30000)})
onBeforeUnmount(()=>{generation++;clearInterval(timer);controllers.forEach(c=>c.abort())})

import {toast as sonner} from 'vue-sonner'
import {Badge,Button,Card,CardAction,CardContent,CardHeader,CardTitle,Empty,EmptyDescription,EmptyHeader,EmptyTitle,Input,Spinner,DropdownMenu,DropdownMenuTrigger,DropdownMenuContent,DropdownMenuItem} from '../shared/shadcn-ui.js'
</script>
<template>
<main data-slot="personal-home" class="h-full overflow-auto bg-background p-4 md:p-6" aria-label="个人工作台">
 <div class="console-home-body mx-auto w-full min-w-0 space-y-5">
  <PageHeader title="个人工作台" heading-tag="h1">
   <template #context><span class="text-sm text-muted-foreground">{{today}}</span></template>
   <template #actions>
    <DropdownMenu v-if="research"><DropdownMenuTrigger as-child><Button variant="outline">我的工作</Button></DropdownMenuTrigger><DropdownMenuContent align="end"><DropdownMenuItem v-for="entry in [{id:'assigned',label:'指派给我'},{id:'participating',label:'我参与的'},{id:'following',label:'我关注的'},{id:'release',label:'与我相关的待上线'}]" :key="entry.id" @select="openWork(entry.id)">{{entry.label}}</DropdownMenuItem></DropdownMenuContent></DropdownMenu>
    <Button variant="ghost" size="icon" aria-label="刷新个人工作台" :disabled="tasks.busy||assigned.busy||deliveries.busy||loops.busy" @click="refresh"><RefreshCwIcon class="size-4"/></Button>
    <Button v-if="research" @click="emit('open',{plugin:'research',hash:'#/work/new'})"><PlusIcon class="size-4"/>新建工作项</Button>
   </template>
  </PageHeader>
  <section v-if="pendingWorkspaces.length" class="flex min-w-0 flex-wrap items-center gap-2" aria-label="继续工作">
   <h2 class="mr-1 shrink-0 text-xs font-medium text-muted-foreground">继续工作</h2>
   <Button v-for="workspace in pendingWorkspaces" :key="workspace.id" variant="outline" size="sm" class="min-w-0 max-w-80" :title="workspace.displayTitle" @click="emit('resume',workspace.id)"><ConsoleIcon :name="workspace.plugin?.name" class="shrink-0"/><span class="truncate">{{workspace.displayTitle}}</span><Badge v-if="workspace.busy" variant="secondary">处理中</Badge><Badge v-else variant="secondary">未保存</Badge></Button>
  </section>
  <div class="home-task-layout min-w-0">
   <section class="console-home-lists">
    <div class="min-w-0 space-y-4">
    <Card data-home-list="tasks" class="home-queue-card min-w-0">
     <CardHeader>
      <CardTitle>待我处理 <Badge variant="secondary">{{tasks.error?'—':tasks.total}}</Badge></CardTitle>
      <CardAction v-if="research&&personal" class="flex items-center">
       <Button variant="ghost" size="icon-sm" aria-label="筛选待办" :aria-expanded="!!(showFilters||category||search)" @click="showFilters=!showFilters"><SlidersHorizontalIcon/></Button>
       <Button variant="ghost" size="sm" @click="emit('open',{plugin:'research',hash:'#/?view=todo'})">全部待办<ArrowRightIcon/></Button>
      </CardAction>
     </CardHeader>
     <CardContent class="home-queue-content">
      <Empty v-if="!personal||!research"><EmptyHeader><EmptyDescription>{{!personal?'登录后查看个人待办':'研发工作台未启用'}}</EmptyDescription></EmptyHeader></Empty>
      <template v-else>
       <form v-if="showFilters||category||search" class="flex flex-wrap items-center gap-2 pt-3 [&>button:first-child]:w-32 [&>input]:min-w-32 [&>input]:flex-1" @submit.prevent="load(tasks)"><OptionPicker v-model="category" :options="[{value:'',label:'全部待办'},...Object.entries(labels).map(([value,label])=>({value,label}))]" aria-label="待办类型" :disabled="tasks.busy" @change="load(tasks)"/><Input v-model="search" aria-label="搜索待办" placeholder="搜索任务、应用或版本"/><Button type="submit" variant="outline" :disabled="tasks.busy"><Spinner v-if="tasks.busy"/>搜索</Button><Button v-if="category||search" variant="ghost" type="button" :disabled="tasks.busy" @click="clearTaskFilters">清空</Button></form>
       <div v-if="tasks.error" role="alert" class="flex flex-wrap items-center gap-2 text-sm text-destructive">{{tasks.error}}<Button variant="ghost" size="sm" @click="load(tasks)"><RefreshCwIcon class="size-3.5"/>重试</Button></div>
       <div v-else :aria-busy="tasks.busy" class="home-queue-list divide-y" tabindex="0" role="region" aria-label="待我处理列表">
        <article v-for="task in tasks.items.slice(0,6)" :key="task.id" class="home-queue-row flex min-w-0 items-start justify-between gap-3 py-3 first:pt-0">
         <span class="status-icon" :data-tone="taskTone(task)"><component :is="taskIcons[task.kind]||ActivityIcon" class="size-4"/></span>
         <div class="min-w-0 flex-1 space-y-1">
          <div class="flex min-w-0 flex-wrap items-center gap-2">
           <Button variant="link" class="h-auto min-w-0 whitespace-normal p-0 text-left font-semibold" @click="openTask(task)">{{task.title}}</Button>
           <Badge variant="secondary" :data-tone="taskTone(task)">{{task.work_loop_id?loopStatusText(task):labels[task.kind]||task.stage||'待处理'}}</Badge>
          </div>
          <p class="truncate text-xs text-muted-foreground" :title="task.blocked_reason||task.next_action">{{meta(task)}} · {{task.blocked_reason||task.next_action||task.instructions||'查看内容后处理'}}</p>
         </div>
         <Button variant="outline" size="sm" class="shrink-0" @click="openTask(task)">{{taskActionLabel(task)}}</Button>
        </article>
        <Empty v-if="!tasks.items.length"><EmptyHeader><EmptyTitle class="text-sm">{{tasks.busy?'正在读取待办':category||search?'没有匹配的待办':'暂无待办'}}</EmptyTitle><EmptyDescription v-if="!tasks.busy&&(category||search)">调整类型或关键词后继续查找。</EmptyDescription></EmptyHeader><Button v-if="!tasks.busy&&(category||search)" variant="outline" size="sm" @click="clearTaskFilters">清空筛选</Button></Empty>
       </div>
      </template>
     </CardContent>
    </Card>
    <Card data-home-list="work" v-if="personal&&research" class="home-queue-card min-w-0">
     <CardHeader><CardTitle>我的工作项 <Badge variant="secondary">{{assigned.error?'—':assigned.total}}{{assigned.hasMore?'+':''}}</Badge></CardTitle>
      <CardAction><Button variant="ghost" size="sm" @click="openWork('assigned')">指派给我<ArrowRightIcon/></Button></CardAction>
     </CardHeader>
     <CardContent class="home-queue-content">
      <div v-if="assigned.error" role="alert" class="flex flex-wrap items-center gap-2 text-sm text-destructive">{{assigned.error}}<Button variant="ghost" size="sm" @click="load(assigned)">重试读取工作项</Button></div>
      <div v-else class="home-queue-list divide-y" :aria-busy="assigned.busy" tabindex="0" role="region" aria-label="待办工作项列表">
       <article v-for="item in assigned.items.slice(0,6)" :key="item.source+':'+(item.external_id||item.id)" class="home-queue-row flex min-w-0 gap-3">
        <component :is="item.kind==='bug'?BugIcon:FileTextIcon" :aria-label="item.kind==='bug'?'Bug':'需求'" class="size-4 shrink-0" :class="item.kind==='bug'?'text-destructive':'text-(--info)'"/>
        <span class="text-xs text-muted-foreground" :title="item.source">#{{item.external_id||item.id}}</span>
        <Button variant="link" class="h-auto min-w-0 flex-1 justify-start p-0 text-left" :title="item.title" :disabled="!!openingWork" @click="openAssigned(item)"><Spinner v-if="openingWork===item.source+':'+(item.external_id||item.id)"/><span class="truncate">{{item.title}}</span></Button>
        <span v-if="item.priority" class="hidden text-xs text-muted-foreground sm:inline">P{{item.priority}}</span>
        <Badge variant="secondary" :data-tone="item.external_status==='resolved'?'ok':'info'">{{item.status_label||(item.external_status==='active'?'处理中':item.external_status)||'待处理'}}</Badge>
       </article>
       <Empty v-if="!assigned.items.length"><EmptyHeader><EmptyDescription>{{assigned.busy?'正在实时查询工作项…':'暂无指派给我的待处理工作项'}}</EmptyDescription></EmptyHeader></Empty>
      </div>
     </CardContent>
    </Card>
    </div>
    <div v-if="personal&&research" class="min-w-0 space-y-4">
    <Card data-home-list="loops">
     <CardHeader><CardTitle><BotIcon class="size-4 text-(--info)"/> AI 任务 <Badge variant="secondary">{{loops.error?'—':loops.total}}</Badge></CardTitle>
      <CardAction><Button variant="ghost" size="sm" @click="openAI">任务中心<ArrowRightIcon/></Button></CardAction>
     </CardHeader>
     <CardContent>
      <div v-if="loops.error" role="alert" class="text-sm text-destructive">{{loops.error}}<Button variant="ghost" size="sm" @click="load(loops)">重试</Button></div>
      <div v-else class="divide-y" :aria-busy="loops.busy">
       <article v-for="task in loops.items.slice(0,3)" :key="task.id" class="space-y-2 py-3.5">
        <div class="flex items-center justify-between gap-2">
         <Button variant="link" class="h-auto min-w-0 justify-start p-0 font-semibold" :title="task.title" @click="openTask(task)"><span class="truncate">{{task.title}}</span></Button>
         <Badge variant="secondary" :data-tone="loopTone(task.status)">{{loopStatusText(task)}}</Badge>
        </div>
        <div class="flex items-center justify-between gap-2 text-xs text-muted-foreground"><span class="truncate">#{{task.work_item_id}} · {{task.services?.join('、')||task.environment}}</span><span class="shrink-0">{{task.progress}}</span></div>
        <LoopProgress compact :stage="task.stage" :state="task.status"/>
       </article>
       <Empty v-if="!loops.items.length"><EmptyHeader><EmptyDescription>{{loops.busy?'正在读取任务':'暂无关注中的跟进任务'}}</EmptyDescription></EmptyHeader></Empty>
      </div>
     </CardContent>
    </Card>
    <Card data-home-list="delivery" class="min-w-0">
     <CardHeader><CardTitle>交付追踪</CardTitle><CardAction class="flex items-center gap-1"><Button v-if="research&&personal" variant="ghost" size="sm" @click="emit('open',{plugin:'research',hash:'#/?view=owned&attention=archived'})">已归档</Button><Button v-if="research&&personal" variant="ghost" size="sm" @click="emit('open',{plugin:'research',hash:'#/?view=owned'})">我发起的<ArrowRightIcon class="size-3.5"/></Button></CardAction></CardHeader>
     <CardContent><div v-if="deliveries.error" role="alert" class="flex flex-wrap items-center gap-2 text-sm text-destructive">{{deliveries.error}}<Button variant="ghost" size="sm" @click="load(deliveries)">重试</Button></div><div v-else class="divide-y" :aria-busy="deliveries.busy"><article v-for="task in deliveries.items.slice(0,5)" :key="task.id" class="home-queue-row flex min-w-0 gap-3">
      <span class="status-icon" :data-tone="statusTone(task.status)"><component :is="task.status==='success'?CheckIcon:ActivityIcon" class="size-4"/></span>
      <div class="min-w-0 flex-1 space-y-1">
       <Button variant="link" class="h-auto max-w-full justify-start p-0 text-left" :title="task.title" @click="openTask(task,'owned')"><span class="truncate">{{task.title}}</span></Button>
       <p class="truncate text-xs text-muted-foreground" :title="stamp(task.updated_at||task.at)">{{meta(task)}} · {{task.stage||state(task)}} · {{stamp(task.updated_at||task.at)}}</p>
      </div>
      <Badge variant="secondary" :data-tone="statusTone(task.status)">{{task.recovering?'自动恢复中':state(task)}}</Badge>
     </article><Empty v-if="!deliveries.items.length"><EmptyHeader><EmptyDescription>{{deliveries.busy?'正在读取交付':'暂无进行中的交付'}}</EmptyDescription></EmptyHeader></Empty></div></CardContent>
    </Card>
    </div>
   </section>
  </div>
 </div>
</main>
</template>

<style scoped>
.console-home-lists{display:grid;grid-template-columns:minmax(0,1.72fr) minmax(22rem,1fr);gap:1.125rem;align-items:start}
.console-home-lists [data-slot=card]{min-width:0;padding:0;gap:0}
.console-home-lists [data-slot=card-header]{display:flex;align-items:center;justify-content:space-between;gap:.25rem;min-height:3.375rem;padding:.5rem 1.25rem;border-bottom:1px solid var(--border)}
.console-home-lists [data-slot=card-title]{display:flex;align-items:center;gap:.5rem;font-size:1rem}
.console-home-lists [data-slot=card-action]{align-self:center;color:var(--muted-foreground)}
.console-home-lists [data-slot=card-content]{min-width:0;padding-inline:1.25rem}
.console-home-lists [role=alert]{padding-block:1rem}
.home-queue-row{align-items:center;padding-block:.875rem}
.home-queue-row:hover{background:color-mix(in srgb,var(--muted) 45%,transparent)}
.home-queue-list{max-height:28.5rem;overflow:auto;overscroll-behavior:contain}
[data-home-list=work] .home-queue-row{min-height:3.375rem}
[data-home-list=delivery] .status-icon{width:1.625rem;height:1.625rem;border-radius:50%}
@media(max-width:1100px){.console-home-lists{grid-template-columns:1fr}}
@media(max-width:640px){.home-queue-row{gap:.5rem}.home-queue-row .status-icon{display:none}.console-home-lists [data-slot=card-header]{flex-wrap:wrap}}
</style>
