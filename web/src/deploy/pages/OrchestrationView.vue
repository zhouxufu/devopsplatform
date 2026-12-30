<script setup>
import DesignGaps from '../../research/components/DesignGaps.vue'
import ReasonDisclosure from '@/shared/ReasonDisclosure.vue'

import ListPagination from '../../shared/components/ListPagination.vue'
import ReleaseChecklist from '../components/ReleaseChecklist.vue'
import SQLReviewNotice from '../components/SQLReviewNotice.vue'
import {addToSelection} from '../../workbench/eventReview.js'
import {publicationInput, recheckPublication} from '../publicationDifference.js'
import {releaseOrderLabel} from '../buildNumber.js'
import {formatUnixTime} from '../../shared/datePresentation.js'

import DeliveryFlowStatus from '../components/DeliveryFlowStatus.vue'
import PreparationScopeNotice from '../components/PreparationScopeNotice.vue'
import WorkDeliveryEditor from '../components/WorkDeliveryEditor.vue'
import {deliveryHash,deliveryStateLabel,receiptDecision} from '../deliveryFlow.js'
import DeliveryReviewContent from '../../research/components/DeliveryReviewContent.vue'
import ManualPublicationPanel from '../components/ManualPublicationPanel.vue'
import DeliveryDispatchSummary from '../components/DeliveryDispatchSummary.vue'
import ArtifactOutputs from '../components/ArtifactOutputs.vue'
import {manualRecoveryBlocker} from '../manualRecovery.js'
import DataTable from "../../shared/components/DataTable.vue"

import {applicationOption} from '../../shared/applicationName.js'
import {useTableLayout} from '../../shared/composables/tableLayout.js'
const {pinTableActions}=useTableLayout()





import {openWorkspace} from '../../research/api.js'
import {blockerDestination} from '../deliveryBlocker.js'
import {randomUUID} from '../../shared/uuid.js'

import EnvironmentsView from './EnvironmentsView.vue'
import DeliverySourcePicker from '../components/DeliverySourcePicker.vue'
import {nodeKindLabel, nodeTypeWarning} from '../nodePresentation.js'
import ApplicationResourcesEditor from '../components/ApplicationResourcesEditor.vue'
import CodePreparationPanel from '../components/CodePreparationPanel.vue'
import ChangeDeploymentPanel from '../components/ChangeDeploymentPanel.vue'
import WorkflowPreparation from '../components/WorkflowPreparation.vue'
import OperationPlanPreview from '../components/OperationPlanPreview.vue'
import DateRangeFilter from '../../shared/components/DateRangeFilter.vue'
import {computed, inject, nextTick, onMounted, onBeforeUnmount, ref, watch} from 'vue'
import {useRoute, useRouter, onBeforeRouteLeave, onBeforeRouteUpdate} from 'vue-router'
import PageHeader from '../../shared/components/PageHeader.vue'

import HelpTip from '../../shared/components/HelpTip.vue'

import {toast} from '../../shared/composables/toast.js'
import ExecutionResourcePlan from '../components/ExecutionResourcePlan.vue'
import {executionIssue} from '../executionGroups.js'
import DeliveryStepNavigator from '../components/DeliveryStepNavigator.vue'
import DeliveryDispositionDialog from '../components/DeliveryDispositionDialog.vue'
import { canDispose, dependentNodes, focusStep, waitingSteps, scheduledStep, needsReceipt, reviewProgress, recoveryScope } from '../deliverySchedule.js'
import DeliveryNodeEditor from '../components/DeliveryNodeEditor.vue'
import ResourceDeliveryContent from '../components/ResourceDeliveryContent.vue'
import {resourceContentGroups,nodeContentTargets} from '../deliveryContentPresentation.js'
import SQLPlanPreview from '../components/SQLPlanPreview.vue'
import ESPlanPreview from '../components/ESPlanPreview.vue'
import RedisPlanPreview from '../components/RedisPlanPreview.vue'
import NacosPlanPreview from '../components/NacosPlanPreview.vue'
import ReleaseNotice from '../components/ReleaseNotice.vue'
import {browserView} from '../../shared/viewMemory.js'
import {preparationIdentity,environmentWorkflow,rebindDeliveryDraft} from '../workflowPreparation.js'

const api=inject('api'), globalEnvironment=inject('globalEnvironment'), route=useRoute(), router=useRouter()
const screen=ref('list'), area=ref(route.query.area==='templates'?'templates':'runs'), phase=ref(1), busy=ref(false), reading=ref(false), me=ref({})
const confirming=ref(false)
async function confirmDelivery(content,title='请确认',options={}){if(confirming.value)return false;confirming.value=true;try{return await confirmAction(content,title,options)}finally{confirming.value=false}}
const releaseNotice=ref(null),noticeState=ref({dirty:false,busy:false})
const templates=ref([]), services=ref([]), versions=ref([]), environments=ref([]), changes=ref([]), owners=ref([]),reviewUsers=ref([]),reviewComment=ref('')
const page=ref({items:[],total:0,page:1,page_size:20})
const filters=ref({q:'',status:'',environment:'',version_id:'',owner:'',start:'',end:'',page:1,page_size:20})
const showRunFilters = ref(false)
const runSettingsHost = ref(null)
const extraRunFilterCount = computed(() => [filters.value.version_id, filters.value.owner, filters.value.start || filters.value.end].filter(Boolean).length)
const viewDefaults={...filters.value};let viewMemory
const request=ref({execution_mode:'dependencies',strategy_kind:'standard',template_id:0,version_id:0,source_type:'work_items',selected_change_ids:null,environment:'',reason:'',artifacts:{},nodes:[],order_confirmed:false})
const approvalSettings=ref(null)
const environmentDefaults=ref({}),defaultsLoading=ref(false);let defaultsSeq=0
const preparationState=ref({}),preparationLocked=computed(()=>!!(preparationState.value.active||preparationState.value.pending))
function canChangePreparation(){if(confirming.value)return false;if(!preparationLocked.value)return true;toast('代码准备尚未结束，请先核对恢复或取消准备，再调整范围、环境或制品来源','warning');return false}
const existingApps=computed(()=>appNames.value.filter(n=>request.value.artifact_sources?.[n]!=='build'))
const buildApps=computed(()=>appNames.value.filter(n=>request.value.artifact_sources?.[n]==='build'))
const artifactSourceOptions=[{value:'build',label:'按本次范围合并并构建'},{value:'existing',label:'使用已有制品'}]
const workflowHasPreparation=computed(()=>!!selectedTemplate.value?.preparation?.length)
const workflowHasCode=computed(()=>selectedTemplate.value?.preparation?.some(n=>['code-prepare','code-verify'].includes(n.kind)))
const workflowReady=ref(false)
function preparationCheckpoint(value){if(!value.id)workflowReady.value=false;request.value.preparation_run_id=value.id;request.value.preparation_client_id=value.client_id}
const preparationRecord=ref(null),workflowRun=ref(null),preparedContinuation=ref(null),completedScopeState=ref({review:null,loading:false,error:''}),contentEditorItem=ref(null),contentEditorState=ref({dirty:false,busy:false})
const continuationScope=ref(null)
const canContinuePreparation=computed(()=>preparationRecord.value?.status==='success' && preparationRecord.value.record?.can_continue_preparation!==false)
const readyToContinue=computed(()=>canContinuePreparation.value&&canManage(preparationRecord.value)&&preparedContinuation.value&&!completedScopeState.value.loading&&!completedScopeState.value.error&&(!preparedContinuation.value.preparation||!!completedScopeState.value.review&&!completedScopeState.value.review.changed))
function rememberPreparation(value){workflowRun.value=value}
async function continuePreparedDelivery(){
 if(busy.value||!readyToContinue.value)return
 await continuationScope.value?.refresh()
 if(!readyToContinue.value)return
 busy.value=true
 try{
  const latest=await api('api/delivery/preparations/runs/'+preparationRecord.value.id)
  if(latest.record?.execution_id)return await openDetail(latest,true)
  preparationRecord.value=latest
  if(!readyToContinue.value)return
  const original=preparationRecord.value.plan.preparation_request,ready=preparedContinuation.value
  request.value={...clone(original),artifacts:{},nodes:[],preparation_run_id:preparationRecord.value.id}
  await nextTick();await loadEnvironmentDefaults(false);await refreshDraft(false)
  if(scopeError.value)return
  await usePreparedCode(ready);await nextTick()
  request.value.artifact_sources=clone(original.artifact_sources??null);request.value.preparation_run_id=preparationRecord.value.id;workflowReady.value=true
  phase.value=2;screen.value='prepare'
  await router.replace({path:'/orchestration',query:original.version_id?{version:String(original.version_id)}:{work_items:(original.work_item_ids||[]).join(',')}})
  persistDraft()
  toast('已接续原准备结果；在本页核对执行步骤并预检，不会自动发布','success')
 }catch(e){toast(e.message,'error')}finally{busy.value=false}
}
async function restartPreparation(){
 const run=screen.value==='preparation-detail'?preparationRecord.value:workflowRun.value
 if(busy.value||!run?.plan?.preparation_request||!canManage(run)||!['failed','canceled','rejected','success'].includes(run.status))return
 if(!await confirmDelivery('保留原准备记录，按当前变更重新选择范围和环境？仍需重新预览与确认，不会自动合并、构建或发布。','重新准备'))return
 busy.value=true
 try{
  const original=run.plan.preparation_request
  screen.value='preparation-detail'
  request.value={...clone(original),selected_change_ids:original.source_type==='changes'?[...(original.source_change_ids||original.selected_change_ids||[])]:null,artifacts:{},nodes:[],preparation_run_id:0,preparation_client_id:'',code_preparation_id:''}
  availableChanges.value=[];workflowReady.value=false;workflowRun.value=null;preview.value=null
  await loadEnvironmentDefaults(true);await refreshDraft(true)
  phase.value=1;screen.value='prepare'
  await router.replace({path:'/orchestration',query:original.version_id?{version:String(original.version_id)}:{work_items:(original.work_item_ids||[]).join(',')}})
  persistDraft()
 }catch(e){toast(e.message,'error')}finally{busy.value=false}
}
const checklistFocus=ref(null)
function checklistOwner(id){
 const change=scopeChanges.value.find(c=>c.id===id)
 if(!change||!canManage(change))return null
 const linked=change.work_items||[], origin=change.delivery_ownership?.origin_work_item_id
 return origin?linked.find(w=>w.id===origin):linked.length===1?linked[0]:null
}
function editChecklistChange(id,order){
 const item=checklistOwner(id)
 if(item)editDeliveryContent(item,{id,order})
}
async function editDeliveryContent(item,focus=null){
 if(!canChangePreparation()||busy.value||workflowReady.value)return
 checklistFocus.value=focus;contentEditorItem.value=item
}
async function editChecklistOrder(){
 if(!canChangePreparation()||busy.value)return
 phase.value=2;await nextTick();document.querySelector('.preparation-steps')?.scrollIntoView({block:'start'})
}
const reopenedInChecklist=ref(false)
async function closeContentEditor(){
 if(reopenedInChecklist.value){await contentSaved();return}
 contentEditorItem.value=null;contentEditorState.value={dirty:false,busy:false}
}
async function contentSaved(reason){
 if(reason==='reopened'){preview.value=null;reopenedInChecklist.value=true;return}
 reopenedInChecklist.value=false
 const fromChecklist=!!checklistFocus.value
 checklistFocus.value=null;contentEditorItem.value=null;contentEditorState.value={dirty:false,busy:false}
 preview.value=null;availableChanges.value=[]
 let refreshed=false
 await task(async()=>{await load();await refreshDraft(false,fromChecklist);refreshed=!scopeError.value})
 if(fromChecklist)phase.value=2
 if(fromChecklist&&refreshed&&screen.value==='prepare')await resolve()
}
const frozenPreparationInput=computed(()=>preparationRecord.value?{...preparationRecord.value.plan.preparation_request,preparation_run_id:preparationRecord.value.id}:null)
function updatePreparationRecord(run){
 if(screen.value!=='preparation-detail'||run?.id!==preparationRecord.value?.id)return
 if(run.record?.execution_id){openDetail(run,true).catch(e=>toast(e.message,'error'));return}
 preparationRecord.value=run.record?run:{...run,record:preparationRecord.value.record}
}
async function restorePreparation(id){
 const run=await api('api/delivery/preparations/runs/'+id)
 if(!run.plan.preparation_request)throw Error('该准备记录不属于当前统一交付流程')
 if(run.record?.execution_id)return openDetail(run,true)
 pollError.value='';preparationRecord.value=run;preparedContinuation.value=null;completedScopeState.value={review:null,loading:false,error:''};screen.value='preparation-detail'
 await router.replace({path:'/orchestration',query:{run:String(run.id),stage:'preparation'}})
}
async function useWorkflowPreparation(value){preparedContinuation.value=value;request.value.preparation_run_id=value.run_id;workflowReady.value=true;if(value.id)await usePreparedCode(value);else preview.value=null}
const preparationProtected=computed(()=>{const e=environments.value.find(e=>e.name===request.value.environment);return !!e&&(e.protected||e.purpose==='production')})
const draftStorageKey=()=>`lp-delivery-draft:${me.value.username||'local'}:${window.name||'standalone'}:${sourceVersion||sourceWorkItemIDs.join(',')||(sourceChanges.length?'changes:'+sourceChanges.join(','):(request.value.work_item_ids||[]).join(','))||'general'}${workItemSelection?':selected:'+workItemSelection.join(','):''}`
// Restore user ordering only against the same generated steps, scope and policy.
function stepsBaseline(plan){
 if(!plan?.steps_digest||!plan.policy_digest)return ''
 return JSON.stringify([plan.strategy_kind,plan.template?.id,plan.policy_digest,plan.scope?.source_digest||plan.scope?.digest,plan.scope?.changes.map(c=>c.id),plan.steps_digest])
}
let restoredStepsBaseline=''
function persistDraft(){if(!mounted)return;try{if(screen.value==='prepare'||screen.value==='template'&&returnScreen==='prepare')sessionStorage.setItem(draftStorageKey(),JSON.stringify({stepsBaseline:stepsBaseline(generated.value),request:request.value,phase:phase.value,filters:filters.value,candidateQueries:candidateQueries.value,artifactMetadata:Object.fromEntries(appNames.value.map(n=>[n,artifactMetadata(n)]))}));else if(!sourceIDs.value.length)sessionStorage.removeItem(draftStorageKey())}catch{}}
function restoreDraft(){try{
 const key=draftStorageKey()
 let saved=JSON.parse(sessionStorage.getItem(key)||'null')
 if(!saved&&sourceChanges.length){
  const previousKey=key.replace(/:changes:([\d,]+)$/,':$1')
  const previous=sessionStorage.getItem(previousKey)
  saved=JSON.parse(previous||'null')
  if(saved?.request?.source_type!=='changes'||JSON.stringify(saved.request.source_change_ids)!==JSON.stringify(sourceChanges))return false
  sessionStorage.setItem(key,previous)
  sessionStorage.removeItem(previousKey)
 }
 if(!saved?.request?.environment||!environments.value.some(e=>e.name===saved.request.environment))return false;restoredStepsBaseline=saved.stepsBaseline||'';request.value=saved.request;phase.value=Math.min(2,Math.max(1,saved.phase||1));filters.value={...filters.value,...saved.filters};candidateQueries.value=saved.candidateQueries||{};candidates.value=Object.fromEntries(Object.entries(saved.artifactMetadata||{}).map(([n,a])=>[n,a?[a]:[]]));screen.value='prepare';return true}catch{return false}}
