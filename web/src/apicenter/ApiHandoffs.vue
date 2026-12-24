<script setup>
import {computed,ref,onBeforeUnmount,watch} from 'vue'
import {useRoute,useRouter} from 'vue-router'
import {Badge,Button,Input,Spinner,Field,FieldLabel} from '../shared/shadcn-ui.js'
import {LinkIcon,PlusIcon,CheckIcon} from '@lucide/vue'
import PageSurface from '../shared/components/PageSurface.vue'
import PageHeader from '../shared/components/PageHeader.vue'
import DataTable from '../shared/components/DataTable.vue'
import OptionPicker from '../shared/components/OptionPicker.vue'
import {writeClipboardText} from '../shared/clipboardWrite.js'
import {confirmAction,toast} from '../shared/shadcnFeedback.js'
import {handoffLink} from '../shared/handoffEntry.js'
import {reportTime,documentDestination,openDocumentWorkspace} from './reportModel.js'
import {operationKey,handoffPayload} from './handoffModel.js'
import DocumentSearch from './DocumentSearch.vue'
import RequirementPicker from './RequirementPicker.vue'

const route=useRoute(),router=useRouter()
const feedback=ref('')
async function share(){
 const link=handoffLink(location.origin,detail.value.id)
 feedback.value=await writeClipboardText(link)?'对接链接已复制':link
}
const endpoint='api/api-documents/handoffs'
const work=computed(()=>Number(route.query.item)||0)
const detailID=computed(()=>route.path==='/handoffs'?'':route.path.slice('/handoffs/'.length))
const rows=ref([]),detail=ref(null),loading=ref(false),error=ref(''),saving=ref(false),saveError=ref('')
const before=ref([]),next=ref(0),keyword=ref(''),filter=ref('')
const draft=ref(null),picking=ref(false),original=ref('')
const dirty=computed(()=>!!draft.value&&JSON.stringify(draft.value)!==original.value)
const chosen=computed(()=>new Set(draft.value?.items.map(operationKey)))
const search=ref(''),group=ref(''),maintainer=ref(''),requirement=ref(''),service=ref(''),environment=ref('__all'),protocol=ref('http')
const services=ref([]),environments=ref([])
const envOptions=computed(()=>[{value:'__all',label:'全部环境'},{value:'__unassigned',label:'未区分环境'},...environments.value.map(env=>({label:env.display_name||env.name,value:env.name}))])
const listColumns=[{id:'title',label:'清单名称',size:320,flex:true,required:true},{id:'work',label:'关联工作项',size:158},{id:'item_count',label:'接口数',size:90},{id:'owner',label:'创建人',size:140},{id:'updated_at',label:'更新时间',size:190}]
const itemColumns=computed(()=>[{id:'api',label:'功能 / 接口路径',size:370,flex:true,required:true},{id:'scope',label:'应用 / 环境',size:200,required:true},{id:'note',label:'对接备注',size:300,flex:true,required:true},...(draft.value?[{id:'actions',label:'操作',size:80,pin:'right',required:true}]:[])])
const title=computed(()=>draft.value?(draft.value.id?'编辑清单':'新建清单'):detail.value?.title||'接口对接清单')
let controller
async function request(url,options){
 const response=await fetch(url,options),data=await response.json()
 if(!response.ok)throw Error(data.error||'请求失败')
 return data
}
async function load(){
 controller?.abort();controller=new AbortController()
 const {signal}=controller
 loading.value=true;error.value='';detail.value=null;rows.value=[];next.value=0
 const params=new URLSearchParams()
 if(detailID.value)params.set('id',detailID.value)
 else{
  if(work.value)params.set('work_item_id',work.value)
  if(filter.value)params.set('q',filter.value)
  if(before.value.length)params.set('before',before.value.at(-1))
 }
 try{
  const result=await request(endpoint+'?'+params,{signal})
  if(signal.aborted)return
  if(detailID.value)detail.value=result
  else{rows.value=result.items;next.value=result.next}
 }catch(reason){if(!signal.aborted)error.value=reason.message}
 finally{if(!signal.aborted)loading.value=false}
}
function find(){filter.value=keyword.value.trim();before.value=[];load()}
function open(id){router.push({path:id?'/handoffs/'+id:'/handoffs',query:work.value?{item:work.value}:{}})}
function view(record){openDocumentWorkspace(documentDestination(record,{operation:record.id}))}
function begin(){
 draft.value=detail.value?JSON.parse(JSON.stringify(detail.value)):{title:'',work_item_id:work.value,items:[]}
 feedback.value='';original.value=JSON.stringify(draft.value);saveError.value='';picking.value=!detail.value
 search.value='';group.value='';maintainer.value='';requirement.value='';service.value='';environment.value='__all';protocol.value='http'
 for(const [target,url] of [[services,'api/services'],[environments,'api/environments']]){
  if(!target.value.length)request(url).then(result=>{target.value=result}).catch(()=>toast('筛选项加载失败，可继续按路径选取','warning'))
 }
}
function toggle(record){
 if(saving.value)return
 const items=draft.value.items,index=items.findIndex(item=>operationKey(item)===operationKey(record))
 if(index>=0)items.splice(index,1)
 else if(items.length>=200)toast('最多选择 200 个接口','warning')
 else items.push({...record,note:''})
}
async function save(){
 if(saving.value)return
 saving.value=true;saveError.value=''
 try{
  const result=await request(endpoint,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(handoffPayload(draft.value))})
  draft.value=null;detail.value=result;saving.value=false
  if(!detailID.value)await open(result.id)
  feedback.value='清单已保存'
 }catch(reason){saveError.value=reason instanceof TypeError?'保存结果未知，请先回查清单':reason.message}
 finally{saving.value=false}
}
async function discard(){return !saving.value&&(!dirty.value||await confirmAction('未保存的清单修改将丢失。','放弃修改？'))}
async function back(){
 if(draft.value){if(await discard())draft.value=null;return}
 if(detailID.value)open(0)
 else router.push({path:'/documents',query:work.value?{requirement:work.value}:{}})
}
const removeGuard=router.beforeEach(async target=>{
 if(target.fullPath===route.fullPath)return true
 return discard()
})
watch([dirty,saving],()=>{if(window.parent!==window)window.parent.postMessage({type:'workspace.dirty',dirty:dirty.value,busy:saving.value},location.origin)})
watch(()=>draft.value?.work_item_id,()=>{requirement.value=''})
watch(work,()=>{before.value=[]})
watch(()=>route.fullPath,()=>{feedback.value='';draft.value=null;load()},{immediate:true})
watch(title,label=>{if(window.parent!==window)window.parent.postMessage({type:'workspace.label',label},location.origin)},{immediate:true})
onBeforeUnmount(()=>{controller?.abort();removeGuard()})
</script>
<template>
 <PageSurface fill class="h-dvh! gap-3 overflow-auto p-4!">
  <PageHeader compact show-back class="mb-0! shrink-0" :title="title" @back="back" help="清单引用选取时的接口快照，不改动上报记录。自定义清单对登录成员可见；关联工作项后，仅有权查看工作项的成员可见。">
   <template #actions>
    <template v-if="draft">
     <Button variant="outline" :disabled="saving" @click="back">取消</Button>
     <Button :disabled="saving||!draft.items.length||!draft.title.trim()||!dirty" @click="save"><Spinner v-if="saving"/>保存清单</Button>
    </template>
    <template v-else-if="detail">
     <span role="status" class="text-xs text-muted-foreground select-all break-all">{{feedback}}</span>
     <Button variant="outline" @click="share"><LinkIcon/>复制链接</Button>
     <Button v-if="detail.can_edit" @click="begin">编辑清单</Button>
    </template>
    <Button v-else-if="!detailID" :disabled="loading" @click="begin"><PlusIcon/>新建清单</Button>
   </template>
  </PageHeader>
  <div v-if="!draft&&!detailID" class="flex flex-wrap items-center gap-2">
   <Input v-model="keyword" class="max-w-sm" aria-label="搜索清单" placeholder="搜索清单名称或创建人" @keydown.enter="find"/>
   <Button variant="outline" :disabled="loading" @click="find">搜索</Button>
   <Button v-if="work" variant="secondary" @click="router.push('/handoffs')">工作项 #{{work}} · 查看全部</Button>
  </div>
  <div v-if="!draft&&error" role="alert" class="flex items-center gap-2 text-sm">{{error}}<Button variant="outline" @click="load">重试</Button></div>
  <template v-else-if="!draft&&!detailID">
   <DataTable fill compact :rows="rows" :columns="listColumns" row-key="id" table-key="api-handoffs" :loading="loading">
    <template #cell-title="{record}"><Button variant="link" class="max-w-full justify-start truncate p-0" @click="open(record.id)">{{record.title}}</Button></template>
    <template #cell-work="{record}"><Badge variant="secondary">{{record.work_item_id?'工作项 #'+record.work_item_id:'自定义'}}</Badge></template>
    <template #cell-item_count="{record}">{{record.item_count}}</template>
    <template #cell-owner="{record}">{{record.owner}}</template>
    <template #cell-updated_at="{record}">{{reportTime(record.updated_at)}}</template>
    <template #empty><p class="p-8 text-center text-sm text-muted-foreground">{{loading?'正在读取清单':filter?'没有匹配的清单':'暂无可见清单，可新建清单挑选接口'}}</p></template>
   </DataTable>
   <div v-if="before.length||next" class="flex justify-end gap-2"><Button variant="outline" :disabled="loading||!before.length" @click="before.pop();load()">上一页</Button><Button variant="outline" :disabled="loading||!next" @click="before.push(next);load()">下一页</Button></div>
  </template>
  <template v-else-if="draft||detail">
   <template v-if="draft">
    <div class="grid shrink-0 items-start gap-3 md:grid-cols-2">
     <Field><FieldLabel for="handoff-title">清单名称</FieldLabel><Input id="handoff-title" v-model="draft.title" :disabled="saving" maxlength="120" placeholder="例如：订单确认页联调"/></Field>
     <Field><FieldLabel>关联工作项（可选）</FieldLabel><RequirementPicker v-model="draft.work_item_id" :disabled="saving"/></Field>
    </div>
    <p v-if="saveError" class="text-sm text-destructive" role="alert">{{saveError}}</p>
    <div class="flex flex-wrap items-center gap-2">
     <Button size="sm" :variant="picking?'secondary':'ghost'" :aria-pressed="picking" @click="picking=true">挑选接口</Button>
     <Button size="sm" :variant="!picking?'secondary':'ghost'" :aria-pressed="!picking" @click="picking=false">已选 {{draft.items.length}} · 编辑备注</Button>
     <Button v-if="draft.work_item_id&&picking&&!requirement" variant="outline" size="sm" @click="requirement=String(draft.work_item_id)">仅看关联接口</Button>
     <span v-if="!draft.work_item_id" class="text-xs text-muted-foreground">自定义 · 登录成员可见</span>
    </div>
    <DocumentSearch v-show="picking" v-model:search="search" v-model:group="group" v-model:maintainer="maintainer" v-model:requirement="requirement" :protocol="protocol" :service="service" :services="services" :environment="environment" :environments="environments" @open="view">
     <template #scope>
      <OptionPicker v-model="service" aria-label="应用" class="w-44" all-label="全部应用" :options="services.map(app=>({label:app.display_name||app.name,value:app.name}))"/>
      <OptionPicker v-model="environment" aria-label="环境" class="w-36" :options="envOptions"/>
     </template>
     <template #advanced><Field><FieldLabel>协议</FieldLabel><OptionPicker v-model="protocol" :options="[{value:'http',label:'HTTP'},{value:'dubbo',label:'Dubbo'}]"/></Field></template>
     <template #actions="{record,loading:pending}"><Button size="sm" :disabled="saving||pending" :variant="chosen.has(operationKey(record))?'secondary':'outline'" @click="toggle(record)"><CheckIcon v-if="chosen.has(operationKey(record))"/><PlusIcon v-else/>{{chosen.has(operationKey(record))?'已选':'添加'}}</Button></template>
    </DocumentSearch>
   </template>
   <div v-else class="flex flex-wrap items-center gap-3 text-sm text-muted-foreground"><Badge variant="secondary">{{detail.work_item_id?'工作项 #'+detail.work_item_id:'自定义'}}</Badge>{{detail.item_count}} 个接口 · {{detail.owner}} · {{reportTime(detail.updated_at)}}</div>
   <DataTable v-if="!draft||!picking" fill compact :rows="(draft||detail).items" :columns="itemColumns" :row-key="operationKey" :table-key="draft?'api-handoff-edit':'api-handoff-detail'">
    <template #cell-api="{record}"><div class="flex items-center gap-2"><Badge variant="secondary">{{record.method}}</Badge><Button variant="link" class="h-auto min-w-0 justify-start truncate p-0" @click="view(record)">{{record.summary||record.path}}</Button></div><div class="truncate font-mono text-xs text-muted-foreground" :title="record.path">{{record.path}}</div></template>
    <template #cell-scope="{record}">{{record.service}} · {{record.environment||'未区分环境'}}<div class="text-xs text-muted-foreground">{{record.protocol.toUpperCase()}} · 快照 #{{record.snapshot_id}}</div></template>
    <template #cell-note="{record}"><Input v-if="draft" v-model="record.note" :disabled="saving" :aria-label="record.path+' 对接备注'" maxlength="500" placeholder="可填写用途或联调注意事项"/><span v-else class="whitespace-pre-wrap break-all">{{record.note||'—'}}</span></template>
    <template #cell-actions="{record}"><Button variant="ghost" size="sm" :disabled="saving" @click="toggle(record)">移除</Button></template>
    <template #empty>还没有选择接口</template>
   </DataTable>
  </template>
  <Spinner v-else-if="loading"/>
 </PageSurface>
</template>
