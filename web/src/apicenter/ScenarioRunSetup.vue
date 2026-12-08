<script setup>
import {computed,ref} from 'vue'
import {Accordion,AccordionContent,AccordionItem,AccordionTrigger,Badge,Button,Field,FieldLabel,Input,Spinner} from '../shared/shadcn-ui.js'
import OptionPicker from '../shared/components/OptionPicker.vue'
import DataSetEditor from './DataSetEditor.vue'
import {scenarioParameterValue} from './scenarioModel.js'
const props=defineProps({admin:Boolean,context:Object,cases:Array,caseID:Number,environment:String,selection:Object,values:Object,blocker:String,loading:Boolean,busy:Boolean,starting:Boolean,active:Boolean,uncertain:Boolean})
const emit=defineEmits(['case','environment','target','parameters','configure','refresh','send','stop','history'])
const selected=computed(()=>props.context.case?.id===props.caseID?props.context.case:null)
const opened=ref(''),draft=ref({})
const current=app=>app.targets?.find(item=>item.key===props.selection[app.service])
const params=app=>current(app)?.run_parameters||[]
const filled=app=>params(app).filter(field=>field.configured||scenarioParameterValue(props.values,app.service,field.name).trim()).length
const bindingApp=ref(''),bindingValues=ref({}),bindingError=ref(''),savingBindings=ref(false)
const clientEdit=ref(null)
const clientGroups=computed(()=>{
 const groups=new Map()
 for(const app of props.context.applications||[]){
  for(const client of current(app)?.oauth_clients||[]){
   if(!groups.has(client.key))groups.set(client.key,[])
   groups.get(client.key).push({app,client})
  }
 }
 return [...groups].map(([key,entries])=>({key,entries,primary:entries.find(e=>e.client.linked)||entries[0]}))
})
const otherBindings=app=>(current(app)?.missing_bindings||[]).filter(key=>!(current(app)?.oauth_clients||[]).some(client=>key===client.key+'Id'||key===client.key+'Secret'))
const missingClient=({app,client})=>(current(app)?.missing_bindings||[]).some(key=>key===client.key+'Id'||key===client.key+'Secret')
const editing=computed(()=>!!opened.value||!!bindingApp.value||!!clientEdit.value)
function editClient(entry){closeBindings();clientEdit.value=entry}

