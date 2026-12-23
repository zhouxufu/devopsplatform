<script setup>
import {computed,ref,watch,onBeforeUnmount} from 'vue'
import {useRouter} from 'vue-router'
import {BookOpen,ArrowDown,Search,ChevronRight,ChevronLeft,RefreshCw,X} from '@lucide/vue'
import {Table,TableHeader,TableBody,TableRow,TableHead,TableCell,Button,Spinner,Tabs,TabsList,TabsTrigger,Empty,EmptyTitle,EmptyDescription,EmptyHeader,InputGroup,InputGroupInput,InputGroupAddon,InputGroupButton} from '../../shared/shadcn-ui.js'
import {api,stamp} from '../api.js'

const props=defineProps({picker:Boolean,filters:{type:Object,required:true}})
const router=useRouter()
const input=ref(''),local=ref({q:'',kind:'',page:1}),refresh=ref(0)
const filter=computed(()=>props.picker?local.value:props.filters)
const results=ref(null),error=ref(''),busy=ref(false)
const pages=computed(()=>Math.ceil((results.value?.total||0)/(results.value?.page_size||1)))
let timer
onBeforeUnmount(()=>clearTimeout(timer))
function query({q,kind,page}){
 return {q:q||undefined,kind:kind||undefined,page:page>1?String(page):undefined}
}
function update(patch={}){
 clearTimeout(timer)
 const next={kind:filter.value.kind,q:input.value.trim(),page:1,...patch}
 input.value=next.q
 if(props.picker)local.value=next
 else router.replace({path:'/designs',query:query(next)})
}
function search(value){
 input.value=value
 clearTimeout(timer)
 timer=setTimeout(()=>update(),250)
}
watch([filter,refresh],async ([f],_,cleanup)=>{
 clearTimeout(timer)
 input.value=f.q
 const controller=new AbortController()
 cleanup(()=>controller.abort())
 const {signal}=controller
 busy.value=true
 error.value=''
 try {
  const params=new URLSearchParams({...f,available:String(props.picker)})
  const data=await api('research/designs?'+params,{signal})
  if(!signal.aborted)results.value=data
 }catch(e){
  if(!signal.aborted)error.value=e.message
 }finally{
  if(!signal.aborted)busy.value=false
 }
},{immediate:true})
function workLabel(item){
 return (item.kind==='bug'?'Bug':'需求')+' #'+item.work_item_id
}
function openRow(event,item){
 if(event.target.closest('a')||window.getSelection()?.toString())return
 router.push(destination(item))
}
function destination(item){
 return {path:'/work/'+item.work_item_id+'/design',query:{return:'designs',...query(props.filters)}}
}
</script>