function syncArtifactSources(){if(!generated.value&&selectedTemplate.value?.mode!=='fixed')return;const current=request.value.artifact_sources||{},next={};for(const name of appNames.value){const supportsBuild=scopeChanges.value.some(c=>c.service===name&&c.kind==='code')&&!scopeChanges.value.some(c=>c.service===name&&c.kind==='artifact');next[name]=binding.value?.locked&&!request.value.preparation_run_id||!supportsBuild?'existing':current[name]||environmentDefaults.value.applications?.[name]?.artifact_source||environmentDefaults.value.artifact_source||(workflowHasCode.value?'build':'existing')}if(JSON.stringify(current)!==JSON.stringify(next)){request.value.artifact_sources=next;if(binding.value?.locked&&!request.value.preparation_run_id)request.value.code_preparation_id=''}}
async function loadEnvironmentDefaults(apply=false){
 const env=request.value.environment,seq=++defaultsSeq
 if(!env)return
 defaultsLoading.value=true
 try{
  const policy=await api('api/environments/'+encodeURIComponent(env)+'/delivery-policy')
  if(seq!==defaultsSeq||env!==request.value.environment)return
  const bound=environmentWorkflow(policy,request.value.scene)
  environmentDefaults.value={...policy.defaults,bound_template_id:bound}
  if(apply){
   request.value.code_preparation_id='';request.value.code_confirmed=false;request.value.order_confirmed=false;request.value.preparation_run_id=0;request.value.preparation_client_id='';workflowReady.value=false
   const defaults=environmentDefaults.value
   request.value.strategy_kind=bound?'custom':defaults.strategy_kind||'standard'
   request.value.template_id=bound||(defaults.strategy_kind==='custom'?defaults.template_id:0)
   request.value.nodes=[];request.value.artifact_sources={};request.value.artifacts={}
   if(selectedTemplate.value?.mode==='fixed'){
    if(sourceIDs.value.length){delete request.value.skipped_nodes;request.value.strategy_kind='standard';request.value.template_id=0;toast('环境默认模板为固定服务，与本次工作项范围不兼容；已保留范围，请选择适配的编排','warning')}
    else request.value.source_type='fixed'
   }else if(request.value.source_type==='fixed')request.value.source_type='work_items'
  }
  syncArtifactSources()
 }catch(e){if(seq===defaultsSeq){environmentDefaults.value={};toast('默认流程读取失败：'+e.message,'error')}}finally{if(seq===defaultsSeq)defaultsLoading.value=false}
}
function changeArtifactSource(name,value){if(!canChangePreparation())return;request.value.preparation_run_id=0;request.value.preparation_client_id='';workflowReady.value=false;request.value.artifact_sources={...request.value.artifact_sources,[name]:value};delete request.value.artifacts[name];request.value.code_preparation_id='';request.value.code_confirmed=false;codeConfirmed.value=false;preview.value=null}
async function configureApproval(){await task(()=>approvalSettings.value.editEnvironment(request.value.environment))}
const resourceAlias=ref('')
async function reloadApprovalPolicy(){
 preview.value=null
 try{
  environments.value=await api('api/environments')
  await refreshDraft(false,true,true)
 }catch(e){toast('环境配置已保存，重新读取交付草稿失败：'+e.message,'error')}
}
const fieldIssue=ref(''),preflightAttempted=ref(false)
const generated=ref(null),availableChanges=ref([]),showSourcePicker=ref(false),resourceService=ref('');let draftSeq=0
const isStandard=computed(()=>request.value.strategy_kind==='standard')
const sourceIDs=computed(()=>request.value.source_type==='version'?[request.value.version_id].filter(Boolean):request.value.source_type==='changes'?request.value.source_change_ids||request.value.selected_change_ids||[]:request.value.work_item_ids||[])
const workItems=ref([]), workScope=ref(null), scopeLoading=ref(false), scopeError=ref('');let scopeSeq=0
const templateOriginal=ref('')
const template=ref({}), preview=ref(null), previewInput=ref(''), candidates=ref({}), binding=ref(null), codeConfirmed=ref(false)
const candidateQueries=ref({}), candidatePages=ref({}), candidateTotals=ref({}), candidateLoading=ref({})
const candidateRequests={}
const preparationSummary=ref(null)
const selected=ref(null), children=ref({}), control=ref({state:'idle'}), nodeIndex=ref(0), detailTab=ref('progress')
const nacosExecutions=ref([]), redisExecutions=ref([]), recoveryDraft=ref(null), rollbackReasons=ref({})
const stopReason=ref('')
const manualRecovery=ref(null),recoveryComment=ref(''),recoveryArtifactConfirmed=ref(false)
const recoveryDisabledReason=computed(()=>manualRecoveryBlocker({busy:busy.value,comment:recoveryComment.value,confirmArtifact:recoveryArtifactConfirmed.value}))
const activeStep=computed(()=>scheduledStep(selected.value))
const failedDeployment=computed(()=>{const step=selected.value?.plan?.execution_mode==='dependencies'?currentNode.value:activeStep.value;return step?.kind==='deploy'&&!step.manual_recovery&&(step.status==='failed'||children.value[step.release_id]?.status==='failed')?step:null})
const canRecoverDeployment=computed(()=>receiptDecision(selected.value)?.decision!=='uncertain'&&canManage(selected.value)&&!control.value.message?.startsWith('操作人终止')&&failedDeployment.value===currentNode.value&&['failed','interrupted'].includes(children.value[currentNode.value?.release_id]?.status))
function runState(run){if(run?.plan?.execution_mode==='dependencies'||run?.status==='failed')return run.status;if(run?.status==='success'&&run.steps?.some(step=>step.manual_recovery))return 'manual_completion';const step=scheduledStep(run);return run?.status==='running'&&step?.kind==='deploy'&&(step.status==='failed'||run===selected.value&&children.value[step.release_id]?.status==='failed')?'paused':run?.status}
function recoveryRequest(step){return {node_id:step.node_id,service:step.service,release_id:step.release_id,revision:selected.value.revision,digest:selected.value.digest}}
async function retryDeployment(){await task(async()=>{const original=recoveryRequest(currentNode.value),runID=selected.value.id;const summary=await api('api/delivery/runs/'+runID+'/retry-preview?'+new URLSearchParams({node_id:original.node_id,service:original.service,release_id:original.release_id}));if(!await confirmDelivery('应用：'+summary.service+'；原制品：'+summary.version+' / #'+summary.artifact_id+'。\n重试目标：'+summary.targets.join('、')+'；跳过已成功目标 '+summary.skipped+' 个。\n会创建新的子发布单，保留原尝试和日志；其他步骤不重跑。','重试发布',{confirmButtonText:'确认重试发布'}))return;await post('api/delivery/runs/'+runID+'/retry-deployment',{...original,revision:summary.revision,digest:summary.digest,confirm:true});await refreshDetail();toast('已启动当前应用重试；其他步骤进度保留','success')})}
function openManualRecovery(){manualRecovery.value={...recoveryRequest(currentNode.value),run_id:selected.value.id};recoveryComment.value='';recoveryArtifactConfirmed.value=false}
function closeManualRecovery(){if(!busy.value)manualRecovery.value=null}
async function submitManualRecovery(){if(recoveryDisabledReason.value)return toast(recoveryDisabledReason.value,'warning');await task(async()=>{const input=manualRecovery.value;await post('api/delivery/runs/'+input.run_id+'/resolve-deployment',{...input,confirm:true,confirm_artifact:true,comment:recoveryComment.value.trim()});manualRecovery.value=null;await refreshDetail();toast('已记录人工处理结果；后续步骤已解锁，请核对后继续执行','success')})}
const logRelease=ref(0), logs=ref({items:[],total:0,page:1}), logBusy=ref(false), pollError=ref(''), now=ref(Date.now())
let listSeq=0, candidateSeq=0, detailSeq=0, mounted=false, polling=false, timer, filterTimer
const sourceWorkItemIDs=[...new Set(String(route.query.work_items||route.query.work_item||'').split(',').map(Number).filter(v=>Number.isSafeInteger(v)&&v>0))]
const workItemSelection=sourceWorkItemIDs.length&&route.query.selected_changes?String(route.query.selected_changes).split(',').map(Number):null
let returnScreen='list', sourceVersion=Number(route.query.version)||0, sourceWorkItem=sourceWorkItemIDs[0]||0, sourceChanges=String(route.query.changes||'').split(',').map(Number).filter(v=>v>0), listScroll=0
let logOrigin
function closeLogs(){logRelease.value=0;focusControl(logOrigin)}
function keyboard(event){if(event.key==='Escape'&&logRelease.value){closeLogs();event.preventDefault()}}
const clone=v=>JSON.parse(JSON.stringify(v))
const post=(path,body={})=>api(path,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(body)})
const states={completed_with_exceptions:'已完成（含人工处置）',manual_done:'人工完成',skipped:'已跳过',pending_target:'待配置',blocked:'代码准备待处理',waiting_manual:'待手动发布',interrupted:'已中断待核对',needs_review:'待核对',timed_out:'超时待核对',manual_completion:'已完成（含人工确认）',paused:'暂停待处理',manually_confirmed:'人工确认完成',uncertain:'结果待核对',pending_approval:'待审核',approved:'待执行',running:'执行中',success:'成功',failed:'失败',rejected:'已驳回',canceled:'已取消',pending:'待执行',waiting:'发布中',waiting_next_batch:'等待下一批',queued:'排队中',reviewing:'等待会签',executing:'执行中 / 中断待核对',rolled_back:'已回退','rollback-failed':'回退失败'}
const kinds={extension:'插件节点',verify:'独立验证',script:'交付脚本',code:'代码变更',artifact:'制品发布',approval:'人工审核',deploy:'应用发布',manual:'人工确认',mysql:'SQL / 数据同步',nacos:'Nacos 配置',redis:'Redis 命令',elasticsearch:'ES Mapping',xxl_job:'定时任务','data-sync':'不可执行的数据同步旧节点'}
const selectedTemplate=computed(()=>isStandard.value?generated.value?.template||{name:'标准交付',mode:'version',nodes:[]}:templates.value.find(t=>t.id===request.value.template_id))
const version=computed(()=>versions.value.find(v=>v.id===request.value.version_id))
const scopeChanges=computed(()=>generated.value?.scope?.changes||(request.value.source_type==='work_items'?workScope.value?.changes||[]:request.value.source_type==='changes'?changes.value.filter(c=>(request.value.selected_change_ids||[]).includes(c.id)):version.value?.changes||[]))
const showSeparateSteps=ref(false)
watch([()=>preparationRecord.value?.id,()=>preparationRecord.value?.status,()=>workflowRun.value?.status],([id,status,workflow],previous)=>{
 if(id!==previous?.[0])showSeparateSteps.value=false
 if(status==='blocked'||workflow==='blocked')showSeparateSteps.value=true
})
function publishableScope(rows){return rows?.some(c=>c.kind==='code') && (rows.every(c=>c.status==='ready') || rows.length===1&&rows[0].status==='draft'&&rows[0].owner===me.value.username&&!rows[0].work_items?.length)}
const originalChangePublishable=computed(()=>{const run=preparationRecord.value,env=run?.plan?.environment;return run?.owner===me.value.username && env && (run.status!=='success'||canContinuePreparation.value) && !env.protected && ['development','test'].includes(env.purpose) && publishableScope(run.plan.scope?.changes) && ['approved','running','blocked','pending_approval','waiting_confirmation','success'].includes(run.status)})
const selectedChangePublishable=computed(()=>workflowHasPreparation.value&&!preparationProtected.value&&publishableScope(scopeChanges.value)&&scopeChanges.value.some(c=>c.kind==='code'&&request.value.artifact_sources?.[c.service]!=='existing'))
const appNames=computed(()=>selectedTemplate.value?.mode==='fixed' ? selectedTemplate.value.services||[] : [...new Set(scopeChanges.value.filter(c=>['code','artifact'].includes(c.kind)).map(c=>c.service).filter(Boolean))])
const resourceGroups=computed(()=>resourceContentGroups(scopeChanges.value))
const contentSummary=computed(()=>[...(appNames.value.length?[appNames.value.length+' 个应用发布']:[]),...resourceGroups.value.map(group=>group.label+' '+group.changes.length+' 项')].join(' · ')||'暂无交付内容')
const resourceContent=ref(null),deliveryContentRoot=ref(null)
async function locateNodeContent(node){
 const targets=nodeContentTargets(node,scopeChanges.value,appNames.value)
 if(targets.applications.length){
  expandedApplications.value=[...new Set([...expandedApplications.value,...targets.applications])]
  await nextTick()
  const target=[...(deliveryContentRoot.value?.querySelectorAll('[data-artifact-app]')||[])].find(element=>element.dataset.artifactApp===targets.applications[0])
  target?.scrollIntoView({block:'nearest',behavior:'instant'});focusControl(target?.querySelector('input,button'),{preventScroll:true})
 }else if(targets.changeIds.length)await resourceContent.value?.reveal(targets.changeIds)
}
const expandedApplications=ref([])
watch(()=>appNames.value.join('\n'),()=>{
 const names=appNames.value
 expandedApplications.value=expandedApplications.value.filter(name=>names.includes(name))
 if(!expandedApplications.value.length&&names.length)expandedApplications.value=[names[0]]
},{immediate:true})
watch(fieldIssue,field=>{
 if(field.startsWith('artifact:')){const name=field.slice('artifact:'.length);if(!expandedApplications.value.includes(name))expandedApplications.value.push(name)}
})
const manualDrafts=ref({})
function manualDraft(order){return manualDrafts.value[order.id]||(manualDrafts.value[order.id]={})}
const observations=ref([]),verificationComment=ref(''),scriptReconcileComment=ref('')
async function reconcileScript(outcome){await task(async()=>{if(!scriptReconcileComment.value.trim())return toast('请填写实际核对依据','warning');if(!await confirmDelivery('只记录实际核对结果，不会重放脚本。确认已检查远程执行结果？'))return;await post('api/delivery/runs/'+selected.value.id+'/reconcile-script',{node_id:currentNode.value.node_id,digest:selected.value.digest,comment:scriptReconcileComment.value,outcome,confirm:true});scriptReconcileComment.value='';await refreshDetail()})}
const verificationNode=computed(()=>selected.value?.plan?.nodes?.find(n=>n.id===currentNode.value?.node_id))
const currentJobPlan=computed(()=>selected.value?.plan?.xxl_job_plans?.find(plan=>plan.node_id===currentNode.value?.node_id))
const executorVerification=computed(()=>selected.value?.plan?.xxl_job_plans?.find(plan=>plan.verification_node===currentNode.value?.node_id))
const verifyExecutorNotes=ref('')
watch(()=>currentNode.value?.node_id,()=>{verifyExecutorNotes.value=''})
const canVerify=computed(()=>verificationNode.value?.kind==='verify'&&verificationNode.value.verification?.mode==='manual'&&(selected.value?.plan?.execution_mode==='dependencies'?['pending','reviewing'].includes(currentNode.value?.status)&&!waitingOn.value.length:currentNode.value?.node_id===activeStep.value?.node_id)&&['approved','running'].includes(selected.value?.status)&&verificationNode.value.approvers?.includes(me.value.username)&&!currentNode.value.reviews?.some(r=>r.actor===me.value.username))
async function verifyResult(passed){await task(async()=>{if(!verificationComment.value.trim())return toast('请填写验证记录或证据链接','warning');await post('api/delivery/runs/'+selected.value.id+'/verify',{node_id:currentNode.value.node_id,digest:selected.value.digest,comment:verificationComment.value,passed});verificationComment.value='';await refreshDetail()})}
const receiptPending=computed(()=>needsReceipt(selected.value))
const currentNode=computed(()=>selected.value?.steps?.[nodeIndex.value])
const disposition=ref(null)
const waitingOn=computed(()=>waitingSteps(selected.value?.steps||[],verificationNode.value))
const currentStatus = computed(() => statusOf(currentNode.value))
const waitingFollowers = computed(() => {
  const run = selected.value, step = currentNode.value
  if (!step || run?.plan?.execution_mode !== 'dependencies' || ['success','manual_done'].includes(step.status)) return []
  const followers = new Set((run.plan.nodes || []).filter(node => node.depends_on?.includes(step.node_id)).map(node => node.id))
  return run.steps.filter(other => followers.has(other.node_id) && ['pending','pending_target'].includes(other.status))
})
const canDisposeCurrent=computed(()=>selected.value?.plan?.execution_mode==='dependencies' && canManage(selected.value) && ['approved','running'].includes(selected.value.status) && canDispose(verificationNode.value,selected.value.plan.nodes) && ['pending','pending_target'].includes(currentNode.value?.status) && !currentNode.value.started_at && !currentNode.value.release_id && !selected.value.steps.some(s=>s.status==='uncertain'||s.status==='executing'&&!(['mysql','redis','nacos','elasticsearch','xxl_job'].includes(s.kind)&&s.lease_until*1000>now.value)))
async function askDisposition(node,action,scope=false){
  const plan=scope?request.value:selected.value.plan, step=scope?null:currentNode.value
  if(scope && Object.hasOwn(plan.skipped_nodes||{},node.id)){
    const remaining={...plan.skipped_nodes};delete remaining[node.id];plan.skipped_nodes=remaining;return
  }
  let nodes=plan.nodes
  const draft=scope?JSON.stringify(plan):''
  if(scope){try{const preview=await post('api/delivery/draft-plan',JSON.parse(draft));if(draft!==JSON.stringify(request.value))return toast('范围或顺序已变化，请重新核对','warning');nodes=preview.schedule_nodes||preview.nodes}catch(error){return toast(error.message,'error')}}
  const environment=scope?environments.value.find(e=>e.name===plan.environment):plan.environment
  const artifact=scope?null:plan.services?.find(s=>s.service===step?.service)?.artifact
  disposition.value={scope,action,id:node.id,name:node.name,environment:environment?.display_name||environment?.name,required:scope?environment?.protected!==false:selectedReasonRequired.value,
    target:[step?.service||node.service,artifact&&('制品 #'+artifact.id+' · '+artifact.version),node.change_ids?.length&&('变更 '+node.change_ids.map(v=>'#'+v).join('、'))].filter(Boolean).join(' · ')||node.name,
    affected:dependentNodes(nodes,node.id).map(n=>n.name),runID:selected.value?.id,revision:selected.value?.revision,digest:selected.value?.digest,service:step?.service||'',draft:scope?JSON.stringify(request.value):''}
}
async function saveDisposition(comment){
 const d=disposition.value;if(!d||busy.value)return
 if(d.scope){if(d.draft!==JSON.stringify(request.value)){disposition.value=null;return toast('草稿已变化，请重新核对','warning')};request.value.skipped_nodes={...request.value.skipped_nodes,[d.id]:comment};disposition.value=null;return}
 await task(async()=>{try{await post('api/delivery/runs/'+d.runID+'/node-disposition',{node_id:d.id,service:d.service,action:d.action,comment,revision:d.revision,digest:d.digest,confirm:true})}finally{disposition.value=null;await refreshDetail()}})
}
const currentArtifact=computed(()=>selected.value?.plan?.services?.find(app=>app.service===currentNode.value?.service)?.artifact)
const autoRunning=computed(()=>['running','pausing'].includes(control.value.state))
const canManage=item=>!!item&&(me.value.username==='local'||me.value.role==='admin'||me.value.username===item.owner)
const reviewSummary=computed(()=>reviewProgress(selected.value))
const reviewNode=computed(()=>selected.value?.plan?.nodes?.find(n=>n.id===activeStep.value?.node_id&&n.kind==='approval'))
const canReview=computed(()=>selected.value?.status==='pending_approval'&&selected.value.owner!==me.value.username&&(reviewNode.value?(reviewNode.value.approvers||[]).includes(me.value.username)&&!(activeStep.value.reviews||[]).some(r=>r.actor===me.value.username):String(selected.value.plan.environment.approvers||'').split(',').map(v=>v.trim()).includes(me.value.username)))
const mappingMatches=computed(()=>binding.value&&appNames.value.every(name=>binding.value.bindings?.some(b=>b.service===name&&b.artifact_id===request.value.artifacts[name])))
const approvalRequired=computed(()=>preview.value?.requires_approval)
const canPublishPreview=computed(()=>!!preview.value&&!preview.value.environment?.protected&&['development','test'].includes(preview.value.environment?.purpose)&&!preview.value.template?.workbench)
const previewFresh=computed(()=>!scopeLoading.value&&!scopeError.value&&preview.value?.preflight_token&&previewInput.value===publicationInput(request.value)&&preview.value.execution_digest&&!preview.value.blockers?.length)
const executionCounts=computed(()=>{
 const counts=new Map();for(const step of selected.value?.steps||[]){ const label=stepLabel(step);counts.set(label,(counts.get(label)||0)+1)}
 return Array.from(counts,([label,count])=>label+' '+count).join(' · ')
})
const executionRows=computed(()=>selected.value?.steps||[])
const templateOptions=computed(()=>templates.value.filter(t=>!(sourceVersion||sourceWorkItem)||t.mode==='version'||t.id===request.value.template_id).map(t=>({value:t.id,label:t.name+' · '+(t.mode==='version'?'动态交付范围':'固定服务')})))
const readyVersions=computed(()=>versions.value.filter(v=>['ready','completed'].includes(v.status)).map(v=>({value:v.id,label:v.version+' · '+v.title})))
const manualPending=computed(()=>Object.values(manualDrafts.value).some(d=>d.comment&&!d.recorded))
const manualBusy=ref(false)
const unsaved=computed(()=>screen.value==='template'?JSON.stringify(template.value)!==templateOriginal.value:screen.value==='prepare'&&(sourceIDs.value.length>0||(!!request.value.reason?.trim()||Object.values(request.value.artifacts||{}).some(Boolean)||(request.value.template_id&&JSON.stringify(request.value.nodes)!==JSON.stringify(selectedTemplate.value?.nodes||[])))))
function reportDraftState(){if(window.parent!==window)window.parent.postMessage({type:'workspace.dirty',dirty:unsaved.value||manualPending.value||noticeState.value.dirty||contentEditorState.value.dirty,busy:contentEditorState.value.busy||busy.value||manualBusy.value||confirming.value||!!manualRecovery.value||noticeState.value.busy},location.origin)}
watch([unsaved,manualPending,manualBusy,busy,confirming,manualRecovery,noticeState,contentEditorState],reportDraftState,{immediate:true,flush:'sync'})
const leaving=ref(false)
async function canLeavePage(){
 if(contentEditorState.value.busy||contentEditorState.value.dirty||busy.value||manualBusy.value||confirming.value||manualRecovery.value||noticeState.value.busy||leaving.value||await releaseNotice.value?.canLeave()===false)return false
 if(!unsaved.value&&!manualPending.value)return true
 leaving.value=true
 try{await confirmDialog.confirm('当前草稿尚未保存或提交，返回将放弃本次修改。已保存的模板和执行单不受影响。','放弃未保存的修改？',{confirmButtonText:'放弃修改',cancelButtonText:'继续编辑'});return true}catch{return false}finally{leaving.value=false}
}
onBeforeRouteLeave(canLeavePage)
onBeforeRouteUpdate((to,from)=>{if(to.query.area!==from.query.area&&!to.query.run&&!to.query.preparation)return canLeavePage()})
watch(()=>route.query.area,value=>{area.value=value==='templates'?'templates':'runs';if(mounted&&!route.query.run&&!route.query.preparation){screen.value='list';selected.value=null;logRelease.value=0;++detailSeq}})
function beforeUnload(event){if(contentEditorState.value.dirty||contentEditorState.value.busy||busy.value||manualBusy.value||unsaved.value||manualPending.value){event.preventDefault();event.returnValue=''}}
const formatTime=formatUnixTime
function openAPITestReport(ref){const hash='#/test-execution?'+new URLSearchParams({service:ref.service,run:ref.run_id});if(window.parent!==window)window.parent.postMessage({type:'workspace.open',plugin:'api-center',hash},location.origin);else window.open('/api/plugins/api-center/ui'+hash,'_blank','noopener')}
function stepLabel(step){
 const status=statusOf(step)
 if(status==='pending'&&selected.value?.status==='pending_approval')return step===activeStep.value&&step.kind==='approval'?'待审核':'未开始'
 return states[status]||status
}
function statusOf(step){if(step?.manual_recovery)return 'manually_confirmed';return step?.release_id?children.value[step.release_id]?.status||step.status:step?.status}
function duration(step){if(!step?.started_at)return '';return Math.max(0,Math.floor(((step.ended_at||now.value/1000)-step.started_at)))+' 秒'}
function changeState(c){
 if(!(request.value.selected_change_ids||[]).includes(c.id))return '本次排除'
 if(c.status!=='ready')return '待补齐'
 if(preview.value?.sql_plans?.some(p=>p.applied?.some(a=>a.change_id===c.id))||preview.value?.nacos_plans?.some(p=>p.configs?.some(a=>a.change_id===c.id&&a.skip)))return '目标已执行 · 校验通过'
 return '已就绪 · 执行证据待预检'
}
function artifactOptions(name){const all=[...(candidates.value[name]||[])];for(const b of binding.value?.bindings||[]) if(b.service===name&&!all.some(a=>a.artifact_id===b.artifact_id))all.push(b);return all.map(a=>({value:a.artifact_id,disabled:!!a.build_incompatibility,label:(a.artifact_kind?({jar:'JAR','oci-image':'镜像','docker-image-archive':'镜像离线包','static-archive':'静态包'}[a.artifact_kind]||a.artifact_kind)+' · ':'')+'#'+a.artifact_id+' · '+a.version+' · '+(a.build_variant||'未记录环境方案')+' · '+(a.branch||'手动登记 / 无分支')+(a.build_incompatibility?' · 不兼容：'+a.build_incompatibility:a.build_id?' · 构建 #'+a.build_id:'')}))}
function artifactMetadata(name){return [...(candidates.value[name]||[]),...(binding.value?.bindings||[])].find(a=>a.artifact_id===request.value.artifacts[name])}
async function task(fn){if(busy.value)return;busy.value=true;try{await fn()}catch(e){toast(e.message,'error')}finally{busy.value=false}}
async function loadList(quiet=false){
  const sequence=++listSeq;if(!quiet)reading.value=true
  const q=new URLSearchParams()
  for(const [key,value] of Object.entries(filters.value)){if(value!==''&&value!=null)q.set(key,['start','end'].includes(key)?String(Math.floor(new Date(value).getTime()/1000)):String(value))}
  try{const result=await api('api/delivery/runs/page?'+q);if(sequence===listSeq){page.value=result;pollError.value=''}}catch(e){if(sequence===listSeq){pollError.value='状态暂未更新：'+e.message;if(!quiet)toast(e.message,'error')}}finally{if(sequence===listSeq)reading.value=false}
}
async function load(){
  const result=await Promise.all([api('api/delivery/templates'),api('api/services'),api('api/release-versions?limit=500'),api('api/environments'),api('api/changes?status=ready&limit=500'),api('api/delivery/runs/owners'),api('/api/users').catch(()=>{if(!route.query.run&&!route.query.preparation)toast('审批人目录暂不可用，请稍后刷新','warning');return []})])
  ;[templates.value,services.value,versions.value,environments.value,changes.value,owners.value]=result
  reviewUsers.value=(result[6]||[]).filter(u=>u.enabled&&u.username!=='local').map(u=>({value:u.username,label:(u.display_name||u.username)+'（'+u.username+'）'}))
  if(sourceVersion&&!versions.value.some(v=>v.id===sourceVersion))versions.value.push(await api('api/release-versions/'+sourceVersion))
  workItems.value=await api('api/work-items?limit=500')
  for(const id of sourceWorkItemIDs)if(!workItems.value.some(w=>w.id===id))workItems.value.push(await api('api/work-items/'+id))
  await loadList()
}
async function loadCandidates(){
  const sequence=++candidateSeq, id=request.value.version_id
  try{
    const map=request.value.source_type==='version'&&id?await api('api/release-versions/'+id+'/artifacts?'+new URLSearchParams({environment:request.value.environment||''})):null
    const apps=[...appNames.value], kept=Object.fromEntries(appNames.value.map(n=>[n,artifactMetadata(n)])), entries=await Promise.all(apps.map(async name=>[name,await api('api/delivery/artifacts?'+new URLSearchParams({service:name,environment:request.value.environment||''}))]))
    if(sequence!==candidateSeq)return
    binding.value=map;candidates.value=Object.fromEntries(entries.map(([name,p])=>[name,kept[name]&&!(p.items||[]).some(a=>a.artifact_id===kept[name].artifact_id)?[kept[name],...(p.items||[])]:p.items||[]]));codeConfirmed.value=false
    candidateTotals.value=Object.fromEntries(entries.map(([name,p])=>[name,p.total||0]));candidatePages.value=Object.fromEntries(entries.map(([name])=>[name,1]));candidateQueries.value=Object.fromEntries(apps.map(n=>[n,candidateQueries.value[n]||'']))
    if(map?.bindings?.length)request.value.artifacts=Object.fromEntries(map.bindings.filter(b=>apps.includes(b.service)).map(b=>[b.service,b.artifact_id]))
  }catch(e){if(sequence===candidateSeq)toast(e.message,'error')}
}
async function searchArtifacts(name,page=1){
  const generation=candidateSeq, sequence=(candidateRequests[name]||0)+1;candidateRequests[name]=sequence;candidateLoading.value[name]=true
  try{
    const p=await api('api/delivery/artifacts?'+new URLSearchParams({service:name,environment:request.value.environment||'',q:candidateQueries.value[name]||'',page}))
    if(generation!==candidateSeq||sequence!==candidateRequests[name])return
    const current=artifactMetadata(name);candidates.value[name]=p.items||[]
    if(current&&!candidates.value[name].some(a=>a.artifact_id===current.artifact_id))candidates.value[name].unshift(current)
    candidatePages.value[name]=p.page;candidateTotals.value[name]=p.total
  }catch(e){toast(e.message,'error')}finally{if(sequence===candidateRequests[name])candidateLoading.value[name]=false}
}
function initialDeliveryEnvironment(){
 const target=route.query.environment
 if(target)return environments.value.some(e=>e.name===target)?target:''
 return sourceWorkItemIDs.length?'':globalEnvironment?.value||''
}
function startDelivery(){
 if(busy.value)return
 workflowRun.value=null
 listScroll=window.scrollY
 if(!request.value.nodes.length&&!sourceIDs.value.length){
  request.value={execution_mode:'dependencies',strategy_kind:'standard',template_id:0,version_id:sourceVersion||0,source_type:sourceWorkItem?'work_items':sourceVersion?'version':sourceChanges.length?'changes':'work_items',work_item_ids:[...sourceWorkItemIDs],source_change_ids:sourceChanges.length?sourceChanges:null,selected_change_ids:workItemSelection||(sourceChanges.length?sourceChanges:null),code_confirmed:false,order_confirmed:false,environment:initialDeliveryEnvironment(),reason:'',artifacts:{},nodes:[]}
 }
 screen.value='prepare';phase.value=1;logRelease.value=0
 return loadEnvironmentDefaults(!generated.value).then(async()=>{if(request.value.environment)await refreshDraft(!availableChanges.value.length)})
}
async function startSourceDelivery(type){
 if(busy.value||!canChangePreparation())return
 await startDelivery()
 if(selectedTemplate.value?.mode==='fixed')return toast('当前环境使用固定应用编排，请在交付准备中核对应用范围','info')
 if(request.value.source_type!==type)await changeSource(type)
 if(request.value.source_type===type)showSourcePicker.value=true
}
async function refreshDraft(resetScope=false,preserveSteps=false,reloadWorkflow=false){
 if(!request.value.environment)return
 if(!selectedTemplate.value&&!reloadWorkflow){
  if(!request.value.template_id)return
  reloadWorkflow=true
 }
 if(!reloadWorkflow&&!sourceIDs.value.length&&request.value.source_type!=='fixed')return
 const sequence=++draftSeq;scopeLoading.value=true;scopeError.value=''
 try{
  if(reloadWorkflow){
   preview.value=null
   const env=request.value.environment
   const [policy,choices]=await Promise.all([api('api/environments/'+encodeURIComponent(env)+'/delivery-policy'),api('api/delivery/templates')])
   if(sequence!==draftSeq||env!==request.value.environment)return
   const bound=environmentWorkflow(policy,request.value.scene)
   const next=rebindDeliveryDraft(request.value,bound,preparationLocked.value)
   templates.value=choices
   environmentDefaults.value={...policy.defaults,bound_template_id:bound}
   if(next!==request.value){
    if(!choices.some(template=>template.id===bound))throw Error(`当前无法读取环境绑定的流程 #${bound}，请核对环境配置。`)
    request.value=next;generated.value=null;phase.value=1
    toast(`已按环境当前绑定的流程 #${bound} 更新草稿，请核对步骤。`,'info')
   }
   if(!selectedTemplate.value){
    if(request.value.template_id)throw Error(`原流程 #${request.value.template_id} 已不可用，请核对目标环境的流程绑定。`)
    return
   }
   if(!sourceIDs.value.length&&request.value.source_type!=='fixed')return
  }
  const input=clone(request.value);input.nodes=null
  const keepWorkSelection=workItemSelection&&input.source_type==='work_items'&&input.work_item_ids?.join(',')===sourceWorkItemIDs.join(',')&&input.selected_change_ids!=null
  if(resetScope&&input.source_type!=='changes'&&!keepWorkSelection)input.selected_change_ids=null
  const result=await post('api/delivery/draft-plan',input)
  if(sequence!==draftSeq)return
  if(resetScope&&keepWorkSelection||!resetScope&&!availableChanges.value.length){const all=await post('api/delivery/draft-plan',{...input,selected_change_ids:null});if(sequence!==draftSeq)return;availableChanges.value=all.scope?.changes||[]}
  else if(resetScope){availableChanges.value=result.scope?.changes||[];if(input.source_type!=='changes')request.value.selected_change_ids=availableChanges.value.map(c=>c.id)}
  const previousGenerated=generated.value
  if(resetScope || previousGenerated && (previousGenerated.scope?.digest!==result.scope?.digest || previousGenerated.policy_digest!==result.policy_digest))delete request.value.skipped_nodes
  generated.value=result;workScope.value=result.scope
  environmentDefaults.value={...environmentDefaults.value,...(result.defaults||{})}
  const restoringSteps=!resetScope&&restoredStepsBaseline&&restoredStepsBaseline===stepsBaseline(result)
  restoredStepsBaseline=''
  const compatibleEdit=preserveSteps&&previousGenerated?.policy_digest===result.policy_digest&&previousGenerated?.steps_digest&&previousGenerated.steps_digest===result.steps_digest
  const priorSteps=restoringSteps||compatibleEdit?request.value.nodes:null
  const old=new Map(request.value.nodes.map(n=>[n.id,n])), newIDs=new Set(result.nodes.map(n=>n.id))
  const compatible=request.value.nodes.filter(n=>newIDs.has(n.id)).map(n=>({...clone(result.nodes.find(v=>v.id===n.id)),name:n.name,instructions:n.kind==='manual'&&n.change_ids?.length?result.nodes.find(v=>v.id===n.id).instructions:n.instructions,depends_on:n.depends_on}))
  const added=result.nodes.filter(n=>!old.has(n.id)),reviews=result.nodes.filter(n=>n.kind==='approval')
  request.value.nodes=[...reviews,...compatible.filter(n=>n.kind!=='approval'),...added.filter(n=>n.kind!=='approval')]
  if(!previousGenerated || resetScope || previousGenerated.scope?.digest!==result.scope?.digest || previousGenerated.policy_digest!==result.policy_digest)request.value.nodes=clone(result.nodes)
  if(priorSteps)request.value.nodes=priorSteps
  if(request.value.skipped_nodes) request.value.skipped_nodes=Object.fromEntries(Object.entries(request.value.skipped_nodes).filter(([id])=>request.value.nodes.some(n=>n.id===id)))
  request.value.artifacts=Object.fromEntries(Object.entries(request.value.artifacts||{}).filter(([name])=>result.scope?.changes.some(c=>['code','artifact'].includes(c.kind)&&c.service===name)||result.template.services?.includes(name)))
  await loadCandidates()
  syncArtifactSources()
  return !!restoringSteps
 }catch(e){
  if(sequence!==draftSeq)return
  if(!reloadWorkflow&&e.message.includes('请按绑定流程重新生成交付'))return await refreshDraft(resetScope,preserveSteps,true)
  if(reloadWorkflow){generated.value=null;phase.value=1}
  scopeError.value=e.message;toast(e.message,'error')
 }finally{if(sequence===draftSeq)scopeLoading.value=false}
}
async function chooseTemplate(id){
 if(!canChangePreparation())return
 const item=templates.value.find(t=>t.id===id)
 if(!item)return
 if(request.value.nodes.length&&!await confirmDelivery('将使用此模板的步骤替换当前步骤，范围、环境和兼容制品保留。确认切换？'))return
 request.value.code_preparation_id='';request.value.code_confirmed=false;request.value.preparation_run_id=0;request.value.preparation_client_id='';workflowReady.value=false;delete request.value.skipped_nodes;request.value.strategy_kind='custom';request.value.template_id=id;request.value.nodes=[];generated.value=null
 if(item.mode==='fixed'){request.value.source_type='fixed';request.value.version_id=0;request.value.work_item_ids=[];request.value.selected_change_ids=null;request.value.source_change_ids=null}
 else if(request.value.source_type==='fixed')request.value.source_type='work_items'
 binding.value=null;await refreshDraft(availableChanges.value.length===0)
}
async function switchStrategy(value){
 if(environmentDefaults.value.bound_template_id)return toast('当前环境已绑定交付流程，请通过环境设置调整','warning')
 if(!canChangePreparation())return
 if(value==='standard'){if(request.value.nodes.length&&!await confirmDelivery('改用系统标准步骤，保留当前范围、环境和制品？'))return;delete request.value.skipped_nodes;request.value.strategy_kind='standard';request.value.template_id=0;request.value.nodes=[];if(request.value.source_type==='fixed')request.value.source_type='work_items';refreshDraft(false)}
 else {request.value.strategy_kind='custom';generated.value=null}
}
async function newDraft(){if(busy.value||!canChangePreparation()||!await confirmDelivery('清空当前未提交的交付草稿？'))return;++draftSeq;++candidateSeq;scopeLoading.value=false;scopeError.value='';request.value={execution_mode:'dependencies',strategy_kind:'standard',template_id:0,version_id:0,source_type:'work_items',work_item_ids:[],selected_change_ids:null,environment:initialDeliveryEnvironment(),reason:'',artifacts:{},nodes:[]};generated.value=null;availableChanges.value=[];preview.value=null;phase.value=1;loadEnvironmentDefaults(true)}
async function confirmSource(ids){
 if(!canChangePreparation())return
 if(sourceIDs.value.length&&!await confirmDelivery('来源改变后需要重新核对代码覆盖、步骤和预检；仍兼容的制品将保留。继续？'))return
 request.value.code_confirmed=false;request.value.code_preparation_id='';request.value.order_confirmed=false
 if(request.value.source_type==='version'){request.value.version_id=ids[0];if(!versions.value.some(v=>v.id===ids[0]))versions.value.push(await api('api/release-versions/'+ids[0]))}
 else if(request.value.source_type==='changes'){request.value.source_change_ids=ids;request.value.selected_change_ids=ids}
 else {request.value.work_item_ids=ids}
 await refreshDraft(true)
}
const reviewingSQL=ref(false)
const canIncludeSQL=computed(()=>request.value.source_type==='work_items' && !request.value.preparation_run_id &&
 !request.value.code_preparation_id && !preparationLocked.value && !workflowRun.value?.id && !scopeLoading.value && !busy.value)
