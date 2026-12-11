<script setup>
import {computed} from 'vue'
import {Tabs,TabsList,TabsTrigger,TabsContent,Button} from '../shared/shadcn-ui.js'
import AuthenticationSummary from './AuthenticationSummary.vue'
import ResponseViewer from './ResponseViewer.vue'
import SSEViewer from './SSEViewer.vue'
import {checkType,eventSelectionLabel} from './responseModel.js'

const props=defineProps({step:{type:Object,required:true},active:Boolean,canEdit:Boolean})
defineEmits(['logs','assert','extract'])
const outcome=computed(()=>props.step.result||{})
const checks=computed(()=>[...(outcome.value.checks||[])].sort((left,right)=>Number(left.passed)-Number(right.passed)))
const network=computed(()=>!props.step.kind||['http','dubbo'].includes(props.step.kind))
const initialTab=computed(()=>{
 if(checks.value.some(check=>!check.passed)) return 'checks'
 if(props.step.extractions?.some(item=>item.status==='failed')) return 'extractions'
 return checks.value.length?'checks':'request'
})
const skipReasons={branch_not_selected:'该分支未被选中',execution_stopped:'执行已停止，该步骤未发送请求'}
const sources={json:'JSON 响应正文',header:'响应头',sse:'SSE 匹配事件'}
</script>

<template>
 <div class="step-details">
  <p v-if="outcome.error" class="break-words font-medium text-destructive">{{outcome.error}}</p>
  <p v-if="step.skip_reason">{{skipReasons[step.skip_reason]||step.skip_reason}}</p>
  <p v-if="step.branch_taken!=null">条件结果 · {{step.branch_taken?'真分支':'假分支'}}</p>
  <Tabs :default-value="initialTab">
   <TabsList class="mb-2 h-auto! max-w-full flex-wrap">
    <TabsTrigger v-if="checks.length" value="checks">断言结果 · {{checks.length}}</TabsTrigger>
    <TabsTrigger value="request">{{network?'请求信息':'节点信息'}}</TabsTrigger>
    <TabsTrigger v-if="network&&step.status!=='skipped'&&step.status!=='pending'" value="response">{{step.request?.mode==='sse'?'响应事件':'响应正文'}}</TabsTrigger>
    <TabsTrigger v-if="step.extractions?.length" value="extractions">变量提取 · {{step.extractions.length}}</TabsTrigger>
   </TabsList>
   <TabsContent v-if="checks.length" value="checks">
    <ul class="divide-y">
     <li v-for="(check,index) in checks" :key="index" class="py-2">
      <div class="flex flex-wrap items-baseline gap-x-3 gap-y-1">
       <strong>{{checkType(check.type)}}</strong><code v-if="check.path">{{check.path}}</code>
       <span v-if="check.type?.startsWith('sse_')&&check.type!=='sse_count'">{{check.event||'全部事件'}} · {{eventSelectionLabel(check.select)}}</span>
       <span :class="check.passed?'text-muted-foreground':'font-medium text-destructive'">{{check.message||(check.passed?'通过':'未通过')}}</span>
      </div>
      <dl v-if="check.detail_available" class="step-values mt-1 max-w-2xl">
       <div><dt>期望值</dt><dd><code>{{check.expected}}</code></dd></div>
       <div><dt>实际值</dt><dd><code>{{check.actual}}</code></dd></div>
      </dl>
      <span v-else class="text-xs text-muted-foreground">旧记录未保存期望值和实际值</span>
     </li>
    </ul>
   </TabsContent>
   <TabsContent value="request">
    <dl class="step-values">
     <div v-if="step.action"><dt>操作</dt><dd>{{step.action}}</dd></div>
     <div v-if="step.expected"><dt>预期结果（人工核对）</dt><dd>{{step.expected}}</dd></div>
     <div v-if="network"><dt>请求</dt><dd><code>{{step.request?.method}} {{step.request?.path}}</code></dd></div>
     <div v-if="outcome.status||outcome.protocol==='dubbo'"><dt>响应</dt><dd>{{outcome.protocol==='dubbo'?(outcome.rpc_success?'RPC 成功':'RPC 未成功'):'HTTP '+outcome.status}} {{outcome.exception_type}} {{outcome.exception_message}}</dd></div>
     <div v-if="step.service"><dt>应用 / 环境</dt><dd>{{[step.service,step.environment].filter(Boolean).join(' · ')}}</dd></div>
     <div v-if="step.target||outcome.url"><dt>调用目标</dt><dd>{{[step.target?.label,outcome.url||step.target?.base_url].filter(Boolean).join(' · ')}}</dd></div>
     <div v-if="step.document_id"><dt>文档快照</dt><dd>#{{step.document_id}}</dd></div>
     <div v-if="outcome.trace_id"><dt>请求标识</dt><dd><code>{{outcome.trace_id}}</code> <Button variant="link" size="sm" @click="$emit('logs')">查询日志</Button></dd></div>
     <div v-if="network&&outcome.duration_ms!=null&&['failed','success'].includes(step.status)"><dt>耗时</dt><dd>{{outcome.duration_ms}} ms</dd></div>
     <div v-if="!network"><dt>节点类型</dt><dd>{{({condition:'条件判断',parallel:'并行开始',join:'汇合'})[step.kind]||step.kind}}</dd></div>
    </dl>
    <AuthenticationSummary :authentication="outcome.authentication"/>
   </TabsContent>
   <TabsContent value="response">
    <SSEViewer v-if="step.request?.mode==='sse'" :events="outcome.events||[]" :active="active&&step.status==='running'" :can-assert="canEdit" :can-extract="canEdit" @assert="$emit('assert',$event)" @extract="$emit('extract',$event)"/>
    <ResponseViewer v-else :body="outcome.body||''" :truncated="outcome.truncated" :can-assert="canEdit" :can-extract="canEdit" @assert="$emit('assert',$event)" @extract="$emit('extract',$event)"/>
   </TabsContent>
   <TabsContent v-if="step.extractions?.length" value="extractions">
    <ul class="divide-y">
     <li v-for="item in step.extractions" :key="item.name" class="flex flex-wrap items-baseline gap-x-3 py-2">
      <strong>{{item.name}}</strong><span>{{sources[item.source]||item.source}}</span>
      <span v-if="item.source==='sse'">{{item.event||'全部事件'}} · {{eventSelectionLabel(item.select)}}</span>
      <code>{{item.path}}</code><span :class="{'text-destructive':item.status==='failed'}">{{item.message}}</span>
     </li>
    </ul>
   </TabsContent>
  </Tabs>
 </div>
</template>

<style scoped>
.step-details { display: grid; gap: .75rem; padding: .75rem 1rem; background: var(--muted); border-radius: var(--radius); overflow-wrap: anywhere; }
.step-values { display: grid; grid-template-columns: repeat(2,minmax(0,1fr)); gap: .5rem 1rem; }
.step-values dt { color: var(--muted-foreground); font-size: .75rem; }
.step-values dd, code { white-space: pre-wrap; }
@media(max-width:640px){.step-details { padding: .625rem; }.step-values { grid-template-columns: minmax(0,1fr); }}
</style>