<template>
<div class="space-y-3" :aria-busy="busy">
 <div class="flex flex-wrap items-center gap-2">
  <Tabs v-if="!picker" class="shrink-0" :model-value="filter.kind||'all'" @update:model-value="value=>update({kind:value==='all'?'':value})">
   <TabsList aria-label="工作项类型">
    <TabsTrigger value="all">全部</TabsTrigger><TabsTrigger value="requirement">需求</TabsTrigger><TabsTrigger value="bug">Bug</TabsTrigger>
   </TabsList>
  </Tabs>
  <span v-if="!picker&&results&&!busy&&!error" class="mr-auto hidden sm:inline text-xs text-muted-foreground whitespace-nowrap">共 {{results.total}} 份</span>
  <InputGroup :class="picker?'':'min-w-40 flex-1 sm:max-w-xs'">
   <InputGroupAddon><Search/></InputGroupAddon>
   <InputGroupInput :model-value="input" maxlength="120" aria-label="搜索工作项" placeholder="搜索标题或编号" @update:model-value="search" @keydown.enter.prevent="update()"/>
   <InputGroupAddon v-if="input" align="inline-end"><InputGroupButton aria-label="清空搜索" @click="update({q:''})"><X/></InputGroupButton></InputGroupAddon>
  </InputGroup>
  <Button v-if="!picker" variant="ghost" size="icon" :disabled="busy" title="刷新设计文档" @click="refresh++"><RefreshCw/></Button>
 </div>
 <div v-if="error" role="alert" class="flex items-center gap-2 text-sm text-destructive">{{error}}<Button variant="outline" @click="refresh++">重试</Button></div>
 <div v-else-if="busy" class="flex justify-center gap-2 py-10 text-sm text-muted-foreground"><Spinner/>正在读取</div>
 <Empty v-else-if="!results?.total" class="border-t py-16">
  <EmptyHeader>
   <BookOpen class="mb-2 text-muted-foreground"/>
   <EmptyTitle>{{filter.q||filter.kind?'未找到匹配项':picker?'暂无可选工作项':'还没有设计文档'}}</EmptyTitle>
   <EmptyDescription v-if="!picker&&!filter.q&&!filter.kind">点击「新建设计」选择需求或 Bug，Agent 保存的设计也会显示在这里。</EmptyDescription>
  </EmptyHeader>
  <Button v-if="filter.q||filter.kind" variant="outline" @click="update({q:'',kind:''})">清除筛选</Button>
  <Button v-else-if="picker" variant="outline" @click="router.push('/work')">查看需求与 Bug</Button>
 </Empty>
 <template v-else>
  <Table class="table-fixed" :container-label="picker?'可选工作项':'设计文档列表'" :container-class="picker?'max-h-[52dvh] overflow-y-auto':''">
   <TableHeader class="sticky top-0 z-10 bg-muted">
    <TableRow class="text-xs">
     <TableHead class="pl-3">{{picker?'工作项标题':'文档标题'}}</TableHead>
     <TableHead class="w-24 sm:w-36">工作项</TableHead>
     <TableHead v-if="!picker" class="hidden w-20 sm:table-cell">版本</TableHead>
     <TableHead v-if="!picker" class="hidden w-32 md:table-cell">更新人</TableHead>
     <TableHead v-if="!picker" aria-sort="descending" class="w-20 pr-3 sm:w-44">
      <span class="flex items-center justify-end gap-1"><span class="sm:hidden">更新</span><span class="hidden sm:inline">更新时间</span><ArrowDown class="size-3"/></span>
     </TableHead>
    </TableRow>
   </TableHeader>
   <TableBody class="bg-background">
    <TableRow v-for="item in results.items" :key="item.work_item_id" class="group cursor-pointer hover:bg-muted/70 focus-within:bg-muted/70" @click="openRow($event,item)">
     <TableCell class="h-11 pl-3">
      <RouterLink :to="destination(item)" class="block truncate font-medium group-hover:underline underline-offset-4 focus-visible:outline-ring" :title="item.title">{{item.title}}</RouterLink>
     </TableCell>
     <TableCell class="truncate text-muted-foreground text-xs sm:text-sm" :title="item.external_id?workLabel(item)+' · '+item.source+' #'+item.external_id:workLabel(item)">
      {{workLabel(item)}}<span v-if="item.external_id" class="ml-2 hidden lg:inline">{{item.source}} #{{item.external_id}}</span>
     </TableCell>
     <TableCell v-if="!picker" class="hidden truncate text-muted-foreground sm:table-cell">v{{item.revision}}</TableCell>
     <TableCell v-if="!picker" class="hidden truncate text-muted-foreground md:table-cell" :title="item.actor">{{item.actor}}</TableCell>
     <TableCell v-if="!picker" class="pr-3 text-right text-muted-foreground tabular-nums whitespace-nowrap text-xs sm:text-sm" :title="stamp(item.created_at)">
      <span class="hidden sm:inline">{{stamp(item.created_at,{dateStyle:'short',timeStyle:'short'})}}</span>
      <span class="sm:hidden">{{stamp(item.created_at,{month:'numeric',day:'numeric'})}}</span>
     </TableCell>
    </TableRow>
   </TableBody>
  </Table>
  <div v-if="pages>1" class="flex items-center justify-end gap-3 text-sm">
   <Button variant="outline" size="icon" title="上一页" :disabled="results.page<=1" @click="update({page:results.page-1})"><ChevronLeft/></Button>
   {{results.page}} / {{pages}}
   <Button variant="outline" size="icon" title="下一页" :disabled="results.page>=pages" @click="update({page:results.page+1})"><ChevronRight/></Button>
  </div>
 </template>
</div>
</template>
