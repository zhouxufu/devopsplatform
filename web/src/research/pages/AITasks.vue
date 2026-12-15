<script setup>
import {computed,onActivated,onDeactivated,onBeforeUnmount,ref,watch} from 'vue'
import {useRouter} from 'vue-router'
import {ArrowUpRightIcon,BotIcon,RefreshCwIcon,SearchIcon} from '@lucide/vue'
import {Badge,Button,Card,Empty,EmptyDescription,EmptyHeader,EmptyTitle,Input,Spinner} from '../../shared/shadcn-ui.js'
import PageHeader from '../../shared/components/PageHeader.vue'
import OptionPicker from '../../shared/components/OptionPicker.vue'
import DevelopmentSessions from '../components/DevelopmentSessions.vue'
import {Tabs,TabsList,TabsTrigger} from '../../shared/shadcn-ui.js'
import LoopProgress from '../components/LoopProgress.vue'
import {api,stamp} from '../api.js'
import {loopStateLabels,loopTone,loopStatusText} from '../workLoop.js'

defineOptions({name:'ResearchAITasks'})
const router=useRouter()
const panel=ref('tasks')
const items=ref([]),total=ref(0),page=ref(1),size=20
const busy=ref(false),error=ref(''),selected=ref(''),detail=ref(null),detailError=ref('')
const search=ref(''),submitted=ref(''),status=ref(''),scope=ref('active')
const options=[{label:'全部状态',value:''},...Object.entries(loopStateLabels).map(([value,label])=>({value,label}))]
const current=computed(()=>items.value.find(task=>task.work_loop_id===selected.value))
const events=computed(()=>[...(detail.value?.events||[])].reverse())
let listRequest,detailRequest
async function load(nextPage=1){
 listRequest?.abort()
 const request=listRequest=new AbortController()
 busy.value=true
 error.value=''
 try{
  const params=new URLSearchParams({scope:'work-loop',attention:scope.value,status:status.value,q:submitted.value,page:nextPage,page_size:size})
  const data=await api('research/deliveries?'+params,{signal:request.signal})
  if(request.signal.aborted)return
  if(!Array.isArray(data.items)||!Number.isFinite(data.total)||data.items.some(task=>!task.work_loop_id))throw Error('当前服务未返回有效的跟进任务列表')
  if(!data.items.length&&nextPage>1)return load(1)
  items.value=data.items
  total.value=data.total
  page.value=nextPage
  if(!current.value)selected.value=data.items[0]?.work_loop_id||''
  else readDetail()
 }catch(reason){if(!request.signal.aborted)error.value=reason.message}
 finally{if(!request.signal.aborted)busy.value=false}
}
async function readDetail(){
 detailRequest?.abort()
 detail.value=null
 detailError.value=''
 const id=selected.value
 if(!id)return
 const request=detailRequest=new AbortController()
 try{
  const result=await api('work-loops/'+encodeURIComponent(id),{signal:request.signal})
  if(request.signal.aborted)return
  if(result.id!==id)throw Error('任务记录不匹配，请刷新')
  detail.value=result
 }catch(reason){if(!request.signal.aborted)detailError.value=reason.message}
}
function filter(){submitted.value=search.value.trim();load()}
function openWork(){router.push({path:'/work/'+current.value.work_item_id,query:{loop:selected.value,return_to:'/ai-tasks'}})}
function cancel(){listRequest?.abort();detailRequest?.abort()}
watch(selected,readDetail)
onActivated(()=>load(page.value))
onDeactivated(cancel)
onBeforeUnmount(cancel)
</script>
<template>
 <PageHeader title="AI 任务中心" help="跟进任务记录开发和交付进度。开发会话按窗口汇总本人已登记的改动与建议归属。">
  <template #context><Badge v-if="!error&&panel==='tasks'" variant="secondary">{{total}}</Badge></template>
  <template #actions>
   <Button v-if="panel==='tasks'" variant="ghost" size="icon" :disabled="busy" aria-label="刷新任务" @click="load(page)"><RefreshCwIcon/></Button>
   <Button @click="router.push('/work?quick=assigned')">选择工作项<ArrowUpRightIcon/></Button>
  </template>
 </PageHeader>
 <Tabs v-model="panel" aria-label="AI 工作记录" class="mb-3">
  <TabsList><TabsTrigger value="tasks">跟进任务</TabsTrigger><TabsTrigger value="sessions">开发会话</TabsTrigger></TabsList>
 </Tabs>
 <DevelopmentSessions v-if="panel==='sessions'"/>
 <Card v-show="panel==='tasks'" class="task-center gap-0 overflow-hidden py-0">
  <form class="flex flex-wrap items-center gap-2 border-b p-3" @submit.prevent="filter">
   <Input v-model="search" class="min-w-40 flex-1" placeholder="搜索任务、应用或环境" aria-label="搜索任务"/>
   <OptionPicker v-model="status" class="w-36" aria-label="任务状态" :options="options" @change="filter"/>
   <OptionPicker v-model="scope" class="w-28" aria-label="关注范围" :options="[{value:'active',label:'关注中'},{value:'archived',label:'已归档'},{value:'all',label:'全部范围'}]" @change="filter"/>
   <Button variant="outline" type="submit" :disabled="busy"><SearchIcon/>搜索</Button>
  </form>
  <Empty v-if="error" role="alert"><EmptyHeader><EmptyTitle>任务读取失败</EmptyTitle><EmptyDescription>{{error}}</EmptyDescription></EmptyHeader><Button variant="outline" @click="load()">重试</Button></Empty>
  <Empty v-else-if="!items.length"><EmptyHeader>
   <Spinner v-if="busy"/><BotIcon v-else class="mb-2 size-7 text-(--info)"/>
   <EmptyTitle>{{busy?'正在读取任务':submitted||status||scope!=='active'?'没有匹配的任务':'暂无跟进任务'}}</EmptyTitle>
   <EmptyDescription v-if="!busy">在工作项的「跟进进度」中确认授权后，可在这里查看执行记录。</EmptyDescription>
  </EmptyHeader></Empty>
  <div v-else class="task-columns" :aria-busy="busy">
   <section aria-label="跟进任务" class="min-w-0 divide-y overflow-auto">
    <Button v-for="task in items" :key="task.id" class="task-entry" variant="ghost" :aria-pressed="selected===task.work_loop_id" @click="selected=task.work_loop_id">
     <span class="flex w-full items-center gap-3"><span class="flex-1 truncate text-left font-semibold" :title="task.title">{{task.title}}</span>
      <Badge variant="secondary" :data-tone="loopTone(task.status)">{{loopStatusText(task)}}</Badge>
     </span>
     <span class="flex w-full items-center gap-2 text-xs font-normal text-muted-foreground">
      <span class="truncate">#{{task.work_item_id}} · {{task.environment}} · {{task.progress}}</span>
      <time class="ml-auto">{{stamp(task.updated_at,{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit'})}}</time>
     </span>
    </Button>
    <div v-if="total>size" class="flex items-center justify-between p-3 text-xs">
     <Button variant="outline" size="sm" :disabled="busy||page===1" @click="load(page-1)">上一页</Button>{{page}} / {{Math.ceil(total/size)}}
     <Button variant="outline" size="sm" :disabled="busy||page*size>=total" @click="load(page+1)">下一页</Button>
    </div>
   </section>
   <section v-if="current" class="min-w-0 space-y-5 p-5 lg:border-l lg:p-6" aria-label="任务详情">
    <div class="flex flex-wrap items-center justify-between gap-3">
     <h3 class="min-w-0 flex-1 text-lg font-semibold wrap-anywhere">{{current.title}}</h3>
     <Button variant="outline" size="sm" @click="openWork">查看工作项<ArrowUpRightIcon/></Button>
    </div>
    <p class="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
     <Badge variant="secondary" :data-tone="loopTone(detail?.state||current.status)">{{loopStateLabels[detail?.state||current.status]||current.status}}</Badge>
     #{{current.work_item_id}} · {{current.environment}} · {{current.services?.join('、')}} · {{current.progress}}
    </p>
    <div v-if="detailError" role="alert" class="text-sm text-destructive">{{detailError}} <Button variant="outline" @click="readDetail">重试</Button></div>
    <Spinner v-else-if="!detail"/>
    <template v-else>
     <LoopProgress :state="detail.state" :stage="detail.stage" class="border-y py-5"/>
     <p v-if="detail.message" class="rounded-lg bg-muted p-3 text-sm wrap-anywhere">{{detail.message}}</p>
     <h4 class="font-semibold">执行记录</h4>
     <ol class="space-y-5">
      <li v-for="(event,index) in events" :key="index" class="flex items-start gap-3 text-sm">
       <Badge variant="secondary" :data-tone="loopTone(event.state)">{{loopStateLabels[event.state]||event.state||'记录'}}</Badge>
       <span class="min-w-0 flex-1 wrap-anywhere">{{event.message}}</span>
       <time class="text-xs text-muted-foreground">{{stamp(event.at,{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit'})}}</time>
      </li>
     </ol>
     <p v-if="!events.length" class="text-sm text-muted-foreground">暂无执行记录</p>
    </template>
   </section>
  </div>
 </Card>
</template>
<style scoped>
.task-columns{display:grid;grid-template-columns:minmax(20rem,34%) minmax(0,1fr);min-height:26rem}
.task-columns>section:first-child{max-height:calc(100dvh - 10rem)}
.task-entry{display:flex;width:100%;height:auto;flex-direction:column;gap:.75rem;padding:1rem 1.125rem;border-radius:0}
.task-entry[aria-pressed=true]{background:var(--info-soft);color:var(--info)}
.task-entry[aria-pressed=true] [data-slot=badge]{background:var(--card)}
@media(max-width:1023px){.task-columns{grid-template-columns:minmax(0,1fr)}.task-columns>section:first-child{max-height:16rem;border-bottom:1px solid var(--border)}}
</style>
