<script setup>
import {ref,watch} from 'vue'
import {Button} from '../../shared/shadcn-ui.js'
import {api,openWorkspace} from '../api.js'
import {deliveryStateLabel} from '../../deploy/deliveryFlow.js'
const props=defineProps({workItemId:[String,Number],change:Object})
const opened=ref(false),rows=ref([]),loading=ref(false),error=ref('')
let generation=0
watch(()=>[props.workItemId,props.change],()=>{generation++;if(opened.value)load()})
async function load(){
 const token=++generation
 loading.value=true;error.value='';rows.value=[]
 try{
  const items=await api(`research/work-items/${props.workItemId}/changes/${props.change.id}/environments`)
  if(!Array.isArray(items))throw Error('回执格式无效')
  if(generation===token)rows.value=items
 }catch(e){if(generation===token)error.value=e.message}
 finally{if(generation===token)loading.value=false}
}
function toggle(){opened.value=!opened.value;if(opened.value)load()}
const labels={manual_evidence:'含人工确认，查看处置依据',covered:'成功单覆盖当前内容',steps_succeeded:'本项节点已完成',partial_steps:'部分节点已完成',step_failed:'本项节点失败',step_uncertain:'本项结果待核对',blocked:'本项受阻',snapshot_only:'仅有范围快照',changed:'内容或就绪状态已变化',no_receipt:'暂无可见回执',not_applicable:'此环境无需执行',skipped:'已跳过'}
const view=id=>openWorkspace('deploy','#/orchestration?run='+id)
</script>
<template>
 <div>
  <Button size="sm" variant="outline" :aria-expanded="opened" @click="toggle">{{opened?'收起环境回执':'查看各环境回执'}}</Button>
  <div v-if="opened" class="mt-2 text-sm" aria-live="polite">
   <span v-if="loading">正在读取环境回执…</span>
   <span v-else-if="error" role="alert">{{error}} <Button size="sm" variant="ghost" @click="load">重试</Button></span>
   <p v-else-if="!rows.length">暂无环境回执。</p>
   <ul v-else class="divide-y"><li v-for="row in rows" :key="row.environment" class="flex flex-wrap items-center gap-x-3 py-1">
    <span class="font-medium">{{row.label}}</span><span>{{labels[row.status]||deliveryStateLabel(row)}}</span>
    <Button v-if="row.run_id" size="sm" variant="link" @click="view(row.run_id)">执行单 #{{row.run_id}}<template v-if="row.run_status"> · {{deliveryStateLabel({status:row.run_status})}}</template></Button>
    <Button v-if="row.covered_by&&row.covered_by!==row.run_id" size="sm" variant="link" @click="view(row.covered_by)">上次覆盖 #{{row.covered_by}}</Button>
   </li></ul>
  </div>
 </div>
</template>
