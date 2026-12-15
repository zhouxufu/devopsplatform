<script setup>
import {ref,watch,computed} from 'vue'
import {RefreshCwIcon,ArrowUpRightIcon} from '@lucide/vue'
import {Button,Spinner,Table,TableHeader,TableHead,TableBody,TableRow,TableCell} from '../../shared/shadcn-ui.js'
import {api,openWorkspace} from '../api.js'
import {matrixSlice,matrixStatus,findingKind} from '../developmentReport.js'
const props=defineProps({workItemId:{type:[String,Number],required:true},ids:Array,refreshKey:[String,Number,Array]})
const loading=ref(false),error=ref(''),matrix=ref(null),revision=ref(0)
const scope=computed(()=>props.ids?.join(','))
watch([()=>props.workItemId,scope,()=>props.refreshKey,revision],async([id],_,cleanup)=>{
 const controller=new AbortController()
 cleanup(()=>controller.abort())
 loading.value=true
 matrix.value=null
 error.value=''
 try{
  const data=await api('research/work-items/'+id+'/delivery-matrix',{signal:controller.signal})
  if(!controller.signal.aborted)matrix.value=matrixSlice(data,id,props.ids)
 }catch(e){if(!controller.signal.aborted)error.value=e.message}
 finally{if(!controller.signal.aborted)loading.value=false}
},{immediate:true})
const view=id=>openWorkspace('deploy','#/orchestration?run='+id)
function tone(status){
 if(status==='covered')return 'text-emerald-700 dark:text-emerald-400'
 if(['step_failed','blocked'].includes(status))return 'text-destructive'
 if(['changed','step_uncertain','partial_steps','manual_evidence'].includes(status))return 'text-amber-800 dark:text-amber-300'
 return 'text-muted-foreground'
}
</script>
<template>
 <section class="min-w-0 rounded-lg border bg-card text-sm" aria-label="交付矩阵" :aria-busy="loading">
  <header class="flex flex-wrap items-center gap-x-3 px-3 py-2">
   <strong>工作项 #{{workItemId}} · 环境交付进度</strong>
   <span class="text-xs text-muted-foreground">{{ids?'仅本会话关联项':'当前变更'}} · 仅统计成功单覆盖的内容</span>
   <Button class="ml-auto" size="icon-sm" variant="ghost" aria-label="刷新交付矩阵" title="刷新交付矩阵" :disabled="loading" @click="revision++"><Spinner v-if="loading"/><RefreshCwIcon v-else/></Button>
  </header>
  <p v-if="error" role="alert" class="px-3 pb-3 text-destructive">{{error}} <Button variant="link" size="sm" @click="revision++">重试</Button></p>
  <p v-else-if="loading" class="px-3 pb-3 text-muted-foreground">正在核对执行回执…</p>
  <p v-else-if="!matrix?.columns.length" class="px-3 pb-3 text-muted-foreground">{{matrix?.rows.length?'暂无可查看的环境':'暂无当前变更'}}</p>
  <Table v-else class="table-fixed min-w-[var(--matrix-width)]" :style="{'--matrix-width':(11+matrix.columns.length*12)+'rem'}" container-label="按变更查看环境进度" :container-tabindex="0">
   <TableHeader><TableRow class="bg-muted/50">
    <TableHead class="sticky left-0 w-44 bg-card sm:w-64">变更内容</TableHead>
    <TableHead v-for="col in matrix.columns" :key="col.environment" class="whitespace-normal [overflow-wrap:anywhere]">{{col.label}} <span class="ml-1 text-xs font-normal text-muted-foreground tabular-nums">{{col.covered}} / {{col.applicable}}</span></TableHead>
   </TableRow></TableHeader>
   <TableBody>
    <TableRow v-for="item in matrix.rows" :key="item.id">
     <TableCell class="sticky left-0 bg-card">
      <div class="max-w-72 whitespace-normal [overflow-wrap:anywhere]"><span class="text-muted-foreground">#{{item.id}}</span> {{item.title}}</div>
      <div class="text-xs text-muted-foreground whitespace-normal break-all">{{item.service}} · {{findingKind(item.kind)}}</div>
     </TableCell>
     <TableCell v-for="cell in item.cells" :key="cell.environment">
      <div class="flex flex-wrap items-center gap-1">
       <span :class="tone(cell.status)">{{matrixStatus[cell.status]||'待核对'}}</span>
       <Button v-if="cell.run_id" variant="link" size="sm" class="px-1" :aria-label="cell.label+'执行单 #'+cell.run_id" @click="view(cell.run_id)">#{{cell.run_id}}<ArrowUpRightIcon/></Button>
      </div>
      <Button v-if="cell.covered_by&&cell.covered_by!==cell.run_id" variant="link" size="sm" class="h-auto px-0 text-xs text-muted-foreground" @click="view(cell.covered_by)">上次覆盖 #{{cell.covered_by}}</Button>
     </TableCell>
    </TableRow>
   </TableBody>
  </Table>
 </section>
</template>