function closeBindings(){clientEdit.value=null;bindingApp.value='';bindingValues.value={};bindingError.value=''}
async function saveBindings(app){
 if(savingBindings.value||!props.admin)return
 const target=current(app)
 savingBindings.value=true;bindingError.value=''
 try{
  const response=await fetch('api/api-testing/scenario-cases/'+props.caseID+'/bindings',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({service:app.service,environment:props.environment,case_revision:selected.value.revision,target_key:target.key,fingerprint:target.fingerprint,variables_digest:app.variables_digest,client_key:clientEdit.value?.client.key,client_revision:clientEdit.value?.client.revision,values:bindingValues.value})})
  if(!response.ok)throw Error((await response.json()).error||'保存绑定失败')
  closeBindings();emit('refresh')
 }catch(e){bindingError.value=e.message}finally{savingBindings.value=false}
}
const fieldLabels=Object.assign(Object.create(null),{ownerSecondBusHouseId:'测试房源 ID',visitShareRequestId:'分享请求 ID',selfVisitEventId:'自访事件 ID',guestVisitEventId:'访客事件 ID'})
function edit(app){
 opened.value=app.service
 draft.value=Object.fromEntries(params(app).map(field=>[field.name,scenarioParameterValue(props.values,app.service,field.name)]))
}
function apply(app){
 emit('parameters',app.service,Object.fromEntries(params(app).map(field=>[field.name,(draft.value[field.name]||'').trim()])))
 opened.value=''
}
const firstCondition=computed(()=>selected.value?.preconditions?.split(/(?<=[。！？])|\n/)[0])
const description=computed(()=>{
 const text=selected.value?.test_data||''
 try{return JSON.stringify(JSON.parse(text),null,2)}catch{return text}
})
</script>
<template>
 <section class="min-w-0 space-y-4" aria-label="场景执行准备">
  <div class="flex flex-wrap items-start justify-between gap-3">
   <div class="min-w-0 flex-1 basis-64">
    <OptionPicker :model-value="caseID" :options="cases.map(item=>({value:item.id,label:item.name}))" :disabled="busy||loading||editing" aria-label="执行业务场景" placeholder="选择业务场景" class="!h-auto !w-auto max-w-full whitespace-normal border-transparent px-0 text-lg font-semibold shadow-none [&>span]:whitespace-normal" @update:model-value="emit('case',$event)"/>
    <p v-if="selected" class="text-xs text-muted-foreground">TC-{{caseID}} · v{{selected.revision}} · {{selected.steps.length}} 步 · {{selected.data_rows?.length||1}} 组数据</p>
   </div>
   <div class="flex flex-col items-end gap-1">
    <Button v-if="active" variant="destructive" @click="emit('stop')">停止执行</Button>
    <Button v-else :disabled="busy||!!blocker||editing" @click="emit('send')"><Spinner v-if="starting"/>执行用例</Button>
    <span role="status" class="text-xs text-muted-foreground">{{blocker||(bindingApp||clientEdit?'请先保存或取消环境绑定':editing?'请先应用本次参数':'已就绪')}}</span>
    <Button v-if="uncertain" variant="outline" size="sm" @click="emit('history')">核对执行记录</Button>
   </div>
  </div>
  <div class="flex flex-wrap items-center gap-2 border-y py-2">
   <span class="text-sm">执行环境</span><OptionPicker :model-value="environment" :options="context.environments.map(item=>({value:item.name,label:item.display_name||item.name}))" :disabled="busy||loading||editing||!caseID" aria-label="场景执行环境" placeholder="选择共同环境" class="!w-auto" @update:model-value="emit('environment',$event)"/>
   <Badge v-if="context.protected" variant="outline">受保护环境</Badge>
   <Button variant="ghost" size="sm" class="ml-auto" :disabled="busy||loading||editing||!caseID" @click="opened='';emit('refresh')"><Spinner v-if="loading"/>刷新配置</Button>
  </div>
  <section v-if="clientGroups.length" class="space-y-2 rounded-lg border p-3" aria-label="环境登录凭据">
   <strong class="text-sm">环境登录凭据</strong>
   <div v-for="group in clientGroups" :key="group.key" class="space-y-1 text-sm">
    <div class="flex flex-wrap items-center gap-2"><span>{{group.key}}</span>
     <span class="text-muted-foreground">{{group.primary.client.revision?'已配置':group.entries.every(e=>!missingClient(e))?'沿用应用配置':'待配置'}}</span>
     <Button v-if="admin&&(!group.primary.client.revision||group.primary.client.linked)" size="sm" variant="outline" class="ml-auto" :disabled="busy||loading||editing" @click="editClient(group.primary)">{{group.primary.client.linked?'更新环境凭据':'配置环境凭据'}}</Button>
    </div>
    <div v-for="entry in group.entries" :key="entry.app.service" class="flex flex-wrap items-center gap-2 text-muted-foreground"><span>{{entry.app.display_name||entry.app.service}}</span>
     <span v-if="entry.client.linked">已引用</span><span v-else-if="!missingClient(entry)">使用原应用配置</span>
     <Button v-if="admin&&entry.client.revision&&!entry.client.linked" size="sm" variant="outline" class="ml-auto" :disabled="busy||loading||editing" @click="editClient(entry)">选用环境凭据</Button>
    </div>
   </div>
   <form v-if="clientEdit" class="space-y-3 border-t pt-3" @submit.prevent="saveBindings(clientEdit.app)">
    <p class="text-sm text-muted-foreground">{{context.environments.find(e=>e.name===environment)?.display_name||environment}} · {{clientEdit.client.key}}。{{clientEdit.client.revision&&!clientEdit.client.linked?'此应用将引用已保存的客户端凭据。':'使用此客户端的应用和用例共用这对凭据。'}}</p>
    <div v-if="!clientEdit.client.revision||clientEdit.client.linked" class="grid gap-3 sm:grid-cols-2">
     <Field><FieldLabel for="test-client-id">客户端 ID</FieldLabel><Input id="test-client-id" v-model="bindingValues[clientEdit.client.key+'Id']" autocomplete="off" required maxlength="4096" :disabled="savingBindings"/></Field>
     <Field><FieldLabel for="test-client-secret">客户端密钥</FieldLabel><Input id="test-client-secret" v-model="bindingValues[clientEdit.client.key+'Secret']" type="password" autocomplete="new-password" required maxlength="4096" :disabled="savingBindings"/></Field>
    </div>
    <p v-if="bindingError" role="alert" class="text-sm text-destructive">{{bindingError}}</p>
    <Button size="sm" type="submit" :disabled="savingBindings"><Spinner v-if="savingBindings"/>{{clientEdit.client.revision&&!clientEdit.client.linked?'确认选用':'保存环境凭据'}}</Button> <Button type="button" size="sm" variant="ghost" :disabled="savingBindings" @click="closeBindings">取消</Button>
   </form>
  </section>
  <section v-for="app in context.applications" :key="app.service" class="min-w-0 divide-y rounded-lg border">
   <div class="flex flex-wrap items-center gap-2 px-3 py-2">
    <strong>{{app.display_name||app.service}}</strong><small v-if="app.display_name&&app.display_name!==app.service" class="text-muted-foreground">{{app.service}}</small>
    <OptionPicker :model-value="selection[app.service]" :options="(app.targets||[]).map(t=>({value:t.key,label:t.label+' · '+t.base_url}))" :disabled="busy||loading||editing" :aria-label="app.service+' 场景执行入口'" placeholder="选择执行入口" class="sm:ml-auto sm:!w-auto max-w-full" @update:model-value="opened='';emit('target',app.service,$event)"/>
    <Button v-if="admin" size="sm" variant="ghost" :disabled="busy||loading||editing" @click="emit('configure',app)">配置测试入口</Button>
   </div>
   <div v-if="otherBindings(app).length" class="flex flex-wrap items-center gap-2 px-3 py-2 text-sm">
    <strong>应用变量</strong><span class="min-w-0 break-all text-muted-foreground">待绑定 {{otherBindings(app).join('、')}}</span>
    <Button v-if="admin" size="sm" variant="outline" class="ml-auto" :disabled="busy||loading||editing" @click="bindingApp=app.service">补齐环境绑定</Button>
    <span v-else class="ml-auto text-muted-foreground">请管理员补齐绑定</span>
   </div>
   <form v-if="bindingApp===app.service" class="space-y-3 bg-muted/30 p-3" @submit.prevent="saveBindings(app)">
    <p class="text-sm">保存到 {{app.display_name||app.service}} 的{{context.environments.find(e=>e.name===environment)?.display_name||environment}}运行变量，同一应用环境下共用。</p>
    <div class="grid min-w-0 gap-3 sm:grid-cols-2"><Field v-for="key in otherBindings(app)" :key="key"><FieldLabel :for="'binding-'+key" class="break-all">{{key}}</FieldLabel><Input :id="'binding-'+key" v-model="bindingValues[key]" type="password" autocomplete="new-password" required maxlength="4096" :disabled="savingBindings"/></Field></div>
    <p v-if="bindingError" role="alert" class="text-sm text-destructive">{{bindingError}}</p>
    <Button size="sm" type="submit" :disabled="savingBindings"><Spinner v-if="savingBindings"/>保存绑定</Button> <Button type="button" variant="ghost" size="sm" :disabled="savingBindings" @click="closeBindings">取消</Button>
   </form>
   <div v-if="params(app).length" class="flex flex-wrap items-center gap-2 px-3 py-2 text-sm">
    <strong>本次参数</strong><span class="text-muted-foreground">{{filled(app)}} / {{params(app).length}} 项就绪</span>
    <Button size="sm" variant="outline" class="ml-auto" :disabled="busy||loading||editing" @click="edit(app)">填写本次参数</Button>
   </div>
   <form v-if="opened===app.service" class="space-y-3 bg-muted/30 p-3" @submit.prevent="apply(app)">
    <div class="grid min-w-0 gap-3 sm:grid-cols-2">
     <Field v-for="field in params(app)" :key="field.name"><FieldLabel :for="'run-param-'+field.name" class="flex-wrap break-all">{{fieldLabels[field.name]||field.name}}<small v-if="fieldLabels[field.name]" class="text-muted-foreground">{{field.name}}</small></FieldLabel>
      <Input :id="'run-param-'+field.name" v-model="draft[field.name]" maxlength="4096" :required="!field.configured" pattern=".*\S.*" :placeholder="field.configured?'留空沿用环境值':'填写本次测试值'" autocomplete="off"/>
     </Field>
    </div>
    <Button type="submit" size="sm">应用到本次执行</Button> <Button type="button" size="sm" variant="ghost" @click="opened=''">取消</Button>
   </form>
  </section>
  <template v-if="selected">
   <Accordion v-if="firstCondition||description||selected.data_rows?.length" type="single" collapsible><AccordionItem value="notes">
    <AccordionTrigger class="py-2 text-sm text-muted-foreground"><span class="line-clamp-1">用例说明<span v-if="firstCondition"> · {{firstCondition}}</span></span></AccordionTrigger><AccordionContent>
    <p class="mt-2 whitespace-pre-wrap break-words">{{selected.preconditions}}</p><pre v-if="description" class="mt-2 whitespace-pre-wrap break-all text-xs">{{description}}</pre>
    <DataSetEditor v-if="selected.data_rows?.length" :model-value="selected.data_rows" readonly/>
   </AccordionContent></AccordionItem></Accordion>
   <h3 class="font-semibold">执行步骤</h3>
   <ol class="grid min-w-0 gap-px overflow-hidden rounded-md border bg-border sm:grid-cols-2">
    <li v-for="(step,index) in selected.steps" :key="step.id||index" class="flex min-w-0 items-start gap-3 bg-background px-3 py-2">
     <span class="pt-0.5 font-mono text-xs text-muted-foreground">{{String(index+1).padStart(2,'0')}}</span>
     <Accordion type="single" collapsible class="min-w-0 flex-1"><AccordionItem value="step" class="border-0"><AccordionTrigger class="py-0.5 text-sm font-medium"><span class="min-w-0"><span class="block">{{step.name}}</span><span class="block truncate text-xs font-normal text-muted-foreground">{{step.extractions?.length?'提取 '+step.extractions.map(item=>item.name).join('、'):[step.request?.method,step.request?.path||step.request?.rpc?.method||step.kind].filter(Boolean).join(' ')}}</span></span></AccordionTrigger><AccordionContent>
      <div class="mt-1 space-y-1 break-all text-xs"><p>{{step.service}} {{step.request?.method}} {{step.request?.path||step.request?.rpc?.method||step.kind}}</p><p v-if="step.action">{{step.action}}</p><p v-if="step.expected">预期 · {{step.expected}}</p><p v-if="step.extractions?.length">提取 · {{step.extractions.map(item=>item.name).join('、')}}</p></div>
     </AccordionContent></AccordionItem></Accordion>
    </li>
   </ol>
  </template>
 </section>
</template>
