<script setup>
import {computed,inject,ref,watch,onBeforeUnmount} from 'vue'
import {Button} from '../../shared/shadcn-ui.js'
import ChangeEventList from '../../workbench/ChangeEventList.vue'
import {openWorkspace} from '../../research/api.js'
import {changeKinds} from '../../research/workChangeOverview.js'

const props=defineProps({developmentReview:Object,hints:Array,changes:Array,technicalChecks:Array,checklist:Array,editable:Boolean,busy:Boolean})
const emit=defineEmits(['include','writing'])
const api=inject('api')
const active=ref(0), adjusted=ref({}), writing=ref(false)
const path=(location.pathname.startsWith('/api/plugins/')?'/api/plugins/dbms':'')+'/api/workbench/dbms/debug-sql'
function request(suffix,body){
  return api(path+suffix,body===undefined?undefined:{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(body)})
}
watch(()=>JSON.stringify(props.hints),()=>{adjusted.value={};active.value=0})
function markWriting(value){writing.value=value;emit('writing',value)}
onBeforeUnmount(()=>{if(writing.value)emit('writing',false)})
const rows=computed(()=>(props.hints||[]).map(h=>adjusted.value[h.work_item_id]||h).filter(h=>h.unavailable||h.pending||h.uncertain))
const summary=computed(()=>{
  const counts=new Map()
  const applied=new Set((props.checklist||[]).filter(s=>s.kind==='mysql').flatMap(s=>s.items||[]).filter(i=>i.status==='applied').map(i=>i.id))
  const checks=new Set((props.technicalChecks||[]).map(item=>item.change_id))
  for(const c of props.changes||[]){
    const kind=c.kind==='manual'&&checks.has(c.id)?'技术核验':c.kind
    counts.set(kind,(counts.get(kind)||0)+1)
  }
  return [...counts].map(([kind,count])=>(changeKinds[kind]||kind)+' '+count+' 项'+(kind==='mysql'&&applied.size?'（已执行 '+applied.size+' 项）':'')).join(' · ')
})
function reviewed(id,state){
  adjusted.value[id]={work_item_id:id,...state}
  if(!state.pending&&!state.uncertain)active.value=0
}
</script>

<template>
  <div v-if="summary||rows.length||developmentReview" class="min-w-0 space-y-2 text-sm" aria-label="发布范围核对">
    <p v-if="summary" class="text-muted-foreground">{{summary}}</p>
    <p v-if="developmentReview" role="status" class="flex flex-wrap items-center gap-x-2">
      <strong v-if="developmentReview.unavailable">未能读取本人开发会话，请核对变更清单</strong>
      <strong v-else class="text-amber-800 dark:text-amber-300">相关开发会话有 {{developmentReview.missing||0}} 项待补录、{{developmentReview.review||0}} 项待核对</strong>
      <span class="text-muted-foreground">仅供核对，发布范围未改变。</span>
      <Button size="sm" variant="link" @click="openWorkspace('deploy','#/changes?tab=changes&view=sessions')">查看开发会话</Button>
    </p>
    <section v-for="h in rows" :key="h.work_item_id" class="space-y-1">
      <p v-if="h.unavailable" role="status">未能核对全部工作项的 SQL 调试记录，请刷新预览或到变更总览核对。</p>
      <template v-else>
        <div class="flex flex-wrap items-center gap-2">
          <strong>工作项 #{{h.work_item_id}}</strong>
          <span v-if="h.pending">{{h.pending}} 条 SQL 调试记录尚未整理</span>
          <span v-if="h.uncertain">{{h.uncertain}} 条执行结果待核对</span>
          <Button v-if="editable" variant="outline" size="sm" :disabled="busy||writing" :aria-expanded="active===h.work_item_id" @click="active=active===h.work_item_id?0:h.work_item_id">{{active===h.work_item_id?'收起':'核对记录'}}</Button>
          <Button v-else variant="outline" size="sm" @click="openWorkspace('research','#/work/'+h.work_item_id+'?action=preview')">查看工作项变更</Button>
        </div>
        <ChangeEventList v-if="editable&&active===h.work_item_id" publication :request="request" :work-item-id="active" :locked="busy" :changes="changes"
          @writing="markWriting" @reviewed="s=>reviewed(h.work_item_id,s)" @promoted="ids=>emit('include',ids,h.work_item_id)"/>
      </template>
    </section>
  </div>
</template>