async function includeSQL(ids,work){
 if(!ids.length||!canIncludeSQL.value||!request.value.work_item_ids?.some(id=>Number(id)===work)){
  return toast('变更已定稿，但交付范围已切换或冻结，请核对原工作项。','warning')
 }
 const original=scopeChanges.value
 const next=addToSelection(request.value.selected_change_ids,original,ids)
 availableChanges.value=[]
 request.value.selected_change_ids=next
 request.value.order_confirmed=false
 phase.value=2
 await refreshDraft(false,true)
 if(!scopeError.value && next.every(id=>scopeChanges.value.some(c=>c.id===id))){
  toast('已加入变更 '+ids.map(id=>'#'+id).join('、')+'，请核对更新后的顺序与目标。','success')
 }else toast('变更已定稿，请重新核对交付范围。','warning')
}
async function toggleChange(id,checked){
 if(!canChangePreparation())return
 request.value.selected_change_ids=checked?[...new Set([...(request.value.selected_change_ids||[]),id])]:request.value.selected_change_ids.filter(v=>v!==id)
 request.value.preparation_run_id=0;request.value.preparation_client_id='';workflowReady.value=false;request.value.code_confirmed=false;request.value.code_preparation_id='';request.value.order_confirmed=false
 await refreshDraft(false)
}
function saveCurrentAsTemplate(){
 const inherited=new Set((generated.value?.policy_snapshot?.stages||[]).map(n=>n.id))
 returnScreen='prepare';template.value={name:'',mode:selectedTemplate.value?.mode||'version',services:clone(selectedTemplate.value?.services||[]),nodes:clone(request.value.nodes.filter(n=>!inherited.has(n.id)))};templateOriginal.value=JSON.stringify(template.value);screen.value='template'
}
function editTemplate(item){
  returnScreen=screen.value;template.value=item?clone(item):{name:'',mode:'version',services:[],preparation:[],nodes:[{id:'node-'+randomUUID().slice(0,20),kind:'deploy',name:'发布应用',service:''}]};template.value.preparation=template.value.preparation||[];templateOriginal.value=JSON.stringify(template.value);screen.value='template'
}
function addPreparation(kind){template.value.preparation.push(kind==='manual'?{id:'scope-'+randomUUID().slice(0,16),kind:'manual',name:'确认交付范围',instructions:'确认本次所选交付内容齐全且准确',assignee_source:'delivery_initiator',approval_mode:'all',approvers:[]}:{id:'code-'+randomUUID().slice(0,16),kind, name:kind==='code-verify'?'核验合入并构建':'合并代码并构建',application_scope:'delivery',policies:{}})}
async function saveTemplate(){await task(async()=>{
  if(template.value.mode==='fixed'&&template.value.preparation?.length)return toast('固定服务暂不支持范围准备阶段；请保留动态范围或先移除准备节点','warning')
  const suspicious=[...(template.value.preparation||[]),...(template.value.nodes||[])].filter(nodeTypeWarning)
  if(suspicious.length&&!await confirmDelivery(suspicious.map(n=>n.name+'：实际为'+nodeKindLabel(n)).join('\n')+'\n这些节点不会执行审批。是否仍按实际类型保存？'))return
  const saved=await api('api/delivery/templates'+(template.value.id?'/'+template.value.id:''),{method:template.value.id?'PUT':'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(template.value)})
  templates.value=await api('api/delivery/templates');screen.value=returnScreen
  // Saving a reusable copy must not replace or clear the current draft.
  toast('编排已保存','success')
})}
async function loadWorkScope(){await refreshDraft(true)}
async function changeSource(value){if(!canChangePreparation())return;if(sourceIDs.value.length&&!await confirmDelivery('切换来源需重新核对范围，兼容制品仍保留。继续？'))return;delete request.value.skipped_nodes;request.value.preparation_run_id=0;request.value.preparation_client_id='';workflowReady.value=false;request.value.source_type=value;request.value.version_id=0;request.value.work_item_ids=[];request.value.selected_change_ids=null;request.value.source_change_ids=null;request.value.code_confirmed=false;request.value.code_preparation_id='';request.value.order_confirmed=false;generated.value=null;availableChanges.value=[];workScope.value=null;request.value.nodes=[];binding.value=null}
watch(()=>JSON.stringify(request.value.artifacts),()=>{request.value.code_confirmed=false})
async function pinArtifacts(){await task(async()=>{
  if(existingApps.value.length&&!codeConfirmed.value)return toast('请先人工确认已有制品覆盖本版本代码变更','warning')
  binding.value=await api('api/release-versions/'+request.value.version_id+'/artifacts',{method:'PUT',headers:{'Content-Type':'application/json'},body:JSON.stringify({environment:request.value.environment,bindings:appNames.value.map(service=>({service,artifact_id:request.value.artifacts[service],code_confirmed:true}))})})
  preview.value=null;toast('版本制品已关联；首次提交后锁定，后续环境复用','success')
})}
async function usePreparedCode(value){request.value.code_preparation_id=value.id;const artifacts={...request.value.artifacts,...value.artifacts};await loadCandidates();request.value.artifacts=artifacts;preview.value=null;toast('本次构建制品已关联；可继续核对已有制品并预检','success')}
function invalidatePreparedCode(){request.value.code_preparation_id='';for(const name of buildApps.value)delete request.value.artifacts[name];preview.value=null}
async function locateBlocker(message){
 const destination=blockerDestination(message,scopeChanges.value)
 if(me.value.role==='admin'&&destination.section){await approvalSettings.value.editEnvironment(request.value.environment,destination.section);return}
 if(me.value.role==='admin'&&destination.service){resourceAlias.value=destination.alias;resourceService.value=destination.service;return}
 const id=message.match(/#(\d+)/)?.[1],words=new Set(message.match(/[A-Za-z0-9_.-]+/g)||[]),app=appNames.value.find(n=>words.has(n))
 const resourceChange=scopeChanges.value.find(change=>String(change.id)===id&&!['code','artifact'].includes(change.kind))
 if(resourceChange){phase.value=2;await nextTick();await resourceContent.value?.reveal([resourceChange.id]);return}
 let selector
 if(id&&availableChanges.value.some(c=>String(c.id)===id)){phase.value=1;selector='[data-change-id="'+id+'"]'}
 else if(app){phase.value=2;selector='[data-artifact-app="'+app+'"]'}
 else if(message.includes('顺序')||message.includes('制品')||message.includes('代码')){phase.value=2;selector='.step-section'}
 else if(message.includes('原因')){phase.value=1;selector='[data-field="reason"]'}
 else return
 fieldIssue.value=id?'change:'+id:app?'artifact:'+app:'field'
 await nextTick();const target=document.querySelector(selector);target?.scrollIntoView({block:'nearest',behavior:'instant'});const control=target?.querySelector('input,button');focusControl(control)
}
async function resolve(){await task(async()=>{
  if(scopeLoading.value||scopeError.value){phase.value=1;return toast(scopeError.value||'正在更新交付草稿，请稍候','warning')}
  if(request.value.max_active_nodes!=null && !(Number.isSafeInteger(request.value.max_active_nodes)&&request.value.max_active_nodes>=1))return toast('节点并发上限请填写正整数，或留空使用原调度规则','warning')
  if(workflowReady.value&&preparedContinuation.value?.preparation){await continuationScope.value?.refresh();if(completedScopeState.value.error||completedScopeState.value.loading||completedScopeState.value.review?.changed||!completedScopeState.value.review)return toast('当前交付范围需要重新核对，请查看本页范围差异后重新准备','warning')}
  if(workflowHasPreparation.value&&!workflowReady.value)return toast('请先在本页完成范围确认与代码准备','warning')
  if(request.value.nodes.some(n=>n.kind==='approval'&&!n.approvers?.length))return toast('目标环境未配置审核人员，请通过环境审核设置配置后再预检','warning')
  if(request.value.source_type==='version'&&appNames.value.length&&!mappingMatches.value) return toast('请先核对并关联版本制品','warning')
  const input=JSON.stringify(request.value), result=await post('api/delivery/preview',JSON.parse(input))
  if(input!==JSON.stringify(request.value))return
  preview.value=result;previewInput.value=publicationInput(request.value);now.value=Date.now();phase.value=3;preflightAttempted.value=true;if(result.blockers?.length){toast('预检发现 '+result.blockers.length+' 项阻塞，请在预检结果中核对','error');if(!result.checklist?.length&&result.blockers.length===1)await locateBlocker(result.blockers[0])}
})}
const pendingSubmissions=new Set()
async function submit(publish=false){await task(async()=>{
  if(reviewingSQL.value)return
  if(!previewFresh.value)return toast('请重新预检后提交','warning')
  const submittedDraftKey=draftStorageKey(), input=JSON.stringify(request.value)
  const checkPending=plan=>pendingSubmissions.has(plan.execution_digest)
  const warnPending=()=>toast('提交结果待核对，请在发布记录中查看原执行单，勿重复提交','warning')
  if(checkPending(preview.value))return warnPending()
  const previous=preview.value
  const valid=()=>previewFresh.value && !reviewingSQL.value && input===JSON.stringify(request.value) && preview.value===previous && (!publish || canPublishPreview.value)
  const current=await recheckPublication(previous,{
    refresh:()=>post('api/delivery/preview',JSON.parse(input)),
    valid,
    blocked:plan=>{preview.value=plan;toast(plan?.blockers?.[0]||'发布预检未通过','warning')},
    confirm:(message,plan)=>{
      if(publish && (plan.environment?.protected || !['development','test'].includes(plan.environment?.purpose) || plan.template?.workbench)){
        preview.value=plan
        toast('目标环境或审批策略已变化，请按最新预检创建执行单','warning')
        return false
      }
      return confirmDelivery(message,publish?'确认差异并按完整清单发布':'确认差异并创建执行单')
    }
  })
  if(!current || !valid())return
  if(checkPending(current))return warnPending()
  preview.value=current
  pendingSubmissions.add(current.execution_digest)
  const result=await post(publish?'api/delivery/publications':'api/delivery/runs',{...JSON.parse(input),preflight_token:current.preflight_token})
  pendingSubmissions.delete(current.execution_digest)
  try{sessionStorage.removeItem(submittedDraftKey)}catch{}
  request.value={execution_mode:'dependencies',strategy_kind:'standard',template_id:0,version_id:0,source_type:'work_items',selected_change_ids:null,environment:'',reason:'',artifacts:{},nodes:[]};generated.value=null;availableChanges.value=[];preview.value=null
  await loadList();await openDetail(result);await nextTick()
  try{sessionStorage.removeItem(submittedDraftKey)}catch{}
  toast(publish?'已按本次清单提交发布，可在当前执行单查看进度':'执行单已冻结，等待审批或启动','success')
})}
let detailRequest=0
function inspectedStep(run){
 if(run?.status==='pending_approval'&&scheduledStep(run)?.kind==='approval')return run.steps.indexOf(scheduledStep(run))
 return focusStep(run?.steps||[],statusOf,run?.next_step_index)
}
async function refreshDetail(){
  const requestNumber=++detailRequest
  const id=selected.value?.id, sequence=detailSeq
  if(!id)return
  const [run,ctrl,nacos,redis,observed]=await Promise.all([api('api/delivery/runs/'+id),api('api/delivery/runs/'+id+'/control'),api('api/nacos-executions?run_id='+id),api('api/redis-executions?run_id='+id),api('api/delivery/runs/'+id+'/observations')])
  const prep=run.plan?.preparation_run_id?await api('api/delivery/preparations/runs/'+run.plan.preparation_run_id):null
  const entries=await Promise.all([...new Set((run.steps||[]).flatMap(s=>[s.release_id,...(s.previous_release_ids||[])]).filter(Boolean))].map(async id=>[id,await api('api/releases/'+id)]))
  if(sequence!==detailSeq||selected.value?.id!==id||screen.value!=='detail'||requestNumber!==detailRequest)return
  const follow=nodeIndex.value===inspectedStep(selected.value)
  if(activeStep.value?.node_id!==scheduledStep(run)?.node_id)reviewComment.value=''
  selected.value=run;observations.value=observed;preparationSummary.value=prep;control.value=ctrl;nacosExecutions.value=nacos;redisExecutions.value=redis;children.value=Object.fromEntries(entries);pollError.value=''
  if(follow)nodeIndex.value=inspectedStep(run)
}
async function openDetail(run,focusPreparation=false){
  if(!run.record&&!run.plan&&!run.preparation)run=await api('api/delivery/runs/'+run.id)
  if((run.preparation||run.plan?.preparation_request)&&!run.record?.execution_id){await restorePreparation(run.id);return}
  if(screen.value==='list')listScroll=window.scrollY
  const sequence=++detailSeq
  selected.value={id:run.record?.execution_id||run.id};screen.value='detail';nodeIndex.value=0;detailTab.value='progress';logRelease.value=0;recoveryDraft.value=null
  try{
    await refreshDetail()
    if(sequence!==detailSeq)return
    nodeIndex.value=inspectedStep(selected.value)
    _view7.value=focusPreparation?['panel']:[]
    if(focusPreparation)detailTab.value='snapshot'
    await router.replace({path:'/orchestration',query:{run:String(run.record?.id||run.id),stage:focusPreparation?'preparation':undefined}})
  }catch(e){toast(e.message,'error');screen.value='list';selected.value=null}
}
async function back(){
  if(!await canLeavePage())return
  if(screen.value==='template'){screen.value=returnScreen;return}
  if(screen.value==='prepare')try{sessionStorage.removeItem(draftStorageKey())}catch{}
  ++detailSeq;logRelease.value=0;screen.value='list';selected.value=null
  router.replace({path:'/orchestration',query:sourceWorkItem?sourceWorkItemIDs.length>1?{work_items:sourceWorkItemIDs.join(',')}:{work_item:String(sourceWorkItem)}:sourceVersion?{version:String(sourceVersion)}:{}})
  requestAnimationFrame(()=>window.scrollTo(0,listScroll));loadList()
}
async function action(op){await task(async()=>{
  const run=selected.value, next=activeStep.value, manual=next?.kind==='manual', graph=run.plan.execution_mode==='dependencies'
  const body={digest:run.digest,node_id:op==='advance'?(graph?next?.node_id:manual?next.node_id:undefined):reviewNode.value?.id,comment:reviewComment.value,confirm_manual:manual}
  if(op==='advance'&&run.plan.xxl_job_plans?.some(plan=>plan.verification_node===next?.node_id)){
    if(!executorVerification.value||!verifyExecutorNotes.value.trim())return toast('请打开验证执行器节点，填写实际运行版本或实例及 Handler 核对结果','warning')
    body.comment=verifyExecutorNotes.value
  }
  if(graph&&op==='advance'){body.revision=run.revision;body.service=next?.service||''}
  if(op==='advance'&&!await confirmDelivery(manual?'确认已完成「'+next.name+'」的操作？':next?'执行或核对「'+next.name+'」？':'核对本单剩余步骤及完成状态？'))return
  await post('api/delivery/runs/'+run.id+'/'+op,body)
  await refreshDetail();reviewComment.value=''
})}
async function coordinate(op){await task(async()=>{
  if(!await confirmDelivery(op==='start'?'启动自动推进？按已确认的步骤与依赖推进，人工节点由指定人员处理。已配置的监控达标后会自动继续批次，无有效指标则暂停。审批通过不会自动启动。':'暂停后续节点？当前已启动的操作不会被强制终止。',op==='start'?'启动自动推进':'暂停后续步骤',{confirmButtonText:op==='start'?'确认启动':'确认暂停'}))return
  await post('api/delivery/runs/'+selected.value.id+'/'+op,{digest:selected.value.digest,confirm:true});await refreshDetail()
})}
async function recoverJobReceipt(){await task(async()=>{
  const run=selected.value
  const node=currentNode.value
  await post(`api/delivery/runs/${run.id}/xxl-job-receipt`,{node_id:node.node_id,digest:run.digest,revision:run.revision})
  await refreshDetail()
  toast('已恢复原执行回执','success')
})}
async function continueBatch(id){await task(async()=>{if(!await confirmDelivery('核对当前批次后继续下一批？'))return;await post('api/releases/'+id+'/continue');await refreshDetail()})}
async function cancelBatch(id){await task(async()=>{if(!await confirmDelivery('取消尚未发布的批次？已完成主机不回滚，当前交付将停止。'))return;await post('api/releases/'+id+'/cancel');await refreshDetail()})}
async function showLogs(id,logPage=1){
  const runID=selected.value?.id;if(!runID||logBusy.value)return
  if(!logRelease.value)logOrigin=document.activeElement
  logRelease.value=id;logBusy.value=true
  try{const result=await api('api/delivery/runs/'+runID+'/logs?release_id='+id+'&page='+logPage);if(selected.value?.id===runID&&logRelease.value===id)logs.value=result}catch(e){toast(e.message,'error')}finally{logBusy.value=false}
}
async function restoreNacos(changeID){await task(async()=>{recoveryDraft.value=await post('api/delivery/runs/'+selected.value.id+'/nacos-restore-draft',{change_id:changeID});detailTab.value='recovery';toast('恢复草稿已创建；需核对、就绪并重新审核，不会立即执行','success')})}
const selectedReasonRequired=computed(()=>{const frozen=selected.value?.plan?.environment;return frozen?.protected!==false||environments.value.find(e=>e.name===frozen.name)?.protected!==false})
async function stopDelivery(){await task(async()=>{
  if(selectedReasonRequired.value&&!stopReason.value.trim())return toast('请填写终止原因','warning')
  if(!await confirmDelivery('仅终止后续编排并标记失败，不撤销 SQL / Redis，不代表中断的写操作没有生效。你已核对当前资源状态？'))return
  await post('api/delivery/runs/'+selected.value.id+'/stop',{digest:selected.value.digest,confirm:true,reason:stopReason.value.trim()})
  await refreshDetail()
})}
async function recoveryTemplate(run,nodes,apps,artifacts,reason){
  const saved=await post('api/delivery/templates',{name:'恢复 #'+run.id+' · '+Date.now().toString(36),mode:'fixed',services:apps,nodes})
  templates.value.push(saved);request.value={execution_mode:'dependencies',strategy_kind:'custom',template_id:saved.id,version_id:0,environment:run.plan.environment.name,reason,artifacts,nodes}
  screen.value='prepare';phase.value=2;preview.value=null;logRelease.value=0;binding.value=null;await loadCandidates()
}
async function rollback(step){await task(async()=>{
  const reason=rollbackReasons.value[step.release_id]?.trim()||'';if(selectedReasonRequired.value&&!reason)return toast('请填写恢复原因','warning')
  const run=selected.value
  const candidate=await api('api/delivery/runs/'+run.id+'/rollback-candidate?release_id='+step.release_id)
  if(!await confirmDelivery('生成 '+step.service+' 回退到 '+candidate.version+' 的交付草稿？只保存编排，不立即执行；须重新预检和审核。'))return
  await recoveryTemplate(run,[{id:randomUUID().slice(0,20),kind:'deploy',name:'回退 '+step.service,service:step.service}],[step.service],{[step.service]:candidate.artifact_id},'回退交付 #'+run.id+' / 子发布 '+releaseOrderLabel(children.value[step.release_id]||{id:step.release_id})+(reason?'：'+reason:''))
  toast('回退草稿已生成；请核对当前目标后预检提交','success')
})}
async function remainingDraft(){await task(async()=>{
  const run=selected.value
  const {nodes,apps,artifacts}=recoveryScope(run,()=>randomUUID().slice(0,20))
  if(!await confirmDelivery('保存剩余范围的接续草稿？仅保留可接续节点和审批要求，需重新预检、审批。'))return
  await recoveryTemplate(run,nodes,apps,artifacts,'接续执行单 #'+run.id+' / 版本 '+(run.plan.version?.version||'固定服务')+'（仅剩余范围，需重新预检）')
})}
watch(()=>preparationIdentity(request.value),()=>{workflowReady.value=false},{flush:'sync'})
async function changePreparationEnvironment(value){if(!value||value===request.value.environment)return;request.value.environment=value;delete request.value.skipped_nodes;request.value.code_preparation_id='';request.value.code_confirmed=false;request.value.order_confirmed=false;preview.value=null;await loadEnvironmentDefaults(true);await refreshDraft(!availableChanges.value.length)}
watch(()=>[appNames.value.join(','),binding.value?.locked],syncArtifactSources)
watch([request,phase,candidateQueries],persistDraft,{deep:true})
watch(()=>JSON.stringify(request.value.nodes),()=>{request.value.order_confirmed=false})
watch(()=>publicationInput(request.value),()=>{preview.value=null;fieldIssue.value=''},{flush:'sync'})
watch(()=>request.value.artifacts,()=>{codeConfirmed.value=false},{deep:true,flush:'sync'})
watch(filters,()=>{if(!mounted)return;viewMemory?.write(filters.value,viewDefaults);clearTimeout(filterTimer);filterTimer=setTimeout(loadList,250)},{deep:true})
watch(()=>route.query.preparation,id=>{if(mounted&&id&&Number(id)!==preparationRecord.value?.id&&!busy.value)restorePreparation(Number(id)).catch(e=>toast(e.message,'error'))})
watch(()=>[route.query.run,route.query.stage],([id,stage])=>{
  if(!mounted||!id||busy.value)return
  if(screen.value==='preparation-detail'&&Number(id)===preparationRecord.value?.id)return
  if(screen.value==='detail'&&Number(id)===(selected.value?.record?.id||selected.value?.id)){
    detailTab.value=stage==='preparation'?'snapshot':'progress'
    _view7.value=stage==='preparation'?['panel']:[]
    return
  }
  openDetail({id:Number(id)},stage==='preparation').catch(e=>toast(e.message,'error'))
})
function resetPage(){filters.value.page=1}
let lastListPoll=0,lastDetailPoll=0
async function tick(){
  now.value=Date.now()
  if(mounted&&!busy.value&&!reading.value&&!document.hidden&&screen.value==='list'&&area.value==='runs'&&now.value-lastListPoll>5000){lastListPoll=now.value;await loadList(true);return}
  if(mounted&&!busy.value&&!polling&&!document.hidden&&screen.value==='preparation-detail'&&preparationRecord.value?.status==='success'&&now.value-lastDetailPoll>5000){
    const id=preparationRecord.value.id
    lastDetailPoll=now.value;polling=true
    try{
      const latest=await api('api/delivery/preparations/runs/'+id)
      if(screen.value==='preparation-detail'&&preparationRecord.value?.id===id&&!busy.value){
        pollError.value=''
        if(latest.record?.execution_id)await openDetail(latest,true)
        else preparationRecord.value=latest
      }
    }catch(e){pollError.value=e.message}finally{polling=false}
    return
  }
  if(!mounted||polling||busy.value||document.hidden||screen.value!=='detail'||!selected.value?.plan)return
  if(now.value-lastDetailPoll<5000)return
  lastDetailPoll=now.value
  polling=true
  try{await refreshDetail();if(logRelease.value)await showLogs(logRelease.value,logs.value.page)}catch(e){pollError.value='状态暂未更新：'+e.message}finally{polling=false}
}
onMounted(async()=>{
  window.addEventListener('keydown',keyboard)
  window.addEventListener('beforeunload',beforeUnload)
  try{me.value=await api('/api/me');viewMemory=browserView('deploy:executions',me.value.username);filters.value=viewMemory.read(viewDefaults);await load();if(route.query.area==='templates')area.value='templates';if(route.query.preparation){await restorePreparation(Number(route.query.preparation));mounted=true}else if(route.query.run){mounted=true;await openDetail({id:Number(route.query.run)},route.query.stage==='preparation')}else if(!route.query.area&&restoreDraft()){
   await loadEnvironmentDefaults(false)
   const restoredOrder=await refreshDraft(false)
   mounted=true
   if(restoredOrder===true)toast('已恢复本窗口的交付草稿和步骤顺序，请重新预检','success')
   else if(restoredOrder===false)toast('已恢复交付范围；步骤已按当前变更和环境策略重新生成，请核对顺序','info')
  }else{mounted=true;if(route.query.start==='1'||sourceVersion||sourceWorkItem||sourceChanges.length)startDelivery()}}catch(e){mounted=true;toast(e.message,'error')}
  timer=setInterval(tick,2000)
})
onBeforeUnmount(()=>{if(window.parent!==window)window.parent.postMessage({type:'workspace.dirty',dirty:false,busy:false},location.origin);mounted=false;++draftSeq;++detailSeq;++candidateSeq;++listSeq;clearInterval(timer);clearTimeout(filterTimer);window.removeEventListener('keydown',keyboard);window.removeEventListener('beforeunload',beforeUnload)})

import OptionPicker from '../../shared/components/OptionPicker.vue'

import {confirmAction,confirmDialog} from '../../shared/shadcnFeedback.js'

import {ref as _viewRef} from 'vue'
const _view1=_viewRef([])
const _view2=_viewRef([])
const _view3=_viewRef([])
const _view4=_viewRef([])
const _view5=_viewRef([])
const _view6=_viewRef([])
const _view7=_viewRef([])
const _view8=_viewRef([])
const _view9=_viewRef([])
const _view10=_viewRef([])
const _view11=_viewRef([])
const _view12=_viewRef([])
const _view13=_viewRef([])

import {focusControl} from '../../shared/focusControl.js'


import {Accordion,AccordionContent,AccordionItem,AccordionTrigger,Badge,Button,Card,CardAction,CardContent,CardFooter,CardHeader,CardTitle,Checkbox,Dialog,DialogContent,DialogDescription,DialogFooter,DialogHeader,DialogTitle,Empty,EmptyContent,EmptyDescription,EmptyHeader,Field,FieldLabel,Input,Sheet,SheetContent,SheetDescription,SheetFooter,SheetHeader,SheetTitle,SidebarMenu,SidebarMenuButton,SidebarMenuItem,Spinner,Stepper,StepperIndicator,StepperItem,StepperSeparator,StepperTitle,StepperTrigger,Table,TableBody,TableCell,TableHead,TableHeader,TableRow,Tabs,TabsContent,TabsList,TabsTrigger,Textarea,Tooltip,TooltipContent,TooltipTrigger} from '../../shared/shadcn-ui.js'
</script>

<template><DeliveryDispositionDialog v-if="disposition" :decision="disposition" :busy="busy" @cancel="disposition=null" @confirm="saveDisposition"/><ChangeDeploymentPanel v-if="route.query.change_deployment" :task-id="String(route.query.change_deployment)"/><section v-else :class="{'list-page-surface':screen==='list','release-records':screen==='list'&&area==='runs'}" class="delivery-page "><template v-if="screen==='preparation-detail'&&preparationRecord"><PageHeader :title="'准备单 #'+preparationRecord.id+' · '+preparationRecord.plan.template.name"><template #actions><Button variant="ghost" @click="back">返回列表</Button></template></PageHeader><DeliveryFlowStatus :run="preparationRecord" :error="pollError"/><p class="my-4 text-sm text-muted-foreground">原准备单冻结记录 · {{preparationRecord.plan.environment.display_name||preparationRecord.plan.environment.name}} · {{preparationRecord.plan.scope?.changes?.length||0}} 项变更。当前新增或修改的内容在差异中单独展示。</p><ChangeDeploymentPanel v-if="originalChangePublishable" :changes="preparationRecord.plan.scope.changes" :request="frozenPreparationInput" :preparation-id="preparationRecord.id"/><Button v-if="originalChangePublishable" variant="ghost" @click="showSeparateSteps=!showSeparateSteps">{{showSeparateSteps?'收起分步操作':'查看分步操作'}}</Button><WorkflowPreparation v-show="!originalChangePublishable||showSeparateSteps" :key="preparationRecord.id" :request="frozenPreparationInput" :me="me" record-only @restart="restartPreparation" @updated="updatePreparationRecord" @ready="preparedContinuation=$event"/><PreparationScopeNotice ref="continuationScope" v-if="preparedContinuation?.preparation" :preparation="preparedContinuation.preparation" in-place @restart="restartPreparation" :load="path=>api('api/'+path)" :can-manage="canManage(preparationRecord)" :busy="busy" @state="completedScopeState=$event"/><Button v-if="canContinuePreparation" :disabled="busy||!readyToContinue" @click="continuePreparedDelivery">继续发布预检与审批</Button><Accordion type="multiple" class="mt-4"><AccordionItem value="frozen"><AccordionTrigger>原交付内容快照 · {{preparationRecord.plan.scope?.changes?.length||0}} 项</AccordionTrigger><AccordionContent><DeliveryReviewContent :plan="preparationRecord.plan"/></AccordionContent></AccordionItem></Accordion></template><DeliverySourcePicker :environments="environments" :me="me" :show="showSourcePicker" :kind="request.source_type" :ids="sourceIDs" @close="showSourcePicker=false" @confirm="confirmSource"/><ApplicationResourcesEditor :show="!!resourceService" :initial-service="resourceService" :initial-environment="request.environment" :initial-alias="resourceAlias" :services="services" @close="resourceService='';resourceAlias='';refreshDraft(false,true)"/><PageHeader v-if="!['bindings','preparation-detail'].includes(screen)" :compact="screen==='prepare'" :title="screen==='list'?(area==='templates'?'编排模板':'发布记录'):screen==='template'?'编辑编排':screen==='prepare'?'交付准备':screen==='detail'?'发布记录 #'+(selected?.record?.id||selected?.id||''):'环境流程绑定'" help="一次交付多个应用与变更。审批和开始执行分离；人工节点、批次观察和失败均会暂停，不自动重跑 SQL / Redis。"><template v-if="screen==='detail'&&selected?.plan" #context><Badge variant="secondary" :data-tone="receiptPending||runState(selected)==='paused'?'orange':selected.status==='success'?'green':selected.status==='failed'?'red':'blue'">{{receiptPending?deliveryStateLabel(selected):states[runState(selected)]||deliveryStateLabel(selected)}}</Badge></template><template v-if="screen==='detail'&&selected?.plan" #subtitle>{{ selected.plan.template.name }}</template><template #actions><template v-if="screen==='list'"><Button v-if="area==='templates'" @click="editTemplate()" variant="outline" size="default" type="button">＋ 新建编排</Button><Button v-if="area==='runs'" @click="startSourceDelivery('version')" variant="outline" size="default" type="button">发布版本</Button><Button @click="area==='runs'?startSourceDelivery('work_items'):startDelivery()" variant="default" size="default" type="button">发起交付</Button></template><Button v-else @click="back" variant="outline" size="default" type="button" :disabled="(busy)">← {{screen==='template'?'返回原步骤':'返回列表'}}</Button></template></PageHeader><section v-if="screen==='prepare'&&request.source_type==='work_items'&&generated?.scope?.work_items?.length" class="mb-4 flex flex-wrap items-center gap-3" aria-label="当前工作项变更维护"><span class="text-sm text-muted-foreground">交付内容</span><Button v-for="item in generated.scope.work_items" :key="item.id" variant="outline" size="sm" :disabled="busy||preparationLocked||workflowReady" @click="editDeliveryContent(item)">维护 #{{item.id}} 的变更</Button></section><DeliveryFlowStatus v-if="screen==='prepare'&&workflowRun" compact :run="workflowRun" :phase="phase" :error="pollError"/><WorkDeliveryEditor :focus-change-id="checklistFocus?.id" :focus-prerequisites="checklistFocus?.order" hide-next-steps v-if="contentEditorItem" :show="!!contentEditorItem" :item="contentEditorItem" :services="services" :can-manage="canManage" :work-items="generated?.scope?.work_items||[]" @close="closeContentEditor" @saved="contentSaved" @state="contentEditorState=$event"/><p v-if="sourceVersion&&screen==='list'" class="source"><a :href="'/api/plugins/research/ui#/versions?item='+sourceVersion" @click.prevent="openWorkspace('research','#/versions?item='+sourceVersion)">返回来源版本</a> · {{versions.find(v=>v.id===sourceVersion)?.version||sourceVersion}}</p><p v-if="screen==='detail'&&!selected?.plan" role="status">正在读取交付快照与执行状态…</p><template v-if="screen==='list'&&area==='runs'">
  <p v-if="pollError" role="status" class="text-sm text-destructive">{{pollError}}</p>
  <div class="run-toolbar" role="group" aria-label="执行单筛选">
    <Input v-model="filters.q" class="run-search" aria-label="搜索执行单" placeholder="搜索编排、版本或发起人" @input="resetPage"/>
    <OptionPicker v-model="filters.environment" class="run-select" :options="environments.map(e=>({value:e.name,label:e.display_name}))" aria-label="目标环境" all-label="全部环境" @change="resetPage"/>
    <OptionPicker class="run-select" v-model="filters.status" :options="[{value:'in_progress',label:'进行中'},{value:'my_reviews',label:'待我审核'},{value:'prepared',label:'准备完成 · 待接续'},...Object.entries(states).filter(([s])=>['pending_approval','waiting_confirmation','approved','running','blocked','success','failed','rejected','canceled'].includes(s)).map(([value,label])=>({value,label}))]" aria-label="发布状态" all-label="全部状态" @change="resetPage"/>
    <Button variant="outline" size="sm" type="button" :aria-expanded="showRunFilters" aria-controls="run-extra-filters" @click="showRunFilters=!showRunFilters">更多筛选<span v-if="extraRunFilterCount">（{{extraRunFilterCount}}）</span></Button>
    <div ref="runSettingsHost" class="run-settings"/>
  </div>
  <div v-show="showRunFilters" id="run-extra-filters" role="group" aria-label="更多执行单筛选" class="run-extra-filters">
    <OptionPicker v-model="filters.version_id" class="run-select" :options="versions.map(v=>({value:String(v.id),label:v.version}))" aria-label="版本" all-label="全部版本" @change="resetPage"/>
    <OptionPicker v-model="filters.owner" class="run-select" :options="owners" aria-label="发起人" all-label="全部发起人" @change="resetPage"/>
    <Button variant="outline" size="sm" type="button" @click="filters.owner=me.username;resetPage()">只看我的</Button>
    <DateRangeFilter v-model:start="filters.start" v-model:end="filters.end" label="创建时间" @change="resetPage"/>
  </div>
  <div v-if="reading" class="flex items-center gap-2" role="status"><Spinner/>正在读取</div>
  <DataTable fill compact :settings-host="runSettingsHost" :loading="reading" class="[&_[data-slot=table-container]]:rounded-lg [&_[data-slot=table-container]]:border" :rows="(((page.items)||[]).map((r,rowIndex)=>({...r,__rowKey:r.record?.id||r.id}))||[])" :columns="[{id:'c0',label:&quot;发布记录 / 编排&quot;,size:260,minSize:64,required:true,defaultHidden:false,flex:true,selection:false,pin:'left'},{id:'c1',label:&quot;环境 / 版本&quot;,size:220,minSize:64,required:false,defaultHidden:false,flex:false,selection:false,pin:false},{id:'c2',label:&quot;进度&quot;,size:150,minSize:64,required:false,defaultHidden:false,flex:false,selection:false,pin:false},{id:'c3',label:&quot;状态&quot;,size:160,minSize:120,required:false,defaultHidden:false,flex:false,selection:false,pin:false},{id:'c4',label:&quot;发起人 / 审核人&quot;,size:160,minSize:64,required:false,defaultHidden:false,flex:false,selection:false,pin:false},{id:'c5',label:&quot;创建时间&quot;,size:180,minSize:64,required:false,defaultHidden:false,flex:false,selection:false,pin:false},{id:'c6',label:&quot;操作&quot;,size:152,minSize:64,required:true,defaultHidden:false,flex:false,selection:false,pin:'right'}]" table-key="deploy-pages-OrchestrationView-0" :row-key="(record,rowIndex)=>typeof (&quot;__rowKey&quot;)==='function'?(&quot;__rowKey&quot;)(record):record[&quot;__rowKey&quot;]??rowIndex"><template #header-c0>发布记录 / 编排</template><template #cell-c0="{record,rowIndex}"><div class="min-w-0 break-words" :class="{truncate:!!(true)}"><template v-for="{record:r,rowIndex:rowIndex} in [{record,rowIndex}]"><a :href="deliveryHash(r)" class="hover:underline">#{{r.record?.id||r.id}} · {{r.name}}</a></template></div></template><template #header-c1>环境 / 版本</template><template #cell-c1="{record,rowIndex}"><div class="min-w-0 break-words" :class="{truncate:!!(true)}"><template v-for="{record:r,rowIndex:rowIndex} in [{record,rowIndex}]"><div>{{r.environment_name||r.environment}}<small>{{r.scope_summary||r.version||'固定服务'}} · {{r.applications}} 个应用</small></div></template></div></template><template #header-c2>进度</template><template #cell-c2="{record,rowIndex}"><div class="min-w-0 break-words" :class="{truncate:!!(true)}"><template v-for="{record:r,rowIndex:rowIndex} in [{record,rowIndex}]"><div>{{r.completed}} / {{r.total_steps}}<small v-if="r.current_node">{{r.current_node}}</small></div></template></div></template><template #header-c3>状态</template><template #cell-c3="{record,rowIndex}"><div class="min-w-0 break-words" :class="{truncate:!!(false)}"><template v-for="{record:r,rowIndex:rowIndex} in [{record,rowIndex}]"><div><Badge :title="r.next_action" class="max-w-full whitespace-normal break-words leading-5" variant="secondary" :data-tone="r.record?.review_receipt||r.record?.manual_evidence||r.status==='completed_with_exceptions'?'orange':r.status==='success'?'green':r.status==='failed'?'red':r.status==='running'?'blue':'gray'">{{deliveryStateLabel(r)}}</Badge><small v-if="r.next_action && (r.status!=='success' || r.record?.manual_evidence || r.preparation || r.stage?.includes('前置'))">{{r.next_action}}</small></div></template></div></template><template #header-c4>发起人 / 审核人</template><template #cell-c4="{record,rowIndex}"><div class="min-w-0 break-words" :class="{truncate:!!(true)}"><template v-for="{record:r,rowIndex:rowIndex} in [{record,rowIndex}]"><div>{{r.owner}}<small v-if="r.approver">{{r.approver}}</small></div></template></div></template><template #header-c5>创建时间</template><template #cell-c5="{record,rowIndex}"><div class="min-w-0 break-words" :class="{truncate:!!(true)}"><template v-for="{record:r,rowIndex:rowIndex} in [{record,rowIndex}]"><div class="flex flex-col tabular-nums" :title="formatTime(r.created_at)"><span>{{formatTime(r.created_at,{year:'numeric',month:'2-digit',day:'2-digit'})}}</span><small>{{formatTime(r.created_at,{hour:'2-digit',minute:'2-digit',second:'2-digit'})}}</small></div></template></div></template><template #header-c6>操作</template><template #cell-c6="{record,rowIndex}"><div class="min-w-0 break-words" :class="{truncate:!!(false)}"><template v-for="{record:r,rowIndex:rowIndex} in [{record,rowIndex}]"><div><Button @click="openDetail(r)" variant="ghost" size="sm" type="button">进入交付工作台</Button></div></template></div></template><template #empty><Empty><EmptyHeader><EmptyDescription>{{reading?'正在读取执行单…':'没有匹配的执行单。可以调整筛选或发起交付。'}}</EmptyDescription></EmptyHeader></Empty></template></DataTable><div class="table-footer"><ListPagination :page="filters.page" :total="page.total" :page-size="filters.page_size" :disabled="reading" @update:page="filters.page=$event;" @update:page-size="filters.page_size=$event;filters.page=1"/></div></template><section v-if="screen==='list'&&area==='templates'" class="template-list"><div class="actions"><Button v-if="me.role==='admin'" @click="screen='bindings'" variant="outline" size="default" type="button">环境流程绑定</Button></div><Empty v-if="!templates.length"><EmptyHeader><EmptyDescription>{{"尚无自定义编排。普通交付可直接使用标准交付，需要复用流程时再保存模板。"}}</EmptyDescription></EmptyHeader></Empty><Card v-for="t in templates" :key="t.id" class="template-card"><CardHeader><CardTitle>{{t.name}}</CardTitle><CardAction><Badge variant="secondary">{{t.mode==='version'?'动态交付范围':'固定服务'}}</Badge></CardAction></CardHeader><CardContent class="min-w-0"><p>{{t.mode==='fixed'?(t.services||[]).join('、'):'由工作项 / 版本的代码和制品变更确定应用，同一应用只发布一次'}}</p><div class="flow"><span v-for="(n,i) in [...(t.preparation||[]),...t.nodes]" :key="n.id">{{i+1}}. {{n.name}} · {{nodeKindLabel(n)}}{{nodeTypeWarning(n)?' · 类型待核对':''}}</span></div><div class="actions"><Button v-if="canManage(t)" @click="editTemplate(t)" variant="outline" size="default" type="button">编辑</Button><Button @click="screen='prepare';phase=1;request.environment=request.environment||globalEnvironment?.value||'';chooseTemplate(t.id)" variant="default" size="default" type="button">发起交付</Button></div></CardContent></Card></section><section v-if="screen==='bindings'" class="min-w-0"><EnvironmentsView title="环境流程绑定"><template #actions><Button @click="screen='list'" variant="outline" size="default" type="button" :disabled="busy">← 返回列表</Button></template></EnvironmentsView></section><form v-if="screen==='template'" @submit.prevent="saveTemplate" class="panel form"><div class="grid"><Field ><FieldLabel as="div">编排名称</FieldLabel><Input v-model="template.name" :disabled="busy"/></Field><Field ><FieldLabel as="div">交付范围</FieldLabel><OptionPicker v-model="template.mode" :disabled="busy" :options="[{value:'fixed',label:'固定服务'},{value:'version',label:'跟随工作项 / 版本范围'}]" :style="{width:'100%',maxWidth:'100%'}"/></Field></div><Field v-if="template.mode==='fixed'"><FieldLabel as="div">应用（多选）</FieldLabel><OptionPicker v-model="template.services" :disabled="busy" multiple  :options="services.map(applicationOption)" :style="{width:'100%',maxWidth:'100%'}"/></Field><p v-else>应用由工作项、版本或所选变更自动确定；仅代码 / 制品变更触发应用发布，配置或数据变更不自动重启应用。</p><section v-if="template.mode==='version'" class="step-section"><h3>范围与代码准备<HelpTip text="应用从本次工作项 / 版本范围解析；设置一次，后续交付复用。准备任务和发布执行在同一交付页衔接。"/></h3><DeliveryNodeEditor research :nodes="template.preparation||[]" :apps="services.map(s=>s.name)" :users="reviewUsers" :disabled="busy"/><div class="actions"><Button @click="addPreparation('manual')" variant="outline" size="default" type="button" :disabled="(busy)">＋ 范围确认</Button><Button @click="addPreparation('code-prepare')" variant="outline" size="default" type="button" :disabled="(busy||template.preparation?.some(n=>['code-prepare','code-verify'].includes(n.kind)))">＋ 按范围合并构建</Button><Button @click="template.preparation.push({id:'verify-'+randomUUID().slice(0,16),kind:'verify',name:'独立验证',verification:{mode:'http',url:'',expected_status:200,timeout_seconds:10}})" variant="outline" size="default" type="button" :disabled="(busy||!template.preparation?.some(n=>['code-prepare','code-verify'].includes(n.kind)))">＋ 独立验证</Button></div></section><h3>审批与发布步骤 <HelpTip text="每个应用只能安排一次。人工节点必须填写确认说明。数据同步先冻结为 SQL 变更再纳入编排。"/></h3><DeliveryNodeEditor :nodes="template.nodes" :apps="services.map(s=>s.name)" :changes="changes" :users="reviewUsers" :disabled="busy"/><div class="footer"><Button @click="back" variant="outline" size="default" type="button" :disabled="(busy)">返回，不保存</Button><Button variant="default" size="default" type="submit" :disabled="(busy)"><Spinner v-if="busy"/>保存{{returnScreen==='prepare'?'并继续交付':''}}</Button></div></form><section v-if="screen==='prepare'" class="prepare"><div class="preparation-progress"><Stepper class="flex min-w-0 flex-1 items-center gap-3" :model-value="phase" @update:model-value="(value=>phase=value)($event)"><StepperItem v-for="(label,i) in ['范围与环境','内容与步骤','预检提交']" :key="label" :disabled="busy||scopeLoading||(i>0&&(!selectedTemplate||!generated))" :step="i+1" class="relative flex flex-1 items-center gap-2"><StepperTrigger class="flex-row gap-2 p-0 text-left"><StepperIndicator class="size-7 text-xs">{{i+1}}</StepperIndicator><StepperTitle class="text-sm font-medium">{{label}}</StepperTitle></StepperTrigger><StepperSeparator v-if="i<2" class="h-px flex-1 bg-border"/></StepperItem></Stepper></div><div class="preflight-state"><span role="status" class="min-w-0 flex-1">{{busy?'处理中…':scopeLoading?'生成中…':preview?.blockers?.length?'被阻断':previewFresh?(preview.warnings?.length?'预检通过 · 有警告':'预检通过'):preflightAttempted?'预检已失效':'待预检'}}<span v-if="previewFresh"> · 提交时自动复核，仅确认变化项</span></span><Button @click="newDraft" variant="outline" size="sm" type="button" :disabled="busy">重建草稿</Button><Button v-if="preview?.blockers?.length" @click="phase=3" variant="ghost" size="sm" type="button">查看预检问题（{{preview.blockers.length}}）</Button></div><div v-show="phase===1" class="panel form"><div class="grid"><Field ><FieldLabel as="div">交付方式</FieldLabel><OptionPicker :model-value="request.strategy_kind" :disabled="busy||scopeLoading||defaultsLoading||preparationLocked" :options="[{value:'standard',label:'标准交付（无需模板）'},{value:'custom',label:'自定义编排'}]" :style="{width:'100%',maxWidth:'100%'}" @change="switchStrategy"/></Field><Field><FieldLabel>目标环境</FieldLabel><div class="environment-select"><OptionPicker :model-value="request.environment" @update:model-value="changePreparationEnvironment" :disabled="busy||scopeLoading||defaultsLoading||preparationLocked" :options="environments.map(e=>({value:e.name,label:e.display_name}))" :style="{width:'100%',maxWidth:'100%'}"/><Button v-if="me.role==='admin'" @click="configureApproval" variant="ghost" size="sm" type="button" :disabled="(busy||defaultsLoading||preparationLocked||!request.environment)">设置</Button></div></Field></div><Field v-if="!isStandard"><FieldLabel as="div">交付流程{{environmentDefaults.bound_template_id?'（环境已绑定）':''}}</FieldLabel><OptionPicker :model-value="request.template_id" :disabled="busy||scopeLoading||!!environmentDefaults.bound_template_id"  :options="templateOptions" :style="{width:'100%',maxWidth:'100%'}" @change="chooseTemplate"/></Field><div v-if="isStandard||selectedTemplate?.mode==='version'" class="grid"><Field ><FieldLabel as="div">交付来源</FieldLabel><OptionPicker :model-value="request.source_type" :disabled="busy||scopeLoading" :options="[{value:'version',label:'发布版本'},{value:'work_items',label:'需求 / Bug'},{value:'changes',label:'所选变更（无需需求或版本）'}]" :style="{width:'100%',maxWidth:'100%'}" @change="changeSource"/></Field><div class="source-selection"><span class="text-sm text-muted-foreground">已选择 {{sourceIDs.length}} {{request.source_type==='version'?'个版本':'项'}} · <template v-if="!generated&&workItemSelection&&request.source_type==='work_items'&&request.selected_change_ids?.length">待核对 {{request.selected_change_ids.length}} 条变更</template><template v-else>{{scopeChanges.length}} 条变更</template></span><Button @click="showSourcePicker=true" variant="outline" size="default" type="button" :disabled="(busy||scopeLoading)">搜索并{{sourceIDs.length?'调整':'选择'}}范围</Button></div></div><Field v-if="environments.find(e=>e.name===request.environment)?.purpose==='production'"><FieldLabel as="div">交付场景</FieldLabel><OptionPicker :model-value="request.scene||''" :disabled="busy||preparationLocked" :options="[{value:'',label:'正常交付'},{value:'hotfix',label:'Hotfix 热修复（不要求版本）'}]" :style="{width:'100%',maxWidth:'100%'}" @update:model-value="request.scene=$event;loadEnvironmentDefaults(true).then(()=>refreshDraft(false))"/></Field><ReasonDisclosure :key="request.environment" :required="environments.find(e=>e.name===request.environment)?.protected && environments.find(e=>e.name===request.environment)?.require_reason" :filled="!!request.reason"><Field data-field="reason"><FieldLabel as="div">发布原因</FieldLabel><Input v-model="request.reason" :disabled="busy" placeholder="说明本次交付目的，按环境策略必填"/></Field></ReasonDisclosure><p v-if="scopeLoading" role="status">正在生成候选步骤，不执行远程操作…</p><div v-if="scopeError" role="alert" class="error">{{scopeError}} <Button v-if="me.role==='admin'&&blockerDestination(scopeError,scopeChanges).section" variant="outline" size="sm" @click="locateBlocker(scopeError)">配置目标环境</Button></div><div v-if="availableChanges.length" class="table-scroll"><div class="scope-table console-table min-w-0 max-w-full"><div class="min-w-0 max-w-full" :style="{maxHeight:({x:880}).y?({x:880}).y+'px':undefined}"><DataTable class="[&_[data-slot=table-container]]:rounded-lg [&_[data-slot=table-container]]:border" :rows="(((availableChanges)||[]).map((c,rowIndex)=>({...c,__rowKey:c.id}))||[])" :columns="[{id:'c0',label:&quot;本次交付&quot;,size:100,minSize:64,required:true,defaultHidden:false,flex:false,selection:false,pin:'left'},{id:'c1',label:&quot;变更 / 应用&quot;,size:300,minSize:64,required:false,defaultHidden:false,flex:true,selection:false,pin:false},{id:'c2',label:&quot;类型&quot;,size:140,minSize:64,required:false,defaultHidden:false,flex:false,selection:false,pin:false},{id:'c3',label:&quot;状态&quot;,size:88,minSize:64,required:false,defaultHidden:false,flex:false,selection:false,pin:false},{id:'c4',label:&quot;资源&quot;,size:220,minSize:64,required:false,defaultHidden:false,flex:false,selection:false,pin:false}]" table-key="deploy-pages-OrchestrationView-1" :row-key="(record,rowIndex)=>typeof (&quot;__rowKey&quot;)==='function'?(&quot;__rowKey&quot;)(record):record[&quot;__rowKey&quot;]??rowIndex"><template #header-c0>本次交付</template><template #cell-c0="{record,rowIndex}"><div class="min-w-0 break-words" :class="{truncate:!!(false)}"><template v-for="{record:c,rowIndex:rowIndex} in [{record,rowIndex}]"><div><Checkbox :model-value="request.selected_change_ids?.includes(c.id)" :disabled="scopeLoading||busy||request.selected_change_ids?.length===1&&request.selected_change_ids.includes(c.id)" :aria-label="'交付变更 #'+c.id" @update:model-value="toggleChange(c.id,$event===true)"/></div></template></div></template><template #header-c1>变更 / 应用</template><template #cell-c1="{record,rowIndex}"><div class="min-w-0 break-words" :class="{truncate:!!(true)}"><template v-for="{record:c,rowIndex:rowIndex} in [{record,rowIndex}]"><div>#{{c.id}} · {{c.title}}<small>{{c.service||'无应用发布'}}</small></div></template></div></template><template #header-c2>类型</template><template #cell-c2="{record,rowIndex}"><div class="min-w-0 break-words" :class="{truncate:!!(true)}"><template v-for="{record:c,rowIndex:rowIndex} in [{record,rowIndex}]"><div>{{kinds[c.kind]||c.kind}}</div></template></div></template><template #header-c3>状态</template><template #cell-c3="{record,rowIndex}"><div class="min-w-0 break-words" :class="{truncate:!!(true)}"><template v-for="{record:c,rowIndex:rowIndex} in [{record,rowIndex}]"><div>{{changeState(c)}}</div></template></div></template><template #header-c4>资源</template><template #cell-c4="{record,rowIndex}"><div class="min-w-0 break-words" :class="{truncate:!!(true)}"><template v-for="{record:c,rowIndex:rowIndex} in [{record,rowIndex}]"><div>{{c.sql?.resource_alias||c.nacos?.resource_alias||c.redis?.resource_alias||'—'}}</div></template></div></template><template #empty><Empty><EmptyHeader><EmptyDescription>暂无数据</EmptyDescription></EmptyHeader></Empty></template></DataTable></div></div></div><span v-if="generated?.scope?.excluded_change_ids?.length" class="hint">本次明确排除 {{generated.scope.excluded_change_ids.length}} 项，提交后保留排除快照。</span><Accordion v-if="generated?.nodes.some(n=>n.kind==='manual'&&n.change_ids?.length)" class="platform-collapse" type="multiple" :model-value="(_view1||[]).map(String)" @update:model-value="_view1=$event"><AccordionItem :value="String(&quot;panel&quot;)"><AccordionTrigger>人工处理清单 · {{generated.nodes.filter(n=>n.kind==='manual'&&n.change_ids?.length).length}} 项</AccordionTrigger><AccordionContent force-mount v-show="!(!(_view1||[]).map(String).includes(String(&quot;panel&quot;)))"><p class="hint">由本次选中的自定义记录生成；提交后按流程进入交付负责人的待办，不自动执行文本。</p><article v-for="n in generated.nodes.filter(n=>n.kind==='manual'&&n.change_ids?.length)" :key="n.id"><b>{{n.name}}</b><pre class="manual-record-text">{{n.instructions}}</pre></article></AccordionContent></AccordionItem></Accordion><div class="footer"><Button @click="phase=2" variant="default" size="default" type="button" :disabled="(busy||scopeLoading||!selectedTemplate||!request.environment||(!generated&amp;&amp;request.source_type!=='fixed'))||(scopeLoading)"><Spinner v-if="scopeLoading"/>下一步：内容与步骤</Button></div></div><div v-show="phase===2" class="form preparation-phase"><header class="preparation-overview"><div><h3>本次交付</h3><span class="hint">{{contentSummary}} · {{request.nodes.length}} 个执行步骤</span></div><Badge v-if="binding?.locked" variant="secondary">版本制品已锁定</Badge></header><div class="preparation-layout"><Card class="application-preparation"><CardHeader><CardTitle>交付内容</CardTitle><CardAction><Badge v-if="appNames.length" variant="secondary" :data-tone="appNames.every(name=>request.artifacts[name])?'green':'gray'">{{appNames.filter(name=>request.artifacts[name]).length}} / {{appNames.length}} 已选择制品</Badge><HelpTip text="按类型核对本次交付内容。应用选择发布制品；配置、SQL 和 Redis 变更展开查看声明，实际环境目标与差异以预检结果为准。"/></CardAction></CardHeader><CardContent class="min-w-0"><div ref="deliveryContentRoot" class="delivery-content-body"><h4 v-if="appNames.length" class="delivery-content-heading">应用发布 · {{appNames.length}}</h4><Accordion v-if="appNames.length" class="application-artifacts" type="multiple" :model-value="(expandedApplications||[]).map(String)" @update:model-value="expandedApplications=$event;"><AccordionItem v-for="name in appNames" :value="String(name)"><AccordionTrigger><div class="application-heading"><b>{{name}}</b><span class="hint">{{scopeChanges.filter(c=>c.service===name&&['code','artifact'].includes(c.kind)).length}} 条代码 / 制品变更</span></div></AccordionTrigger><AccordionContent force-mount v-show="!(!(expandedApplications||[]).map(String).includes(String(name)))"><template #extra><Badge variant="secondary" :data-tone="request.artifacts[name]?'green':'orange'">{{request.artifacts[name]?'制品已选择':request.artifact_sources?.[name]==='build'?'等待本次构建':'待选择制品'}}</Badge></template><div class="grid artifact-source"><label>制品来源</label><OptionPicker :model-value="request.artifact_sources?.[name]||'existing'" :disabled="busy||defaultsLoading||binding?.locked||preparationLocked||workflowReady" :options="scopeChanges.some(c=>c.service===name&&c.kind==='code')&&!scopeChanges.some(c=>c.service===name&&c.kind==='artifact')?artifactSourceOptions:[artifactSourceOptions[1]]" :style="{width:'100%',maxWidth:'100%'}" @change="changeArtifactSource(name,$event)"/></div><div :data-artifact-app="name" :class="{'field-error':fieldIssue==='artifact:'+name}" class="artifact-row"><div v-if="request.artifact_sources?.[name]!=='build'"><label>发布制品</label><OptionPicker v-model="request.artifacts[name]" :disabled="busy||binding?.locked||request.artifact_sources?.[name]==='build'" :placeholder="request.artifact_sources?.[name]==='build'?'构建成功后自动关联':'选择已有制品'" :options="artifactOptions(name)"  :style="{width:'100%',maxWidth:'100%'}"/><Accordion v-if="!binding?.locked&&request.artifact_sources?.[name]!=='build'" class="platform-collapse" type="multiple" :model-value="(_view2||[]).map(String)" @update:model-value="_view2=$event"><AccordionItem :value="String(&quot;panel&quot;)"><AccordionTrigger>按版本 / 分支筛选候选（共 {{candidateTotals[name]||0}} 条）</AccordionTrigger><AccordionContent force-mount v-show="!(!(_view2||[]).map(String).includes(String(&quot;panel&quot;)))"><div class="candidate-search"><Input v-model="candidateQueries[name]" :disabled="busy" placeholder="版本或分支关键字" @keyup.enter="searchArtifacts(name)"/><Button @click="searchArtifacts(name)" variant="outline" size="default" type="button" :disabled="(busy)||(candidateLoading[name])"><Spinner v-if="candidateLoading[name]"/>筛选</Button></div><div class="actions"><Button @click="searchArtifacts(name,candidatePages[name]-1)" variant="outline" size="sm" type="button" :disabled="(busy||candidateLoading[name]||(candidatePages[name]||1)<=1)">上页候选</Button><span>{{candidatePages[name]||1}} / {{Math.max(1,Math.ceil((candidateTotals[name]||0)/50))}}</span><Button @click="searchArtifacts(name,(candidatePages[name]||1)+1)" variant="outline" size="sm" type="button" :disabled="(busy||candidateLoading[name]||(candidatePages[name]||1)*50>=candidateTotals[name])">下页候选</Button></div></AccordionContent></AccordionItem></Accordion></div><small>{{artifactMetadata(name)?.digest||(request.artifact_sources?.[name]==='build'?'等待本次构建':'尚未选择')}}<br/>{{artifactMetadata(name)?.build_id?'来源构建 #'+artifactMetadata(name)?.build_id+' / '+artifactMetadata(name)?.branch:request.artifact_sources?.[name]==='build'?'构建就绪后才可预检环境变更':'手工登记制品：需自行核对代码来源'}}</small></div></AccordionContent></AccordionItem></Accordion><Empty v-if="!appNames.length&&!scopeChanges.length"><EmptyHeader><EmptyDescription>{{"当前范围没有交付内容"}}</EmptyDescription></EmptyHeader></Empty><ChangeDeploymentPanel v-if="selectedChangePublishable" :refreshing="scopeLoading||!!scopeError" :editable="canIncludeSQL" @include="includeSQL" :changes="scopeChanges" :request="request" :preparation-id="workflowRun?.id"/><Button v-if="selectedChangePublishable" variant="ghost" @click="showSeparateSteps=!showSeparateSteps">{{showSeparateSteps?'收起分步操作':'查看分步操作'}}</Button><WorkflowPreparation v-show="!selectedChangePublishable||showSeparateSteps" v-if="workflowHasPreparation" :key="request.template_id+':'+request.environment" :request="request" :me="me" @restart="restartPreparation" @updated="rememberPreparation" @checkpoint="preparationCheckpoint" @ready="useWorkflowPreparation" @state="preparationState=$event"/><PreparationScopeNotice ref="continuationScope" v-if="workflowReady&&preparedContinuation?.preparation" :preparation="preparedContinuation.preparation" in-place :can-manage="canManage(workflowRun)" :load="path=>api('api/'+path)" @state="completedScopeState=$event" @restart="restartPreparation"/><CodePreparationPanel v-if="!workflowHasCode&&buildApps.length&&!binding?.locked&&(!workflowHasPreparation||workflowReady)" :key="request.environment" :request="request" :apps="buildApps" :defaults="environmentDefaults.applications||{}" :protected="preparationProtected" @ready="usePreparedCode" @invalidate="invalidatePreparedCode" @state="preparationState=$event"/><template v-if="request.source_type==='version'&&appNames.length&&!binding?.locked"><label v-if="existingApps.length" class="checkbox"><Checkbox v-model="codeConfirmed" :disabled="busy"/> 我已人工确认已有制品覆盖本版本所选代码，且没有夹带未选需求（系统未自动证明业务范围）</label><Button @click="pinArtifacts" variant="outline" size="default" type="button" :disabled="(busy||!canManage(version)||(existingApps.length&amp;&amp;!codeConfirmed)||appNames.some(n=>!request.artifacts[n])||(buildApps.length&amp;&amp;!request.code_preparation_id))||(busy)"><Spinner v-if="busy"/>关联版本制品</Button></template><label v-if="request.source_type!=='version'&&existingApps.length" class="checkbox"><Checkbox v-model="request.code_confirmed" :disabled="busy"/> 我已确认制品覆盖所选工作项；仅核对使用已有制品的应用，生产热修复不得夹带 dev 中其他未上线需求</label><DesignGaps v-if="!scopeLoading && !scopeError" :gaps="generated?.design_gaps"/><ResourceDeliveryContent ref="resourceContent" :changes="scopeChanges" :environment="request.environment" :preview="previewFresh?preview:null" :auto-expand="!appNames.length" class="delivery-resource-groups"/></div></CardContent></Card><aside class="preparation-sidebar"><Card class="preparation-steps step-section"><CardHeader><CardTitle>{{'执行顺序 · '+request.nodes.length}}</CardTitle></CardHeader><CardContent class="min-w-0"><div v-if="generated?.nodes.some(n=>n.kind==='approval')" class="approval-settings"><span class="hint">环境审核规则</span><HelpTip text="强制审核继承目标环境的审核人员与签署规则。管理员可在环境审核设置中调整；提交交付后按冻结规则执行。"/><Button @click="configureApproval" variant="outline" size="default" type="button" :disabled="(busy||scopeLoading||me.role!=='admin')">环境审核设置</Button></div><p v-for="message in (generated?.blockers||[]).filter(m=>m.includes('审核')||m.includes('审批'))" :key="message" role="alert" class="error">{{message}}</p><Field v-if="request.execution_mode==='dependencies'" class="mb-4 max-w-xs"><FieldLabel for="delivery-active-limit">同时执行节点上限（选填）</FieldLabel><Input id="delivery-active-limit" type="number" min="1" step="1" :disabled="busy||scopeLoading||preparationLocked" placeholder="按原调度规则" :model-value="request.max_active_nodes??''" @update:model-value="v=>{if(v==='')delete request.max_active_nodes;else request.max_active_nodes=Number(v)}"/></Field><DeliveryNodeEditor compact @locate-content="locateNodeContent" :nodes="request.nodes" :apps="appNames" :changes="scopeChanges" :users="reviewUsers" :locked="isStandard" lock-records :required-ids="generated?.nodes.filter(n=>n.kind==='approval').map(n=>n.id)||[]" :disabled="busy||scopeLoading">
  <template #scope-action="{node}"><Button v-if="request.execution_mode==='dependencies'&&canDispose(node,request.nodes)" variant="ghost" size="sm" @click="askDisposition(node,'skip',true)">{{Object.hasOwn(request.skipped_nodes||{},node.id)?'已跳过 · 撤销':'本次跳过'}}</Button><div v-for="job in (preview?.xxl_job_plans||[]).filter(plan=>plan.node_id===node.id)" :key="job.node_id" class="text-xs text-muted-foreground">{{ job.connection }} / {{ job.app_name }} · {{ job.before ? `任务 #${job.before.id}` : job.created_by_change_id ? `取变更 #${job.created_by_change_id} 的创建回执` : '新任务' }} · {{ job.after?.executorHandler }}</div></template>
</DeliveryNodeEditor></CardContent></Card><label v-if="isStandard&&new Set(request.nodes.filter(n=>n.kind!=='approval').map(n=>n.kind)).size>1" class="checkbox"><Checkbox v-model="request.order_confirmed" :disabled="busy"/> 我已核对跨类型步骤的业务依赖和顺序（系统仅推荐顺序）</label><Accordion v-if="scopeChanges.length" class="platform-collapse" type="multiple" :model-value="(_view3||[]).map(String)" @update:model-value="_view3=$event"><AccordionItem :value="String(&quot;panel&quot;)"><AccordionTrigger>关联范围 · {{scopeChanges.length}} 条变更</AccordionTrigger><AccordionContent force-mount v-show="!(!(_view3||[]).map(String).includes(String(&quot;panel&quot;)))"><ul><li v-for="c in scopeChanges" :key="c.id">#{{c.id}} {{c.title}} · {{c.service||'无应用部署'}} · {{c.reference||c.kind}}</li></ul></AccordionContent></AccordionItem></Accordion><Accordion class="platform-collapse" type="multiple" :model-value="(_view4||[]).map(String)" @update:model-value="_view4=$event"><AccordionItem :value="String(&quot;panel&quot;)"><AccordionTrigger>高级设置</AccordionTrigger><AccordionContent force-mount v-show="!(!(_view4||[]).map(String).includes(String(&quot;panel&quot;)))"><div class="actions"><Button @click="saveCurrentAsTemplate" variant="outline" size="default" type="button" :disabled="(busy||!request.nodes.length)">保存本次步骤为模板</Button><Button @click="phase=1" variant="outline" size="default" type="button" :disabled="(busy)">使用自定义编排</Button><Button v-for="name in [...new Set(scopeChanges.map(c=>c.service).filter(Boolean))]" :key="name" @click="resourceService=name" variant="outline" size="default" type="button" :disabled="(busy)">补资源 · {{name}}</Button></div></AccordionContent></AccordionItem></Accordion></aside></div><div class="footer"><Button @click="phase=1" variant="outline" size="default" type="button" :disabled="(busy)">上一步</Button><Button @click="resolve" variant="default" size="default" type="button" :disabled="(busy||scopeLoading||!selectedTemplate||(workflowHasPreparation&amp;&amp;!workflowReady)||appNames.some(n=>!request.artifacts[n]))||(busy)"><Spinner v-if="busy"/>预检范围、制品与目标</Button></div></div><div v-show="phase===3" class="panel form preflight-review"><template v-if="preview"><h3>{{preview.blockers?.length?'预检阻塞 · '+preview.blockers.length+' 项':'执行预检'}} · {{preview.environment?.display_name}}</h3><SQLReviewNotice :development-review="preview.development_review" :hints="preview.sql_review" :changes="preview.scope?.changes" :checklist="preview.checklist" :editable="canIncludeSQL" :busy="busy" @writing="v=>reviewingSQL=v" @include="includeSQL"/>
  <DeliveryDispatchSummary v-if="!preview.blockers?.length" :ids="preview.initial_dispatch" :nodes="preview.nodes" :review="approvalRequired" :limit="preview.max_active_nodes"/><ReleaseChecklist :steps="preview.checklist" :can-edit="workflowReady?undefined:checklistOwner" :disabled="busy||preparationLocked" @edit="editChecklistChange" @order="editChecklistOrder"/><Button v-for="b in preview.blockers" :key="b" @click="locateBlocker(b)" class="issue-link" variant="outline" size="default" type="button">{{b}} ↗</Button><Accordion v-if="preview.warnings?.length" class="platform-collapse" type="multiple" :model-value="(_view5||[]).map(String)" @update:model-value="_view5=$event"><AccordionItem :value="String(&quot;panel&quot;)"><AccordionTrigger>注意事项 · {{preview.warnings.length}}</AccordionTrigger><AccordionContent force-mount v-show="!(!(_view5||[]).map(String).includes(String(&quot;panel&quot;)))"><p v-for="w in preview.warnings" :key="w">{{w}}</p></AccordionContent></AccordionItem></Accordion><article v-for="app in preview.services" :key="app.service"><b>{{app.service}} → {{app.artifact.version}} / #{{app.artifact.id}} · {{preview.artifact_sources?.[app.service]==='build'?'本次构建':'已有制品'}}</b><ArtifactOutputs :artifacts="[app.artifact]" :primary-id="app.artifact.id" primary-label="本次交付制品"/><p v-if="app.pending_target">待配置 · 尚无可用部署目标</p><p v-else-if="app.target.target_type==='manual'">下载制品后手动发布 · 负责人：{{app.target.deploy_config?.manual_assignee||'本次发起人'}}<br/>{{app.target.deploy_config?.manual_instructions}}</p><p v-else>{{app.target.host_group||app.target.target_type}} · {{app.target.hosts?.length||1}} 个目标 · 每批 {{app.target.batch_size||1}} 台 · {{app.target.pause_between_batches?'批间观察暂停':'连续批次'}}</p></article><Accordion class="platform-collapse" type="multiple" :model-value="(_view6||[]).map(String)" @update:model-value="_view6=$event"><AccordionItem :value="String(&quot;panel&quot;)"><AccordionTrigger>核对执行顺序 · {{preview.nodes.length}} 个节点</AccordionTrigger><AccordionContent force-mount v-show="!(!(_view6||[]).map(String).includes(String(&quot;panel&quot;)))"><ol><li v-for="n in preview.nodes" :key="n.id">{{n.name}} · {{kinds[n.kind]||n.kind}} <Badge v-if="Object.hasOwn(preview.skipped_nodes||{},n.id)" variant="secondary">本次跳过 {{preview.skipped_nodes[n.id]}}</Badge><small v-if="preview.execution_mode==='dependencies'">{{n.depends_on?.length?'前置：'+n.depends_on.map(id=>preview.nodes.find(n=>n.id===id)?.name||id).join('、'):'无前置依赖'}}</small><p v-if="n.instructions">{{n.instructions}}</p><p v-for="task in n.extension?.tests||[]" :key="task.service">{{task.service}} · {{task.environment}} · 测试集 #{{task.suite_id}} / v{{task.suite_revision}} · {{Object.keys(task.case_revisions).length}} 个用例 · 目标 {{task.target_key}}</p></li></ol></AccordionContent></AccordionItem></Accordion><p v-if="!preview.blockers?.length" class="text-sm">{{approvalRequired==null?'审核要求以执行单为准':approvalRequired?'需要审核，发起人不可自审':'无需额外审核'}}。仅创建执行单不会启动执行。<span v-if="canPublishPreview">按清单发布将自动推进允许的步骤，遇到审批或人工节点会等待处理。</span></p><div v-if="preview.resource_targets?.length" class="panel resource-targets"><h3>本次资源目标 · {{preview.environment.display_name||preview.environment.name}}</h3><div class="console-table min-w-0 max-w-full"><div class="min-w-0 max-w-full" :style="{maxHeight:({x:940}).y?({x:940}).y+'px':undefined}"><DataTable class="[&_[data-slot=table-container]]:rounded-lg [&_[data-slot=table-container]]:border" :rows="(((preview.resource_targets)||[]).map((t,rowIndex)=>({...t,__rowKey:t.node_id+':'+t.change_id}))||[])" :columns="[{id:'c0',label:&quot;变更 / 应用&quot;,size:260,minSize:64,required:true,defaultHidden:false,flex:true,selection:false,pin:'left'},{id:'c1',label:&quot;逻辑资源 / 资源组&quot;,size:220,minSize:64,required:false,defaultHidden:false,flex:false,selection:false,pin:false},{id:'c2',label:&quot;实际目标&quot;,size:260,minSize:64,required:false,defaultHidden:false,flex:false,selection:false,pin:false},{id:'c3',label:&quot;执行节点&quot;,size:200,minSize:64,required:false,defaultHidden:false,flex:false,selection:false,pin:false}]" table-key="deploy-pages-OrchestrationView-2" :row-key="(record,rowIndex)=>typeof (&quot;__rowKey&quot;)==='function'?(&quot;__rowKey&quot;)(record):record[&quot;__rowKey&quot;]??rowIndex"><template #header-c0>变更 / 应用</template><template #cell-c0="{record,rowIndex}"><div class="min-w-0 break-words" :class="{truncate:!!(true)}"><template v-for="{record:t,rowIndex:rowIndex} in [{record,rowIndex}]"><div>#{{t.change_id}} · {{t.service}}</div></template></div></template><template #header-c1>逻辑资源 / 资源组</template><template #cell-c1="{record,rowIndex}"><div class="min-w-0 break-words" :class="{truncate:!!(true)}"><template v-for="{record:t,rowIndex:rowIndex} in [{record,rowIndex}]"><div>{{t.alias}}<small>{{t.group_name?t.group_name+' · 修订 '+t.group_revision:'应用独立配置'}}</small></div></template></div></template><template #header-c2>实际目标</template><template #cell-c2="{record,rowIndex}"><div class="min-w-0 break-words" :class="{truncate:!!(true)}"><template v-for="{record:t,rowIndex:rowIndex} in [{record,rowIndex}]"><div>{{t.label}}</div></template></div></template><template #header-c3>执行节点</template><template #cell-c3="{record,rowIndex}"><div class="min-w-0 break-words" :class="{truncate:!!(true)}"><template v-for="{record:t,rowIndex:rowIndex} in [{record,rowIndex}]"><div>{{preview.nodes.find(n=>n.id===t.node_id)?.name}}</div></template></div></template><template #empty><Empty><EmptyHeader><EmptyDescription>暂无数据</EmptyDescription></EmptyHeader></Empty></template></DataTable></div></div></div><OperationPlanPreview :nodes="preview.nodes"/><SQLPlanPreview :plans="preview.sql_plans"/><ESPlanPreview :plans="preview.elasticsearch_plans"/><RedisPlanPreview :plans="preview.redis_plans"/><NacosPlanPreview :plans="preview.nacos_plans"/><p v-if="!previewFresh" class="error">预检已失效或被阻断，请重新检查。</p></template><p v-else>尚无有效预检。调整范围、制品或步骤会自动使旧预检失效。</p><div class="footer"><Button @click="phase=2" variant="outline" size="default" type="button" :disabled="(busy)">上一步</Button><Button @click="resolve" variant="outline" size="default" type="button" :disabled="(busy)"><Spinner v-if="busy"/>重新预检</Button><Button @click="submit(false)" variant="outline" size="default" type="button" :disabled="!previewFresh||busy||reviewingSQL"><Spinner v-if="busy"/>仅创建执行单</Button><Button v-if="canPublishPreview" @click="submit(true)" :disabled="!previewFresh || busy || reviewingSQL" type="button"><Spinner v-if="busy"/>按清单发布</Button></div></div></section><Dialog :open="!!manualRecovery" @update:open="async v=>{if(!v){closeManualRecovery()}}"><DialogContent class="flex max-h-[92dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-[var(--editor-width)]" :class="false?'inset-0 h-dvh max-h-dvh w-screen max-w-none translate-x-0 translate-y-0 rounded-none sm:max-w-none':''" :style="{'--editor-width':typeof (&quot;min(600px, 92vw)&quot;)==='number'?(&quot;min(600px, 92vw)&quot;)+'px':(&quot;min(600px, 92vw)&quot;)}" :show-close-button="!busy" @interact-outside="e=>{if(!(false))e.preventDefault()}" @escape-key-down="e=>{if(!(!busy))e.preventDefault()}"><DialogHeader class="shrink-0 border-b p-5 pr-12"><DialogTitle>手动处理后继续</DialogTitle><DialogDescription class="sr-only">详情与操作</DialogDescription></DialogHeader><div class="min-h-0 flex-1 overflow-auto p-5"><p>请先在实际环境处理并核实当前应用，再记录处理结果。本操作只确认当前应用节点，保留原失败发布记录；后续步骤由你继续执行。</p><Field class="fld"><FieldLabel as="div">处理结果与核对依据</FieldLabel><Textarea v-model="recoveryComment" aria-label="处理结果与核对依据" :disabled="busy" placeholder="填写采取的处理措施、实际版本及健康检查结果，可附日志或工单链接" :rows="({minRows:4,maxRows:10}).minRows||4"/></Field><FieldLabel class="flex items-center gap-2 font-normal"><Checkbox v-model="recoveryArtifactConfirmed" :disabled="busy"/>我已核对该应用运行的是本次审核制品，并确认处理结果</FieldLabel></div><DialogFooter class="shrink-0 flex-wrap border-t p-4"><p v-if="recoveryDisabledReason" id="manual-recovery-blocker" role="status" class="w-full text-sm text-muted-foreground">{{recoveryDisabledReason}}</p><Button @click="closeManualRecovery" variant="outline" size="default" type="button" :disabled="(busy)">取消</Button><Tooltip><TooltipTrigger as-child><span class="inline-flex" :tabindex="recoveryDisabledReason?0:undefined" :aria-label="recoveryDisabledReason||undefined"><Button @click="submitManualRecovery" variant="default" size="default" type="button" :disabled="!!recoveryDisabledReason" :aria-describedby="recoveryDisabledReason?'manual-recovery-blocker':undefined"><Spinner v-if="busy"/>确认处理结果并解锁后续</Button></span></TooltipTrigger><TooltipContent v-if="recoveryDisabledReason">{{recoveryDisabledReason}}</TooltipContent></Tooltip></DialogFooter></DialogContent></Dialog><template v-if="screen==='detail'&&selected?.plan"><dl class="execution-metadata" aria-label="执行单概况">
  <div><dt>目标环境</dt><dd>{{selected.plan.environment.display_name||selected.plan.environment.name}}</dd></div>
  <div><dt>发起人</dt><dd>{{selected.owner}}</dd></div>
  <div><dt>交付范围</dt><dd>{{selected.plan.scope?.type==='work_items'?'工作项交付':selected.plan.scope?.type==='changes'?'所选变更交付':selected.plan.version?.version||'固定服务'}}</dd></div>
  <div v-if="selected.approver"><dt>审核人</dt><dd>{{selected.approver}}</dd></div>
  <div><dt>执行进度</dt><dd>{{executionCounts}}</dd></div>
  <div v-if="selected.plan.preparation_run_id"><dt>阶段回执</dt><dd><Button variant="link" size="sm" @click="detailTab='snapshot';_view7=['panel'];router.replace({path:route.path,query:{run:String(selected.plan.preparation_run_id),stage:'preparation'}})">准备单 #{{selected.plan.preparation_run_id}}</Button> · 执行单 #{{selected.id}}</dd></div>
  <div v-for="app in selected.plan.services" :key="app.service"><dt>{{app.service}} · 制品来源</dt><dd><span v-if="app.artifact?.source==='pipeline-run'">构建 #{{app.artifact.source_id}} · </span>{{app.artifact?.id?'制品 #'+app.artifact.id:'未记录制品'}}</dd></div>
  <div v-for="step in selected.steps.filter(step=>step.release_id)" :key="step.release_id"><dt>{{step.service||step.name}} · 部署</dt><dd><Button variant="link" size="sm" @click="nodeIndex=selected.steps.indexOf(step);showLogs(step.release_id)">发布单 #{{step.release_id}}</Button> · {{states[statusOf(step)]||statusOf(step)}}</dd></div>
</dl><p v-if="reviewSummary" class="mt-3 break-words text-sm" role="status">{{reviewSummary}}</p><section v-if="canReview || (canManage(selected) && ['pending_approval','approved','running'].includes(selected.status))" class="execution-summary"><ReasonDisclosure v-if="canReview" :required="selectedReasonRequired" :filled="!!reviewComment"><div class="fld"><label>审核意见{{selectedReasonRequired?'（驳回必填）':'（选填）'}}</label><Textarea v-model="reviewComment" placeholder="核对发布内容后填写意见" :maxlength="2000" :rows="({minRows:(2),maxRows:Math.max((2),16)}).minRows||4"/></div></ReasonDisclosure><div class="actions"><template v-if="canReview"><Button @click="action('reject')" variant="outline" size="default" type="button" :disabled="(busy)"><Spinner v-if="busy"/>驳回</Button><Button @click="action('approve')" variant="default" size="default" type="button" :disabled="(busy)"><Spinner v-if="busy"/>审核通过</Button></template><template v-if="canManage(selected)"><Button v-if="['pending_approval','approved'].includes(selected.status)" @click="action('cancel')" variant="outline" size="default" type="button" :disabled="(busy)">取消执行单</Button><template v-if="['approved','running'].includes(selected.status)&&(!failedDeployment||selected.plan.execution_mode==='dependencies')"><Button v-if="!autoRunning&&!receiptPending&&activeStep?.kind!=='manual'" @click="coordinate('start')" variant="default" size="default" type="button" :disabled="(busy)"><Spinner v-if="busy"/>{{control.state==='paused'||control.state==='interrupted'?'恢复自动推进':'开始执行（自动推进）'}}</Button><Button v-else-if="autoRunning" @click="coordinate('pause')" variant="outline" size="default" type="button" :disabled="(control.state==='pausing')||(busy)"><Spinner v-if="busy"/>暂停后续步骤</Button><Button v-if="!autoRunning&&!receiptPending" @click="action('advance')" :variant="activeStep?.kind==='manual'?'default':'outline'" size="default" type="button" :disabled="(busy)"><Spinner v-if="busy"/>{{activeStep?.kind==='manual'?'确认人工节点 · '+activeStep.name:'单步执行 / 核对'}}</Button></template></template></div></section><p v-if="receiptPending" role="status" class="mb-3 text-sm text-amber-800 dark:text-amber-300">请先核对原执行回执，结果未明确前不要重试。</p><p v-if="pollError" role="status" class="error">{{pollError}}</p><div v-if="['approved','running'].includes(selected.status)&&(autoRunning||(!receiptPending&&activeStep?.kind!=='manual'))" role="status" class="control-state">{{control.message||'尚未启动自动推进'}} · 状态自动更新 <small v-if="autoRunning">暂停不强制终止已启动操作</small></div><Tabs class="section-tabs" :model-value="String(detailTab)" @update:model-value="(value=>detailTab=value)($event)"><div class="flex min-w-0 items-center gap-2"><TabsList class="h-auto! max-w-full flex-wrap gap-y-1 [&>[data-slot=tabs-trigger]]:h-7"><TabsTrigger v-for="tab in [{id:'progress',name:'执行进度'},{id:'snapshot',name:'审核快照'},{id:'recovery',name:'故障与恢复'},{id:'notice',name:'发布说明'}]" :value="tab.id">{{tab.name}}</TabsTrigger></TabsList></div><TabsContent v-for="tab in [{id:'progress',name:'执行进度'},{id:'snapshot',name:'审核快照'},{id:'recovery',name:'故障与恢复'},{id:'notice',name:'发布说明'}]" :value="tab.id" force-mount v-show="!(String(detailTab)!==tab.id)" class="min-w-0"></TabsContent></Tabs><ReleaseNotice v-show="detailTab==='notice'" ref="releaseNotice" :key="selected.id" kind="delivery" :record-id="selected.id" :context-revision="selected.status" :editable="canManage(selected)" @state="noticeState=$event"/><Accordion v-if="preparationSummary&&detailTab==='snapshot'" class="snapshot-panel platform-collapse" type="multiple" :model-value="(_view7||[]).map(String)" @update:model-value="_view7=$event"><AccordionItem :value="String(&quot;panel&quot;)"><AccordionTrigger>范围与代码准备 · #{{preparationSummary.id}} · 已完成</AccordionTrigger><AccordionContent force-mount v-show="!(!(_view7||[]).map(String).includes(String(&quot;panel&quot;)))"><ol><li v-for="s in preparationSummary.steps" :key="s.node_id">{{s.name}} · {{s.status==='success'?'已完成':s.status}}<small v-for="r in s.reviews||[]" :key="r.actor">{{r.actor}} · {{r.approved?'同意':'拒绝'}} · {{r.comment}}</small></li></ol></AccordionContent></AccordionItem></Accordion><div v-if="detailTab==='progress'" class="execution-layout" :class="{'single-step':selected.steps.length===1}"><DeliveryStepNavigator :key="selected.id" :plan="selected.plan" :services="services" :steps="selected.steps" :index="nodeIndex" :label="stepLabel" :status-of="statusOf" :duration="duration" @select="nodeIndex=$event"><section v-if="currentNode" class="panel node-detail">
<header class="flex flex-wrap items-center gap-x-2 gap-y-1">
  <h3 class="min-w-0 break-words">{{currentNode.name}}</h3>
  <Badge :variant="executionIssue(currentStatus)?'destructive':'secondary'">{{stepLabel(currentNode)}}</Badge>
  <small v-if="duration(currentNode)">耗时 {{duration(currentNode)}}</small>
  <Badge v-if="currentNode.kind==='deploy'&&selected.plan.services?.find(app=>app.service===currentNode.service)?.target?.target_type==='manual'" variant="outline">下载制品后手动发布</Badge>
</header>
<div v-if="currentNode.detail" class="my-3 min-w-0 text-sm"><strong class="block font-medium">{{currentStatus==='failed'?'失败原因':'执行说明'}}</strong><div class="instructions mt-1">{{currentNode.detail}}</div></div>
<ExecutionResourcePlan v-if="['mysql','redis','nacos'].includes(currentNode.kind)" :key="currentNode.node_id" :step="currentNode" :run="selected" :redis-executions="redisExecutions" :nacos-executions="nacosExecutions"/>
<div v-if="waitingOn.length" class="my-2 flex flex-wrap items-center gap-1 text-sm"><span>{{waitingOn.some(s=>s.status==='skipped')?'依赖已跳过，待处理':'等待前置步骤'}}</span><Button v-for="step in waitingOn" :key="step.node_id+step.service" variant="link" size="sm" @click="nodeIndex=selected.steps.indexOf(step)">{{step.name}}</Button></div>
<div v-if="waitingFollowers.length" class="my-2 flex flex-wrap items-center gap-1 text-sm"><span>等待本节点</span><Button v-for="step in waitingFollowers" :key="step.node_id+':'+(step.service||'')" variant="link" size="sm" @click="nodeIndex=selected.steps.indexOf(step)">{{step.name}}</Button></div>
<p v-if="currentNode.disposition">{{currentNode.disposition.stage==='scope'?'确认范围时':'执行时'}}{{states[currentNode.status]}} · {{currentNode.disposition.actor}} · {{formatTime(currentNode.disposition.at)}} {{currentNode.disposition.comment}}</p>
<section v-if="currentJobPlan" class="my-3 rounded-lg border p-3 text-sm">
  <h3 class="text-sm font-semibold">XXL-JOB 目标</h3>
  <p>{{ currentJobPlan.environment }} · {{ currentJobPlan.connection }} / {{ currentJobPlan.app_name }} · 变更 #{{ currentJobPlan.change_id }}</p>
  <p v-if="currentJobPlan.before">任务 #{{ currentJobPlan.before.id }} · {{ currentJobPlan.before.jobDesc }} · {{ currentJobPlan.before.executorHandler }}</p>
  <p v-if="currentJobPlan.created_by_change_id">任务 ID 来自变更 #{{ currentJobPlan.created_by_change_id }} 的本次创建回执</p>
  <p v-if="currentJobPlan.after">目标规则 {{ currentJobPlan.after.scheduleConf || '仅手动' }} · {{ currentJobPlan.action==='enable'?'启用':currentJobPlan.after.triggerStatus===1?'启用':'停用' }}</p>
  <Button v-if="canManage(selected) && (currentNode.status==='uncertain'||currentNode.status==='executing'&&(!currentNode.lease_until||currentNode.lease_until*1000<now))" class="mt-2" variant="outline" size="sm" :disabled="busy" @click="recoverJobReceipt">查询原执行回执</Button>
</section>
<Field v-if="executorVerification && activeStep?.node_id===currentNode.node_id && currentNode.status==='pending'" class="my-3">
  <FieldLabel for="executor-verification-notes">执行器验证记录</FieldLabel>
  <Textarea id="executor-verification-notes" v-model="verifyExecutorNotes" placeholder="填写核对的运行版本或实例与 Handler 结果" :disabled="busy" :maxlength="2000"/>
</Field>
<div v-if="canDisposeCurrent" class="my-3 flex flex-wrap gap-2"><Button variant="outline" size="sm" :disabled="busy||waitingOn.length>0" @click="askDisposition(verificationNode,'manual_done')">我已手动执行</Button><Button variant="ghost" size="sm" :disabled="busy" @click="askDisposition(verificationNode,'skip')">本次跳过</Button></div><p v-if="currentNode.kind==='manual'" class="instructions">{{selected.plan.nodes.find(n=>n.id===currentNode.node_id)?.instructions}}</p><Accordion type="single" collapsible :key="currentNode.node_id+currentNode.service" v-if="currentNode.kind==='deploy'&&currentArtifact&&!children[currentNode.release_id]?.manual_publication" class="my-4 min-w-0 space-y-2" aria-label="当前应用审核制品"><AccordionItem value="artifact"><AccordionTrigger>本次审核制品 #{{currentArtifact.id}}</AccordionTrigger><AccordionContent><ArtifactOutputs :artifacts="[currentArtifact]" :primary-id="currentArtifact.id" primary-label="本次审核制品"/></AccordionContent></AccordionItem></Accordion><div v-if="currentNode.api_reports?.length" class="actions"><template v-for="report in currentNode.api_reports" :key="report.run_id"><Button v-if="report.owner===me.username" @click="openAPITestReport(report)" variant="ghost" size="default" type="button">{{report.service}} · 测试报告 #{{report.run_id}}</Button><Badge v-else variant="secondary">{{report.service}} · 报告归 {{report.owner}}</Badge></template><HelpTip text="报告保留本次用例、数据组合和步骤结果，凭据脱敏；仅执行人可查看。测试失败后不会自动重放请求，可在原报告停止正在执行的测试。"/></div><template v-if="currentNode.evidence"><p>{{currentNode.evidence.kind==='manual-script-reconciliation'?'人工核对脚本结果（未重放）':currentNode.evidence.kind==='manual-verification'?'人工验证记录（非机器测试证明）':currentNode.evidence.kind==='http-verification'?'HTTP 验证证据':'脚本退出结果（非业务健康证明）'}} · {{formatTime(currentNode.evidence.at)}}</p><p v-for="(digest,app) in currentNode.evidence.artifacts" :key="app"><b>{{app}}</b> · <code>{{digest}}</code></p></template><template v-if="currentNode.kind==='verify'"><p>验证人：{{verificationNode.approvers?.join('、')||'HTTP 自动验证'}}</p><ul><li v-for="r in currentNode.reviews||[]" :key="r.actor">{{r.actor}} · {{r.approved?'通过':'未通过'}} · {{r.comment}}</li></ul><div v-if="canVerify" class="form"><Field ><FieldLabel as="div">验证记录 / 证据链接</FieldLabel><Textarea v-model="verificationComment" :disabled="busy" :rows="({minRows:(2),maxRows:Math.max((2),16)}).minRows||4"/></Field><div class="actions"><Button @click="verifyResult(false)" variant="outline" size="default" type="button" :disabled="(busy)"><Spinner v-if="busy"/>验证不通过</Button><Button @click="verifyResult(true)" variant="default" size="default" type="button" :disabled="(busy)"><Spinner v-if="busy"/>记录验证通过</Button></div></div></template><div v-if="currentNode.kind==='script'&&canManage(selected)&&!autoRunning&&(currentNode.status==='uncertain'||currentNode.status==='executing'&&currentNode.lease_until*1000<now)" class="form"><Field ><FieldLabel as="div">脚本结果核对依据</FieldLabel><Textarea v-model="scriptReconcileComment" :disabled="busy" placeholder="填写目标机器日志、结果或人工处理记录，不会重跑脚本" :rows="({minRows:(2),maxRows:Math.max((2),16)}).minRows||4"/></Field><div class="actions"><Button @click="reconcileScript('failed')" variant="outline" size="default" type="button" :disabled="(busy)"><Spinner v-if="busy"/>已核实失败，停止</Button><Button @click="reconcileScript('success')" variant="outline" size="default" type="button" :disabled="(busy)"><Spinner v-if="busy"/>已核实完成，解锁后续步骤</Button></div></div><article v-for="o in observations.filter(o=>o.release_id===currentNode.release_id)" :key="o.batch"><b>批次监控 · {{o.batch}}</b><p>{{o.message||'预热 / 等待完整监控窗口'}} · 连续达标 {{o.consecutive}} 次</p><p v-if="o.metric">请求 {{o.metric.requests}} · 错误率 {{o.metric.error_rate}} · P95 {{o.metric.p95_ms}} ms · 数据截止 {{formatTime(o.metric.window_end)}}</p></article><template v-if="canRecoverDeployment"><p class="help">可重试当前应用，或核实人工处理结果后继续。</p><div class="actions"><Button v-if="children[currentNode.release_id]?.status==='failed'" @click="retryDeployment" variant="default" size="default" type="button" :disabled="(autoRunning)||(busy)"><Spinner v-if="busy"/>重试发布</Button><Button @click="openManualRecovery" variant="outline" size="default" type="button" :disabled="(busy||autoRunning)">手动处理后继续</Button></div></template><template v-if="currentNode.manual_recovery"><p>人工确认完成 · {{currentNode.manual_recovery.actor}} · {{formatTime(currentNode.manual_recovery.at)}}</p><p class="instructions">处理依据：{{currentNode.manual_recovery.comment}}</p><small>已核对本次制品 #{{currentNode.manual_recovery.artifact_id}}；原子发布单的失败状态和日志保留，此记录为人工确认。</small></template><Accordion v-if="currentNode.previous_release_ids?.length" class="platform-collapse" type="multiple" :model-value="(_view8||[]).map(String)" @update:model-value="_view8=$event"><AccordionItem :value="String(&quot;attempts&quot;)"><AccordionTrigger>历史尝试 · {{currentNode.previous_release_ids.length}} 次</AccordionTrigger><AccordionContent force-mount v-show="!(!(_view8||[]).map(String).includes(String(&quot;attempts&quot;)))"><Button v-for="id in currentNode.previous_release_ids" :key="id" @click="showLogs(id)" variant="ghost" size="default" type="button">子发布单 {{releaseOrderLabel(children[id]||{id})}} · 查看日志</Button></AccordionContent></AccordionItem></Accordion><template v-if="currentNode.release_id"><ManualPublicationPanel v-if="children[currentNode.release_id]?.manual_publication" :key="currentNode.release_id" :order="children[currentNode.release_id]" :me="me" :draft="manualDraft(children[currentNode.release_id])" @updated="refreshDetail" @state="manualBusy=$event.busy"/><p>子发布单 {{releaseOrderLabel(children[currentNode.release_id]||{id:currentNode.release_id})}} · 成功 {{children[currentNode.release_id]?.succeeded||0}} / {{children[currentNode.release_id]?.total||0}}</p><div class="actions"><template v-if="children[currentNode.release_id]?.status==='waiting_next_batch'&&canManage(selected)"><span v-if="children[currentNode.release_id]?.continue_after*1000>now">首批观察至 {{formatTime(children[currentNode.release_id].continue_after)}}</span><Button @click="continueBatch(currentNode.release_id)" variant="default" size="default" type="button" :disabled="(autoRunning||children[currentNode.release_id]?.continue_after*1000>now)||(busy)"><Spinner v-if="busy"/>{{children[currentNode.release_id]?.recovery?'核对后继续回退批次':'核对后继续下一批'}}</Button><Button v-if="!children[currentNode.release_id]?.recovery" @click="cancelBatch(currentNode.release_id)" variant="outline" size="default" type="button" :disabled="(autoRunning)||(busy)"><Spinner v-if="busy"/>取消剩余批次</Button></template><Button @click="showLogs(currentNode.release_id)" variant="outline" size="default" type="button" :disabled="(logBusy)"><Spinner v-if="logBusy"/>查看发布日志</Button></div></template><template v-else-if="currentNode.kind==='approval'"><p>{{selected.plan.nodes.find(n=>n.id===currentNode.node_id)?.approval_mode==='all'?'会签：所有指定人员通过':'或签：任一指定人员通过'}} · {{(selected.plan.nodes.find(n=>n.id===currentNode.node_id)?.approvers||[]).join(' / ')}}</p><ul><li v-for="r in currentNode.reviews||[]" :key="r.actor">{{r.actor}} · {{r.approved?'同意':'驳回'}} · {{formatTime(r.at)}}<p>{{r.comment||'无补充意见'}}</p></li></ul><small v-if="selected.status==='pending_approval'">{{autoRunning?'全部审批通过后，按原授权继续推进。':'全部审核通过后，由发起人开始执行。'}}</small></template></section><p v-else class="panel">所有步骤已完成。</p></DeliveryStepNavigator></div><section v-if="detailTab==='snapshot'" class="panel snapshot"><p>{{selected.plan.reason||'未填写发布原因'}}</p><section v-if="selected.plan.services?.length" class="my-4 min-w-0 space-y-4" aria-label="全部应用审核制品"><h3>本次审核制品</h3><section v-for="app in selected.plan.services" :key="app.service" class="min-w-0 space-y-2"><h4 class="font-semibold">{{app.service}}</h4><ArtifactOutputs :artifacts="[app.artifact]" :primary-id="app.artifact.id" primary-label="本次审核制品"/></section></section><Accordion class="platform-collapse" type="multiple" :model-value="(_view9||[]).map(String)" @update:model-value="_view9=$event"><AccordionItem :value="String(&quot;panel&quot;)"><AccordionTrigger>快照摘要与发布目标 · {{selected.plan.services?.length||0}} 个应用</AccordionTrigger><AccordionContent force-mount v-show="!(!(_view9||[]).map(String).includes(String(&quot;panel&quot;)))"><code>{{selected.digest}}</code><article v-for="app in selected.plan.services" :key="app.service"><h4>{{app.service}} → {{app.artifact.version}} / #{{app.artifact.id}}</h4><code>{{app.artifact.digest}}</code><p>{{app.target.host_group||app.target.target_type}} · {{app.target.hosts?.join('、')||app.target.deploy_config?.app_id}} · 每批 {{app.target.batch_size||1}} 台</p><p>部署目录：{{app.target.remote_dir||'云资源'}}<br/>启动：{{app.target.start_cmd||'平台生成'}}<br/>健康检查：{{app.target.health_url||'未配置'}}<br/>环境变量名称：{{app.target.runtime_env_keys?.join('、')||'无'}}</p></article></AccordionContent></AccordionItem></Accordion><Accordion v-if="selected.plan.scope" class="platform-collapse" type="multiple" :model-value="(_view10||[]).map(String)" @update:model-value="_view10=$event"><AccordionItem :value="String(&quot;panel&quot;)"><AccordionTrigger>本次交付范围 · {{selected.plan.scope.changes.length}} 条 · 排除 {{selected.plan.scope.excluded_change_ids?.length||0}} 条</AccordionTrigger><AccordionContent force-mount v-show="!(!(_view10||[]).map(String).includes(String(&quot;panel&quot;)))"><p>来源：{{selected.plan.scope.work_items?.map(w=>'#'+w.id+' '+w.title).join('、')||selected.plan.version?.version||'独立变更'}}<br/>排除编号：{{selected.plan.scope.excluded_change_ids?.map(id=>'#'+id).join('、')||'无'}}</p><article v-for="c in selected.plan.scope.changes" :key="c.id"><b>#{{c.id}} {{c.title}} · {{c.service||c.kind}}</b><p>{{c.reference}}</p><p>回退：{{c.rollback_plan||'未填写'}}</p></article></AccordionContent></AccordionItem></Accordion><Accordion v-else-if="selected.plan.version" class="platform-collapse" type="multiple" :model-value="(_view11||[]).map(String)" @update:model-value="_view11=$event"><AccordionItem :value="String(&quot;panel&quot;)"><AccordionTrigger>版本关联变更 · {{selected.plan.version.changes.length}} 条</AccordionTrigger><AccordionContent force-mount v-show="!(!(_view11||[]).map(String).includes(String(&quot;panel&quot;)))"><article v-for="c in selected.plan.version.changes" :key="c.id"><b>#{{c.id}} {{c.title}} · {{c.service||c.kind}}</b><p>{{c.reference}}</p><p>回退：{{c.rollback_plan||'未填写'}}</p></article></AccordionContent></AccordionItem></Accordion><Accordion v-if="selected.plan.policy_snapshot" class="platform-collapse" type="multiple" :model-value="(_view12||[]).map(String)" @update:model-value="_view12=$event"><AccordionItem :value="String(&quot;panel&quot;)"><AccordionTrigger>交付策略 · {{selected.plan.strategy_kind==='standard'?'标准交付':'自定义编排'}} · 规则版本 {{selected.plan.strategy_version||'模板'}}</AccordionTrigger><AccordionContent force-mount v-show="!(!(_view12||[]).map(String).includes(String(&quot;panel&quot;)))"><p>环境策略修订 {{selected.plan.policy_snapshot.revision}} · {{selected.plan.policy_digest}}</p><ol><li v-for="n in selected.plan.nodes.filter(n=>n.kind==='approval')" :key="n.id">{{n.name}} · {{n.approval_mode==='all'?'会签':'或签'}} · {{n.approvers?.join('、')}}</li></ol></AccordionContent></AccordionItem></Accordion><OperationPlanPreview :nodes="selected.plan.nodes"/><SQLPlanPreview :plans="selected.plan.sql_plans" :baselines="selected.sql_stage_baselines||[]"/><ESPlanPreview :plans="selected.plan.elasticsearch_plans"/><RedisPlanPreview :plans="selected.plan.redis_plans" :executions="redisExecutions"/><NacosPlanPreview :plans="selected.plan.nacos_plans" :executions="nacosExecutions" :can-restore="canManage(selected)&&['success','failed'].includes(selected.status)" @restore="restoreNacos"/></section><section v-if="detailTab==='recovery'" class="panel form"><h3>先核对结果，再恢复</h3><p>多应用不会原子回退。已成功的 SQL / Redis 操作不会复制到接续草稿；失败或中断的写操作须核对实际结果，另建审核变更。</p><div v-if="canManage(selected)&&selected.status==='running'&&!autoRunning" class="rollback-row"><ReasonDisclosure :required="selectedReasonRequired" :filled="!!stopReason"><Input v-model="stopReason" :disabled="busy" placeholder="核对结果后填写终止后续编排的原因"/></ReasonDisclosure><Button @click="stopDelivery" variant="outline" size="default" type="button" :disabled="(busy)"><Spinner v-if="busy"/>终止后续编排，保留台账</Button></div><div class="recovery-table console-table min-w-0 max-w-full"><div class="min-w-0 max-w-full" :style="{maxHeight:({x:800}).y?({x:800}).y+'px':undefined}"><DataTable class="[&_[data-slot=table-container]]:rounded-lg [&_[data-slot=table-container]]:border" :rows="(((executionRows)||[]).map((s,rowIndex)=>({...s,__rowKey:s.node_id+':'+s.service}))||[])" :columns="[{id:'c0',label:&quot;节点&quot;,size:260,minSize:64,required:true,defaultHidden:false,flex:true,selection:false,pin:'left'},{id:'c1',label:&quot;结果&quot;,size:280,minSize:64,required:false,defaultHidden:false,flex:false,selection:false,pin:false},{id:'c2',label:&quot;可用操作&quot;,size:260,minSize:64,required:false,defaultHidden:false,flex:false,selection:false,pin:false}]" table-key="deploy-pages-OrchestrationView-3" :row-key="(record,rowIndex)=>typeof (&quot;__rowKey&quot;)==='function'?(&quot;__rowKey&quot;)(record):record[&quot;__rowKey&quot;]??rowIndex"><template #header-c0>节点</template><template #cell-c0="{record,rowIndex}"><div class="min-w-0 break-words" :class="{truncate:!!(true)}"><template v-for="{record:s,rowIndex:rowIndex} in [{record,rowIndex}]"><div>{{s.name}}</div></template></div></template><template #header-c1>结果</template><template #cell-c1="{record,rowIndex}"><div class="min-w-0 break-words" :class="{truncate:!!(true)}"><template v-for="{record:s,rowIndex:rowIndex} in [{record,rowIndex}]"><div>{{states[statusOf(s)]||statusOf(s)}}</div></template></div></template><template #header-c2>可用操作</template><template #cell-c2="{record,rowIndex}"><div class="min-w-0 break-words" :class="{truncate:!!(false)}"><template v-for="{record:s,rowIndex:rowIndex} in [{record,rowIndex}]"><div><Button v-if="s.release_id" @click="showLogs(s.release_id)" variant="ghost" size="sm" type="button">日志</Button><span v-else>{{s.status==='success'?'已完成，不重放':s.status==='pending'?'未开始': '核对执行台账，不自动重放'}}</span></div></template></div></template><template #empty><Empty><EmptyHeader><EmptyDescription>暂无数据</EmptyDescription></EmptyHeader></Empty></template></DataTable></div></div><Button v-if="canManage(selected)&&selected.status==='failed'&&!receiptPending" @click="remainingDraft" variant="outline" size="default" type="button" :disabled="(busy)"><Spinner v-if="busy"/>保存剩余范围编排与接续草稿</Button><Accordion v-if="canManage(selected)" class="platform-collapse" type="multiple" :model-value="(_view13||[]).map(String)" @update:model-value="_view13=$event"><AccordionItem :value="String(&quot;panel&quot;)"><AccordionTrigger>应用单独回退（生成新交付草稿，重新预检和审核）</AccordionTrigger><AccordionContent force-mount v-show="!(!(_view13||[]).map(String).includes(String(&quot;panel&quot;)))"><div v-for="s in executionRows.filter(s=>s.release_id&&children[s.release_id]?.status==='success')" :key="s.release_id" class="rollback-row"><b>{{s.service}}</b><ReasonDisclosure :required="selectedReasonRequired" :filled="!!rollbackReasons[s.release_id]"><Input v-model="rollbackReasons[s.release_id]" :disabled="busy" placeholder="填写回退原因；受环境审批策略约束"/></ReasonDisclosure><Button @click="rollback(s)" variant="outline" size="default" type="button" :disabled="(busy)"><Spinner v-if="busy"/>生成回退草稿</Button></div><p v-if="!executionRows.some(s=>s.release_id&&children[s.release_id]?.status==='success')">暂无满足回退条件的成功子发布单。失败的实例请先检查实际状态。</p></AccordionContent></AccordionItem></Accordion><p>Nacos 可在“审核快照”的执行台账中创建恢复草稿；需重新核对、就绪和审核。</p><div v-if="recoveryDraft" class="recovery-draft">已生成恢复草稿 #{{recoveryDraft.id}} · {{recoveryDraft.title}}<p>当前执行单保留在此。<a :href="'#/changes?tab=changes&item='+recoveryDraft.id" target="_blank" rel="noopener">在新页面查看恢复变更</a></p></div></section></template><Sheet :open="!!logRelease" @update:open="async v=>{if(!v){closeLogs()}}"><SheetContent class="data-[side=right]:w-full gap-0 overflow-hidden p-0 data-[side=right]:sm:max-w-[var(--editor-width)]" :class="false?'inset-0 h-dvh max-h-dvh w-screen max-w-none translate-x-0 translate-y-0 rounded-none sm:max-w-none':''" :style="{'--editor-width':typeof (620)==='number'?(620)+'px':(620)}" :show-close-button="true" @interact-outside="e=>{e.preventDefault()}"><SheetHeader class="shrink-0 border-b p-5 pr-12"><SheetTitle>{{'发布日志 · #'+logRelease}}</SheetTitle><SheetDescription class="sr-only">详情与操作</SheetDescription></SheetHeader><div class="min-h-0 flex-1 overflow-auto p-5"><p>每台展示最近 64 KiB；日志自动更新，不离开当前交付。Esc 可关闭。</p><article v-for="entry in logs.items" :key="entry.id"><h4>{{entry.host}} · {{states[entry.status]||entry.status}}</h4><pre>{{entry.log||'暂无日志'}}</pre></article><p v-if="!logs.items.length">{{logBusy?'正在读取日志…':'暂无主机日志'}}</p><div class="pagination"><Button @click="showLogs(logRelease,logs.page-1)" variant="outline" size="default" type="button" :disabled="(logBusy||logs.page<=1)">上一页主机</Button><span>{{logs.page}} / {{Math.max(1,Math.ceil(logs.total/20))}}</span><Button @click="showLogs(logRelease,logs.page+1)" variant="outline" size="default" type="button" :disabled="(logBusy||logs.page*20>=logs.total)">下一页主机</Button></div></div></SheetContent></Sheet></section><EnvironmentsView ref="approvalSettings" editor-only @saved="reloadApprovalPolicy"/></template>
<style scoped>.environment-select{display:flex;align-items:center;gap:8px;min-width:0}
.manual-record-text{white-space:pre-wrap;overflow-wrap:anywhere;max-height:220px;overflow:auto;background:var(--panel2);padding:12px;font-size:.875rem}
.approval-settings{display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap;margin:12px 0}.delivery-page{width:100%;min-width:0}.breadcrumb,small,p{color:var(--muted-foreground)}p{font-size:.875rem;line-height:1.7}h3{margin:0;font-size:1.125rem}h3 small{font-size:.75rem;font-weight:400}.panel{background:var(--panel);border:1px solid var(--border);border-radius:var(--radius);padding:18px;min-width:0}.form{display:grid;gap:16px}.form label{display:grid;gap:6px;min-width:0;font-size:.875rem}.grid{display:grid;grid-template-columns:1fr 1fr;gap:20px}.actions,.footer,.pagination,.filters,.flow,.phase-nav,.log-header{display:flex;gap:10px;align-items:center;flex-wrap:wrap}.footer{justify-content:flex-end;border-top:1px solid var(--border);padding-top:14px;position:sticky;bottom:0;background:var(--panel);z-index:1}.filters{margin:12px 0}.table-scroll{overflow:auto}.pagination{margin:14px 0;justify-content:flex-end}.pagination>span:first-child{margin-right:auto}.empty{text-align:center;padding:48px 16px;color:var(--muted-foreground)}.status{display:inline-flex;background:var(--panel2);border-radius:var(--radius);padding:4px 8px;font-size:.75rem}.status.failed,.error{color:var(--error)}.status.success{color:var(--ok)}.status.running,.status.approved{color:var(--brand-ink)}.template-list>.actions{grid-column:1/-1}.template-list>.actions{justify-content:space-between}.template-list{display:grid;grid-template-columns:repeat(auto-fit,minmax(320px,1fr));gap:14px}.template-card .actions{justify-content:flex-end;margin-top:14px}.flow span{padding:5px 8px;background:var(--panel2);border-radius:var(--radius);font-size:.75rem}.phase-nav{margin:12px 0}.artifact-row{display:grid;grid-template-columns:minmax(0,1fr);gap:8px;min-width:0}.artifact-row small{overflow-wrap:anywhere}.form .checkbox{display:flex;align-items:center;gap:8px}.hint{margin:0}.control-state{font-size:.875rem;padding:10px 0;color:var(--muted-foreground)}.control-state small{margin-left:10px}.detail-tabs{display:flex;gap:8px;margin:4px 0 14px}.execution-layout{display:grid;grid-template-columns:minmax(220px,30%) minmax(0,1fr);gap:16px}.node-detail{align-self:start;min-width:0;overflow-wrap:anywhere}.instructions{white-space:pre-wrap;overflow-wrap:anywhere}.snapshot article{padding:12px 0}.snapshot code{display:block;overflow-wrap:anywhere;font-size:.75rem;margin-top:10px}.rollback-row{display:flex;gap:10px;align-items:center;padding:12px 0}.log-drawer{position:fixed;right:0;top:0;bottom:0;width:min(620px,90vw);padding:20px;background:var(--panel);border-left:1px solid var(--border);box-shadow:var(--shadow);z-index:100;overflow:auto}.log-header{position:sticky;top:-20px;background:var(--panel);justify-content:space-between;padding:12px 0;z-index:1}.log-drawer pre{background:var(--panel2);padding:12px;font-size:.75rem;line-height:1.65;white-space:pre-wrap;overflow-wrap:anywhere;max-height:60vh;overflow:auto}.log-drawer h4{margin-bottom:8px}.source{margin:8px 0}a{color:var(--brand-ink)}:focus-visible{outline:2px solid var(--brand);outline-offset:2px}@media(max-width:850px){.artifact-row{grid-template-columns:1fr}.execution-layout,.grid{grid-template-columns:1fr}.panel{padding:14px}.rollback-row{flex-wrap:wrap}.detail-tabs{flex-wrap:wrap}}
.prepare{max-width:1120px;margin:0 auto}.preparation-progress{display:flex;align-items:center;gap:24px;padding:12px 0 4px}.prepare>.form{padding:24px;gap:24px}.prepare>.preflight-review{gap:16px}.prepare .grid{align-items:start;gap:24px}.prepare .grid>[data-slot=field]{min-width:0}.environment-select{display:flex;align-items:center;gap:8px}.environment-select> :first-child{flex:1;min-width:0}.prepare .footer{position:sticky;bottom:0;margin:8px -24px -24px;padding:16px 24px;background:var(--background);border-top:1px solid var(--border);z-index:5}.preflight-state{display:flex;flex-wrap:wrap;gap:8px;align-items:center;font-size:.75rem;color:var(--muted-foreground);margin:6px 0}.field-error{outline:2px solid var(--error);outline-offset:-2px}.issue-link{text-align:left;overflow-wrap:anywhere}.source-selection{display:flex;gap:10px;align-items:center;justify-content:space-between;flex-wrap:wrap;align-self:end;min-height:36px}.step-section{display:grid;gap:10px}.resource-targets{overflow:auto}.candidate-search{display:flex;gap:8px;margin:8px 0}@media(max-width:640px){.preparation-progress{gap:8px;flex-wrap:wrap}.prepare .preflight-review .footer{display:grid;grid-template-columns:repeat(2,minmax(0,1fr))}.preparation-progress :deep([data-slot=stepper-title]){font-size:12px}.prepare>.form{padding:16px}.prepare .footer{margin:8px -16px -16px;padding:12px 16px}.source-selection{align-items:flex-start;flex-direction:column}}</style>

<style scoped>
.execution-metadata{display:flex;flex-wrap:wrap;gap:.375rem 1.5rem;margin:0 0 1rem;padding-bottom:.875rem;border-bottom:1px solid var(--border);font-size:.875rem}
.execution-metadata>div{display:flex;gap:.375rem;align-items:baseline;min-width:0}
.execution-metadata dt{color:var(--muted-foreground);flex:none}.execution-metadata dd{margin:0;overflow-wrap:anywhere}
.execution-layout.single-step{grid-template-columns:minmax(0,1fr)}.single-step .node-detail{min-height:0}
.execution-summary{margin-bottom:1rem}.execution-summary .actions{justify-content:flex-end;margin-top:16px}.execution-summary .fld{margin-top:16px}.execution-node-nav{min-width:0;align-self:start}.execution-node-label{display:grid;gap:4px;min-width:0;overflow-wrap:anywhere}.execution-node-label small{color:var(--muted-foreground);font-size:.75rem}.execution-layout{grid-template-columns:260px minmax(0,1fr);gap:20px}.node-detail{line-height:24px}.node-detail>h3{margin-bottom:8px}.node-detail>p{margin-bottom:16px}.control-state{margin:12px 0}.snapshot-panel{margin:16px 0}@media(max-width:850px){.execution-layout{grid-template-columns:minmax(0,1fr)}}</style>

<style scoped></style>

<style scoped>.preparation-phase{min-width:0}
.preparation-overview{display:flex;align-items:center;justify-content:space-between;gap:12px}
.preparation-overview h3{margin:0 0 4px}
.preparation-layout{display:grid;grid-template-columns:minmax(0,1fr) minmax(300px,360px);gap:20px;align-items:start;min-width:0}
.application-preparation,.preparation-sidebar{min-width:0}
.application-preparation .checkbox,.preparation-sidebar .checkbox{white-space:normal;align-items:flex-start;overflow-wrap:anywhere}
.preparation-steps .approval-settings{display:flex;align-items:center;gap:8px;flex-wrap:wrap;margin-bottom:12px}
.application-heading{display:flex;align-items:center;gap:12px;min-width:0;flex-wrap:wrap}
.application-heading b{overflow-wrap:anywhere}
.artifact-source{display:grid;grid-template-columns:minmax(0,1fr);gap:6px;margin-bottom:12px}
.artifact-row label{display:block;margin-bottom:6px}
.artifact-row small{font-size:.75rem;color:var(--muted-foreground)}
.application-preparation :deep(.code-preparation){margin-top:16px}
.preparation-sidebar{display:grid;gap:16px}
.preparation-sidebar>.platform-collapse,.preparation-steps :deep(.node-edit){margin:0}
.preparation-steps :deep(.node-editor){display:grid;gap:8px}
.preparation-steps :deep(.node-fields){grid-template-columns:minmax(0,1fr)}
.preparation-steps :deep(.node-name){max-width:100%;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.preparation-steps :deep(.summary-tools){display:inline-flex;flex-wrap:nowrap;align-items:center}
.preparation-sidebar li{overflow-wrap:anywhere}
@media(max-width:1100px){.preparation-layout{grid-template-columns:minmax(0,1fr)}}
@media(max-width:650px){.preparation-overview{align-items:flex-start;flex-wrap:wrap}.application-heading{gap:4px}}</style>

<style scoped>.delivery-content-body{min-width:0}.delivery-content-heading{margin:0 0 10px;font-size:.875rem}.delivery-resource-groups:not(:empty){margin-top:20px}.delivery-content-body>.delivery-resource-groups:first-child{margin-top:0}</style>

<style scoped>
:global([data-slot="page-surface"]:has(> .release-records)) { display: flex; flex-direction: column; height: 100%; }
.release-records { display: flex; flex: 1; flex-direction: column; gap: .5rem; min-height: 0; }
.release-records > :deep([data-slot="page-header"]) { margin-bottom: .25rem; }
.run-toolbar, .run-extra-filters { display: flex; align-items: center; flex-wrap: wrap; gap: .5rem; }
.run-toolbar .run-search { flex: 0 1 19rem; width: auto; min-width: 10rem; }
.run-select { width: auto; max-width: 14rem; }
.run-settings { margin-inline-start: auto; }
.release-records > .data-table { min-height: 10rem; }
.release-records > .table-footer { margin-top: 0; }
.release-records :deep([data-slot="list-pagination"]) { padding-block: .25rem; }
.release-records small { display: block; font-size: .75rem; line-height: 1.35; }
@media (max-width: 640px) {
  .run-toolbar .run-search { flex: 1 0 100%; }
  .run-toolbar, .run-extra-filters { gap: .375rem; }
  .release-records :deep([data-slot="page-header"] > div:first-child > div:first-child) { flex-basis: auto; }
}
</style>
