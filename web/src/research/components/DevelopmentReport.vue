<script setup>
import {computed,ref} from 'vue'
import {Button} from '../../shared/shadcn-ui.js'
import {ClipboardCopyIcon,ChevronDownIcon,TablePropertiesIcon} from '@lucide/vue'
import {copyText} from '../../shared/clipboard.js'
import {developmentSummary,findingStates,findingKind,sessionHandoff} from '../developmentReport.js'
import WorkDeliveryMatrix from './WorkDeliveryMatrix.vue'
const props=defineProps({row:{type:Object,required:true},workItemId:[Number,String]})
const findings=computed(()=>props.row.findings||[])
const outstanding=f=>f.state==='needed'||f.state==='review'
const issues=computed(()=>findings.value.filter(outstanding))
const all=ref(false),matrix=ref(0)
const linked=computed(()=>[...new Set(props.row.changes.flatMap(c=>c.work_item_ids))])
const scope=computed(()=>props.row.changes.filter(c=>c.work_item_ids.includes(matrix.value)).map(c=>c.id))
const copy=()=>copyText(sessionHandoff(props.row,props.workItemId),{successMessage:'已复制会话总结与变更编号'})
</script>
<template>
 <div class="min-w-0 border-t px-4 py-2 text-xs" aria-label="会话总结">
  <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
   <span class="text-muted-foreground [overflow-wrap:anywhere]">{{developmentSummary(row)}}</span>
   <span v-if="row.report?.missing" class="font-medium text-amber-800 dark:text-amber-300">{{row.report.missing}} 项待补录</span>
   <span v-if="row.report?.review" class="font-medium text-amber-800 dark:text-amber-300">{{row.report.review}} 项待核对</span>
   <span v-if="!findings.length" class="text-muted-foreground">当前视图暂无查漏线索</span>
   <Button v-else size="sm" variant="ghost" :aria-expanded="all" @click="all=!all">{{all?'收起明细':'查漏线索 · '+findings.length}}<ChevronDownIcon :class="{'rotate-180':all}"/></Button>
   <Button size="sm" variant="ghost" class="ml-auto" @click="copy"><ClipboardCopyIcon/>复制总结</Button>
  </div>
  <p v-if="all||issues.length" class="mt-2 text-muted-foreground">Agent 查漏线索 · 仅带变更编号的登记项进入变更清单，执行情况请核对目标环境回执。</p>
  <ul v-if="all||issues.length" class="my-1 max-h-52 space-y-1.5 overflow-auto" aria-label="开发查漏">
   <li v-for="item in (all?findings:issues)" :key="item.key" class="flex flex-wrap items-baseline gap-x-2 [overflow-wrap:anywhere]">
    <span :class="outstanding(item)?'text-amber-800 dark:text-amber-300':'text-muted-foreground'">{{findingStates[item.state]}}</span>
    <span>{{findingKind(item.kind)}} · {{item.label}}<template v-if="item.change_id"> · #{{item.change_id}}</template></span>
    <span class="text-muted-foreground">{{item.service}} {{item.reason}}</span>
   </li>
  </ul>
  <template v-if="!workItemId&&linked.length">
   <Button v-for="id in linked" :key="id" size="sm" variant="ghost" :aria-expanded="matrix===id" @click="matrix=matrix===id?0:id"><TablePropertiesIcon/>{{matrix===id?'收起':'交付矩阵'}} #{{id}}</Button>
   <WorkDeliveryMatrix v-if="matrix" :work-item-id="matrix" :ids="scope" :refresh-key="row.revision"/>
  </template>
 </div>
</template>
