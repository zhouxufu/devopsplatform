<script setup>

import {computed,onBeforeUnmount,ref,watch} from 'vue'
import {toast} from '../../shared/composables/toast.js'
const props=defineProps({service:{type:String,required:true},canManage:Boolean})
const show=ref(false),loading=ref(false),saving=ref(false),error=ref(''),value=ref(0),policy=ref(null),preview=ref(null)
const valid=computed(()=>Number.isInteger(value.value)&&value.value>=0&&value.value<=10000)
const displayed=computed(()=>preview.value||policy.value)
const formatter=new Intl.NumberFormat('zh-CN',{maximumFractionDigits:2})
function fileSize(bytes){
 const units=['B','KiB','MiB','GiB','TiB']
 let unit=0
 while(bytes>=1024&&unit<units.length-1){bytes/=1024;unit++}
 return formatter.format(bytes)+' '+units[unit]
}
function groupLabel(group){
 if(group.scope==='environment')return group.environment
 return group.scope==='unknown'?'来源待核对':'通用制品'
}
let sequence=0,controller
async function load(proposed){
 const seq=++sequence;controller?.abort();controller=new AbortController();loading.value=true;error.value=''
 try{
  const query=proposed===undefined?'':'?keep_count='+encodeURIComponent(proposed)
  const response=await fetch(`api/services/${encodeURIComponent(props.service)}/artifact-retention`+query,{signal:controller.signal})
  const data=await response.json()
  if(!response.ok)throw Error(data.error||'制品保留策略读取失败')
  if(seq!==sequence)return
  if(proposed===undefined){policy.value=data;value.value=data.keep_count}
  else if(value.value===proposed)preview.value=data
 }
 catch(e){if(seq===sequence&&e.name!=='AbortError')error.value=e.message}
 finally{if(seq===sequence)loading.value=false}
}
function open(){show.value=true;policy.value=null;preview.value=null;load()}
async function save(){
 if(saving.value||loading.value||!policy.value||!valid.value)return
 saving.value=true;error.value='';const name=props.service,count=value.value,seq=sequence
 try{const r=await fetch(`api/services/${encodeURIComponent(name)}/artifact-retention`,{method:'PUT',headers:{'Content-Type':'application/json'},body:JSON.stringify({keep_count:count})});const data=await r.json();if(!r.ok)throw Error(data.error||'策略保存失败');if(seq===sequence){show.value=false;toast('制品保留策略已保存，将由自动清理任务执行','success')}}
 catch(e){if(seq===sequence)error.value=e.message}
 finally{if(seq===sequence)saving.value=false}
}
watch(value,()=>{preview.value=null})
watch(()=>props.service,()=>{sequence++;controller?.abort();show.value=false;policy.value=null;preview.value=null;loading.value=false;saving.value=false;error.value=''})
onBeforeUnmount(()=>{sequence++;controller?.abort()})



import {Button,NumberField,NumberFieldContent,NumberFieldDecrement,NumberFieldIncrement,NumberFieldInput,Sheet,SheetContent,SheetDescription,SheetFooter,SheetHeader,SheetTitle,Spinner} from '../../shared/shadcn-ui.js'
defineExpose({open})
</script>
<template>
 <Sheet :open="show" @update:open="show=$event">
  <SheetContent class="gap-0 overflow-hidden p-0 data-[side=right]:w-full data-[side=right]:sm:max-w-[480px]" :show-close-button="!saving" @interact-outside="event=>{if(saving)event.preventDefault()}" @escape-key-down="event=>{if(saving)event.preventDefault()}">
   <SheetHeader class="shrink-0 border-b p-5 pr-12">
    <SheetTitle>制品保留策略</SheetTitle>
    <SheetDescription>{{service}}</SheetDescription>
   </SheetHeader>
   <div class="retention-form min-h-0 flex-1 overflow-auto p-5">
    <div v-if="error" class="retention-error" role="alert">{{error}} <Button variant="outline" size="sm" :disabled="loading" @click="policy?load(value):load()">重试</Button></div>
    <p v-if="loading" role="status">{{policy?'正在预览清理范围…':'正在读取保留策略…'}}</p>
    <template v-if="policy">
     <div class="space-y-2">
      <label for="artifact-keep-count">每组保留最近多少份制品</label>
      <NumberField id="artifact-keep-count" v-model="value" :min="0" :max="10000" :disabled="saving||!canManage" aria-label="每组保留最近多少份制品"><NumberFieldContent><NumberFieldDecrement/><NumberFieldInput/><NumberFieldIncrement/></NumberFieldContent></NumberField>
      <small>分环境构建的制品在各自环境计数。通用制品合并计数。0 表示全部保留。</small>
     </div>
     <div class="retention-summary">
      当前制品 {{policy.total}} 份 · 累计清理 {{policy.cleaned}} 份<span v-if="policy.pending"> · 待完成清理 {{policy.pending}} 份</span>
     </div>
     <div v-if="displayed.groups?.length" class="space-y-2" aria-live="polite">
      <div class="flex flex-wrap items-center justify-between gap-2">
       <h3 class="text-sm font-medium">{{preview?'清理预览':'当前策略'}}</h3>
       <span v-if="preview" class="text-xs text-muted-foreground">{{preview.candidates}} 份候选，文件大小约 {{fileSize(preview.candidate_bytes)}}</span>
      </div>
      <dl class="divide-y rounded-md border px-3">
       <div v-for="group in displayed.groups" :key="group.scope+':'+(group.environment||'')" class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1 py-2 text-sm">
        <dt class="min-w-0 break-all">{{groupLabel(group)}}</dt>
        <dd class="text-xs text-muted-foreground tabular-nums">{{group.total}} 份<span v-if="group.protected"> · 保护 {{group.protected}} 份</span><span v-if="preview"> · 候选 {{group.candidates}} 份</span></dd>
       </div>
      </dl>
     </div>
     <small v-else-if="preview">暂无制品可清理。</small>
     <small>发布、回滚等引用中的制品，以及来源待核对的历史制品继续保留。保存后后台每分钟检查清理范围。</small>
     <small v-if="!canManage">仅管理员可以修改保留策略。</small>
    </template>
   </div>
   <SheetFooter class="flex-wrap border-t p-4">
    <Button v-if="canManage" variant="outline" :disabled="loading||saving||!policy||!valid" @click="load(value)">预览清理</Button>
    <Button v-if="canManage" :disabled="loading||saving||!policy||!valid" @click="save"><Spinner v-if="saving"/>保存策略</Button>
   </SheetFooter>
  </SheetContent>
 </Sheet>
</template>
<style scoped>.retention-form{display:grid;align-content:start;gap:14px;line-height:1.6}.retention-form p{margin:0}.retention-form small,.retention-summary{color:var(--muted-foreground);font-size:.75rem}.retention-error{color:var(--error)}</style>
