<script setup>
import TestOriginLinks from './TestOriginLinks.vue'
import {testDocumentOrigin} from './testDocumentOrigin.js'
import TestFlowCanvas from './TestFlowCanvas.vue'
import ScenarioRunSetup from './ScenarioRunSetup.vue'
import {reportCaseLink} from './reportCaseLink.js'
import {reportTime} from './reportModel.js'
import {parse as parseLossless,stringify as stringifyLossless} from 'lossless-json'
import {scenarioTargets,scenarioBlocker} from './scenarioModel.js'

import {copyText} from '../shared/clipboard.js'
import {applicationOption} from '../shared/applicationName.js'
import {computed,ref,onMounted,onBeforeUnmount,watch,nextTick} from 'vue'
import {useRoute,useRouter} from 'vue-router'


import PageSurface from '../shared/components/PageSurface.vue'
import PageHeader from '../shared/components/PageHeader.vue'
import HelpTip from '../shared/components/HelpTip.vue'

import {toast} from '../shared/composables/toast.js'
import {randomUUID} from '../shared/uuid.js'
import {documentTextFromResponse,parseDocumentText} from './documentEditModel.js'
import {emptyRequest,operationDraft,running,statusLabel,logTarget} from './testingModel.js'
import BugEvidenceLink from '../shared/components/BugEvidenceLink.vue'
import {bugAPI,evidenceWorkspace} from '../shared/bugEvidence.js'
import RequestEditor from './RequestEditor.vue'
import {requestDraft,composeEditorRequest} from './requestEditorModel.js'
import BindingsSummary from './BindingsSummary.vue'
import AuthenticationSummary from './AuthenticationSummary.vue'
import TestProfileEditor from './TestProfileEditor.vue'
import SSEViewer from './SSEViewer.vue'
import ResponseViewer from './ResponseViewer.vue'
import AssertionResults from './AssertionResults.vue'
import RunHistory from './RunHistory.vue'
import DataSetEditor from './DataSetEditor.vue'
import {contextBlocker,initialConsoleTab,isHistoryTab,reportReturnTab,historyTab,requestName,regressionQuery} from './consoleModel.js'
import {suitePlan} from './collectionModel.js'
import {runSummary} from './responseModel.js'
import ReportStepDetails from './ReportStepDetails.vue'
import {reportStepGroups} from './reportStepGroups.js'
const evidenceInput=ref(null),evidenceTitle=ref(''),evidenceState=ref({dirty:false,busy:false})
function linkBug(){evidenceInput.value={kind:'test',service:result.value.service,run_id:result.value.id};evidenceTitle.value=result.value.name||'接口测试未通过'}
const retryingLink=ref(false)
async function retryRegression(){if(retryingLink.value)return;retryingLink.value=true;const run=result.value;try{await bugAPI('bug-evidence/link',{kind:'test',service:run.service,run_id:run.id,work_item_id:run.bug_id,request_key:'regression-run-'+run.id});if(result.value?.id===run.id)result.value.bug_evidence_error='';toast('回归结果已关联','success')}catch(e){toast(e.message,'error')}finally{retryingLink.value=false}}
const props=defineProps({recordsOnly:Boolean,recordService:String,embeddedHistory:Boolean})
const emit=defineEmits(['back','service-change','history-state'])
const executionMode=ref('manual'),suites=ref([]),suiteID=ref(null),historyRefresh=ref(0),unitFilter=ref(null)
const selectedSuite=computed(()=>suites.value.find(s=>s.id===suiteID.value)),executionPlan=computed(()=>suitePlan(selectedSuite.value,cases.value))
const visibleSteps=computed(()=>(result.value?.steps||[]).map((step,index)=>({step,index})).filter(({index})=>unitFilter.value==null||!result.value?.units?.length||(index>=result.value.units[unitFilter.value]?.start&&index<result.value.units[unitFilter.value]?.end)))
const issuesOnly=ref(false)
const issueSteps=computed(()=>visibleSteps.value.filter(({step})=>['failed','unknown','canceled'].includes(step.status)))
const listedSteps=computed(()=>issuesOnly.value?issueSteps.value:visibleSteps.value)
const groups=computed(()=>reportStepGroups(listedSteps.value,result.value?.units||[]))
const matrixView=ref(true), expandedGroups=ref([])
const canSummarize=computed(()=>groups.value.some(group=>group.entries.length>=3))
const reportRows=computed(()=>matrixView.value?listedSteps.value:groups.value.flatMap(group=>{
 if(group.entries.length<3) return group.entries
 const expanded=expandedGroups.value.includes(group.start)||group.entries.some(entry=>openSteps.value.includes(entry.index))
 const heading={group,expanded}
 return expanded?[heading,...group.entries]:[heading]
}))
function toggleStepGroup(group,expanded){
 expandedGroups.value=expandedGroups.value.filter(start=>start!==group.start)
 if(expanded) openSteps.value=openSteps.value.filter(index=>index<group.start||index>group.end)
 else expandedGroups.value.push(group.start)
}
const stepNo=index=>String(index+1).padStart(2,'0')
const sharedStepService=computed(()=>{
 const name=visibleSteps.value[0]?.step.service
 return name&&visibleSteps.value.every(({step})=>step.service===name)?name:''
})
const route=useRoute(),router=useRouter(),services=ref([]),service=ref(''),environment=ref(''),target=ref(''),context=ref({environments:[],targets:[],variables:[]}),me=ref(null)
const scenario=ref(route.query.scope==='scenario'),scenarioSelection=ref({}),uncertainScenario=ref(false)
const scenarioValues=ref(Object.create(null))
function selectScenarioTarget(service,key){
 if(scenarioSelection.value[service]!==key)delete scenarioValues.value[service]
 scenarioSelection.value[service]=key
}
const historyView=ref(false)
const reportCanvas=ref(false)
const reportFlowUnit=computed(()=>result.value?.units?.[unitFilter.value??0])
const reportFlowSteps=computed(()=>{const u=reportFlowUnit.value;return u?(result.value?.steps||[]).slice(u.start,u.end):result.value?.steps||[]})
const reviewCase=computed(()=>reportCaseLink(result.value,unitFilter.value))
const openSteps=ref([]),stepPanels=[],summary=computed(()=>result.value?runSummary(result.value):null)
const editor=ref(requestDraft(emptyRequest())),requestEditor=ref(null),request=computed(()=>editor.value.request),name=ref('未命名测试'),cases=ref([]),caseID=ref(null),caseRevision=ref(0),documentID=ref(0),documentOrigin=ref(null),result=ref(null),selectedTab=ref(initialConsoleTab(route.query,props.recordsOnly))
if(route.query.case){executionMode.value='case';caseID.value=Number(route.query.case)}
if(route.query.suite){executionMode.value='suite';suiteID.value=Number(route.query.suite)}
watch([caseID,environment,()=>context.value.case?.revision,scenario],()=>{scenarioValues.value=Object.create(null)},{flush:'sync'})
const contextError=ref(''),saveOpen=ref(false),saveName=ref(''),saveNameError=ref(''),saveNameInput=ref(null),reportReturn=ref('request')
const historyPage=computed(()=>!historyView.value&&isHistoryTab(selectedTab.value)),editorPage=computed(()=>!historyPage.value&&!historyView.value&&!props.recordsOnly)
const pageTitle=computed(()=>historyView.value?'测试报告':historyPage.value?(selectedTab.value==='caseHistory'?'用例执行记录':'调试历史'):executionMode.value==='case'?'执行用例':executionMode.value==='suite'?'执行测试集':'接口调试')
const blocker=computed(()=>{
 if(!scenario.value)return contextBlocker({service:service.value,loading:loading.value,error:contextError.value,context:context.value,environment:environment.value,target:target.value,admin:admin.value})
 const message=scenarioBlocker({loading:loading.value,error:contextError.value,context:context.value,environment:environment.value,caseID:caseID.value,selection:scenarioSelection.value,values:scenarioValues.value,admin:admin.value})
 return message?{message,action:'refresh'}:null
})
const runBlocker=computed(()=>(scenario.value&&uncertainScenario.value?'上次提交结果待核对，请先查看执行记录':blocker.value?.message)||(executionMode.value==='case'&&!selectedCase.value?'用例不存在或无权访问':executionMode.value==='suite'&&(!selectedSuite.value||executionPlan.value.missing)?'测试集包含不可访问的用例，请返回测试集核对':executionMode.value==='suite'&&(executionPlan.value.units>20||executionPlan.value.steps>100)?'测试集超出 20 个组合或 100 步，请拆分后执行':''))
const pendingRunID=ref(0),pollError=ref(false)
const loading=ref(false),saving=ref(false),starting=ref(false),profileOpen=ref(false),profileSaving=ref(false),profile=ref({revision:0,enabled:true,base_url:'',auth:{mode:'none',path:'/login',body:'{}',token_pointer:'/data/token',header:'Authorization',prefix:'Bearer ',token_variable:''}})
const protectedOpen=ref(false),reason=ref(''),pendingInput=ref(null),baseline=ref('')
const selectedCase=computed(()=>scenario.value?(context.value.case?.id===caseID.value?context.value.case:null):cases.value.find(c=>c.id===caseID.value))
const admin=computed(()=>me.value?.role==='admin'),active=computed(()=>running(result.value?.status)),busy=computed(()=>starting.value||active.value),currentEnv=computed(()=>context.value.environments.find(v=>v.name===environment.value))
const targetChoices=computed(()=>context.value.targets.filter(t=>executionMode.value!=='manual'||(t.protocol==='dubbo')===(editor.value.request.mode==='dubbo')))
watch(()=>[editor.value.request.mode,context.value.targets],()=>{if(!targetChoices.value.some(t=>t.key===target.value))target.value=targetChoices.value[0]?.key||''})
const targetInfo=computed(()=>context.value.targets.find(v=>v.key===target.value))
const fingerprint=()=>JSON.stringify(editor.value)
const dirty=computed(()=>baseline.value!==''&&baseline.value!==fingerprint())
let pollTimer=null,epoch=0,runEpoch=0,destroyed=false,initialized=false,routeWrites=0,lastSeed='',routeSequence=0
async function api(path,options){
 if(scenario.value)path=path.replace(/^cases(?=[/?]|$)/,'scenario-cases').replace(/^runs(?=[/?]|$)/,'scenario-runs')
 const response=await fetch('api/api-testing/'+path,options)
 const body=await response.json().catch(()=>({}))
 if(!response.ok||body.error){
  const error=Error(body.error||'请求失败')
  error.notStarted=response.headers.get('X-Scenario-Submission')==='not-started'
  throw error
 }
 return body
}
const scope=()=>'?service='+encodeURIComponent(service.value)
const json=(method,body)=>({method,headers:{'Content-Type':'application/json'},body:JSON.stringify(body)})
function markClean(){baseline.value=fingerprint()}
async function leaveDraft(){if(props.embeddedHistory)return await canCloseHistory();if(busy.value)return false;return !dirty.value||await confirmAction('切换后当前未保存的测试草稿会丢失。','切换测试')}
function contextMessage(){if(props.embeddedHistory)return;const label=pageTitle.value;const query={...route.query};if(scenario.value)query.scope='scenario';else delete query.scope;delete query.case;delete query.suite;if(executionMode.value==='suite'&&suiteID.value)query.suite=suiteID.value;if(!historyView.value&&!(scenario.value&&result.value?.id))delete query.run;if(scenario.value&&result.value?.id)query.run=String(result.value.id);if(historyPage.value){query.view='history';query.source=selectedTab.value==='caseHistory'?'case':'manual'}else{delete query.view;delete query.source;}if(executionMode.value==='case'&&caseID.value)query.case=caseID.value;routeWrites++;router.replace({path:props.recordsOnly?'/test-cases':'/test-execution',query:{...query,service:service.value,...(props.recordsOnly?{tab:'records'}:{}),...(environment.value?{environment:environment.value}:{})}}).finally(()=>routeWrites--);document.title=label+(service.value?' · '+service.value:'');if(window.parent!==window){window.parent.postMessage({type:'context.update',service:service.value,environment:environment.value},location.origin);window.parent.postMessage({type:'workspace.label',label:document.title},location.origin)}}
async function loadScenarioContext(preferred){
 const token=++epoch,id=caseID.value,previous=context.value,selection=scenarioSelection.value;loading.value=true;contextError.value=''
 try{
  if(!id){context.value={environments:[],targets:[],variables:[],applications:[]};environment.value='';return}
  let data=await api('cases/'+id+'/context'),chosen=data.environments.some(e=>e.name===preferred)?preferred:(data.environments.find(e=>!e.protected)||data.environments[0])?.name||''
  if(chosen)data=await api('cases/'+id+'/context?environment='+encodeURIComponent(chosen))
  if(token!==epoch||caseID.value!==id||!scenario.value)return
  context.value={targets:[],variables:[],...data};environment.value=chosen
  cases.value=[...cases.value.filter(c=>c.id!==id),data.case];caseRevision.value=data.case.revision
  scenarioSelection.value=Object.fromEntries((data.applications||[]).map(app=>{
   const keep=previous.case?.id===id&&previous.environment===chosen&&app.targets?.some(t=>t.key===selection[app.service]&&previous.applications?.find(item=>item.service===app.service)?.targets?.some(old=>old.key===t.key&&old.fingerprint===t.fingerprint))
   if(!keep)delete scenarioValues.value[app.service]
   return [app.service,keep?selection[app.service]:app.targets?.length===1?app.targets[0].key:'']
  }))
  contextMessage()
 }catch(e){if(token===epoch){
  contextError.value=e.message
  if(previous.case?.id!==id||previous.environment!==preferred)context.value={environments:[],targets:[],variables:[],applications:[]}
  toast(e.message,'error')
 }}finally{if(token===epoch)loading.value=false}
}
async function loadContext(preferred){if(scenario.value)return loadScenarioContext(preferred);const token=++epoch,app=service.value,query='?service='+encodeURIComponent(app);loading.value=true;contextError.value='';try{let data=await api('context'+query+(preferred?'&environment='+encodeURIComponent(preferred):''));const chosen=data.environments.some(e=>e.name===preferred)?preferred:(data.environments.find(e=>!e.protected)||data.environments[0])?.name||'';if(chosen&&chosen!==preferred)data=await api('context'+query+'&environment='+encodeURIComponent(chosen));if(token!==epoch||service.value!==app)return;context.value=data;environment.value=chosen;target.value=route.query.bug?(data.targets.find(t=>t.key===route.query.target&&chosen===route.query.environment)?.key||(data.targets.length===1?data.targets[0].key:'')):(data.targets[0]?.key||'');contextMessage()}catch(e){if(token===epoch){contextError.value=e.message;context.value={environments:[],targets:[],variables:[],enabled:false};target.value='';toast(e.message,'error')}}finally{if(token===epoch)loading.value=false}}

async function loadCollections(){if(scenario.value){const data=await api('cases');if(!scenario.value)return;cases.value=data.cases;suites.value=[];historyRefresh.value++;if(caseID.value&&!busy.value)await loadScenarioContext(environment.value);return}const app=service.value,q=scope();const [c,sets]=await Promise.all([api('cases'+q),api('suites'+q)]);if(service.value===app){cases.value=c;suites.value=sets;historyRefresh.value++}}
function clearRequestLink(){if(props.embeddedHistory)return;const query={...route.query,service:service.value};for(const key of ['case','suite','snapshot','operation','work_item','run'])delete query[key];lastSeed=[service.value,undefined,undefined,undefined].join('|');routeWrites++;router.replace({query}).finally(()=>routeWrites--)}
async function changeService(value,confirmed=false){const previousTab=selectedTab.value;if(!confirmed&&!await leaveDraft())return;stopPolling();if(props.embeddedHistory){evidenceInput.value=null;evidenceState.value={dirty:false,busy:false}}epoch++;service.value=value||'';scenario.value=!value;if(scenario.value){executionMode.value='case';selectedTab.value=props.recordsOnly?'caseHistory':'request'}if(props.recordsOnly)emit('service-change',value);historyView.value=false;result.value=null;caseID.value=null;suiteID.value=null;documentID.value=0;documentOrigin.value=null;executionMode.value=scenario.value?'case':'manual';editor.value=requestDraft(emptyRequest());name.value='未命名测试';selectedTab.value=props.recordsOnly?'caseHistory':isHistoryTab(previousTab)?(scenario.value?'caseHistory':previousTab):'request';markClean();if(!confirmed)clearRequestLink();await loadContext();await loadCollections()}
async function changeEnvironment(value){if(busy.value)return;environment.value=value;historyView.value=false;result.value=null;await loadContext(value)}
async function selectCase(id){if(busy.value)return;const c=cases.value.find(v=>v.id===id);if(!c)return;caseID.value=c.id;caseRevision.value=c.revision;result.value=null;if(scenario.value)await loadScenarioContext(environment.value);else contextMessage()}
async function selectSuite(id){if(busy.value)return;suiteID.value=id;result.value=null;contextMessage()}
async function newCase(){if(!await leaveDraft())return;caseID.value=null;caseRevision.value=0;documentID.value=0;documentOrigin.value=null;name.value='未命名测试';editor.value=requestDraft(emptyRequest());result.value=null;markClean();clearRequestLink()}
function openSaveCase(){if(busy.value)return;try{const request=composeEditorRequest(editor.value);saveName.value=name.value==='未命名测试'?requestName(request):name.value;saveNameError.value='';saveOpen.value=true;nextTick(()=>focusControl(saveNameInput.value))}catch(e){focusControl(requestEditor.value,e.field);toast(e.message,'warning')}}
async function saveCase(){if(saving.value||busy.value)return false;if(!saveName.value.trim()){saveNameError.value='请填写用例名称';focusControl(saveNameInput.value);return false}saving.value=true;try{const req=composeEditorRequest(editor.value);await api('cases'+scope(),json('POST',{id:0,name:saveName.value.trim(),revision:0,document_id:documentID.value,operation_id:documentOrigin.value?.operation_id||'',document_origin:documentOrigin.value,request:req}));await loadCollections();name.value=saveName.value.trim();markClean();saveOpen.value=false;toast('已保存为用例，可在测试用例中完善步骤','success')}catch(e){focusControl(requestEditor.value,e.field);toast(e.message,'error')}finally{saving.value=false}return false}
function openWorkspace(hash,plugin='api-center'){if(window.parent!==window)window.parent.postMessage({type:'workspace.open',plugin,hash},location.origin);else window.open((plugin==='api-center'?location.pathname:'/api/plugins/'+plugin+'/ui')+hash,'_blank','noopener')}
function openCaseList(){
 const regression=regressionQuery(route.query.bug,environment.value||route.query.environment,scenario.value?'':target.value)
 const query={...regression,...(scenario.value?{scope:'scenario'}:{service:service.value}),...(executionMode.value==='suite'?{tab:'suites'}:{})}
 openWorkspace('#/test-cases?'+new URLSearchParams(query))
}
function configureEnvironment(){openWorkspace('#/svc/'+encodeURIComponent(service.value)+'/environment','deploy')}
function resolveBlocker(){if(blocker.value?.action==='environment')configureEnvironment();else if(blocker.value?.action==='refresh')loadContext(environment.value);else if(admin.value)openProfile()}
function chooseView(tab){if(busy.value||historyView.value)return;selectedTab.value=tab;contextMessage()}


function openDelivery(){const hash='#/orchestration?run='+result.value.delivery_run_id;if(window.parent!==window)window.parent.postMessage({type:'workspace.open',plugin:'deploy',hash},location.origin);else window.open('/api/plugins/deploy/ui'+hash,'_blank','noopener')}
function stopPolling(){clearTimeout(pollTimer);pollTimer=null;runEpoch++}
async function readRun(id){pendingRunID.value=id;pollError.value=false;const currentService=service.value,token=runEpoch;try{const data=await api('runs/'+id+scope());if(destroyed||currentService!==service.value||token!==runEpoch)return;const oldID=result.value?.id,oldStatus=result.value?.status;result.value=data;if(oldID!==data.id)unitFilter.value=null;if(oldID!==data.id||(oldStatus!==data.status&&!running(data.status))){const firstFailure=runSummary(data).firstFailure;openSteps.value=firstFailure>=0&&!canSummarize.value?[firstFailure]:[]}if(running(data.status))pollTimer=setTimeout(()=>readRun(id),600);else{starting.value=false;await loadCollections()}}catch(e){if(destroyed||currentService!==service.value||token!==runEpoch)return;pollError.value=true;toast(e.message+'；不会重新发送测试请求，可从测试记录继续核对。','error');starting.value=false}}
async function send(){if(busy.value)return;
 if(scenario.value){if(runBlocker.value){toast(runBlocker.value,'warning');return}const input={bug_id:Number(route.query.bug)||0,request_id:randomUUID(),environment:environment.value,case_id:caseID.value,case_revision:context.value.case.revision,targets:scenarioTargets(context.value,scenarioSelection.value,scenarioValues.value)};if(context.value.protected){pendingInput.value=input;reason.value='';protectedOpen.value=true;return}await execute(input);return}
 if(runBlocker.value){toast(runBlocker.value,'warning');return;}try{const c=executionMode.value==='case'?selectedCase.value:null,group=executionMode.value==='suite'?selectedSuite.value:null;if(executionMode.value==='case'&&!c)throw Error('请选择已保存用例');if(executionMode.value==='suite'&&(!group||executionPlan.value.missing||executionPlan.value.units>20||executionPlan.value.steps>100))throw Error('请刷新测试集并核对有效用例；单次最多 20 个数据组合、100 步');const input={bug_id:Number(route.query.bug)||0,request_id:randomUUID(),name:group?.name||c?.name||requestName(editor.value.request),environment:environment.value,target_key:target.value,target_fingerprint:targetInfo.value.fingerprint,document_origin:c||group?undefined:documentOrigin.value,document_id:c?.document_id||documentID.value,case_id:c?.id||0,case_revision:c?.revision||0,suite_id:group?.id||0,suite_revision:group?.revision||0,case_revisions:group?executionPlan.value.revisions:undefined,request:c||group?undefined:composeEditorRequest(editor.value)};if(currentEnv.value?.protected){pendingInput.value=input;reason.value='';protectedOpen.value=true;return}await execute(input)}catch(e){focusControl(requestEditor.value,e.field);toast(e.message,'error')}}
function syncReportRoute(id){if(props.embeddedHistory)return;const query={...route.query};if(id)query.run=String(id);else delete query.run;routeWrites++;router.replace({query}).finally(()=>routeWrites--)}
async function execute(input){
 if(starting.value)return
 historyView.value=false;starting.value=true;stopPolling()
 let run
 try{
  run=await api('runs'+scope(),json('POST',input))
  if(!run?.id)throw Error('未取得执行回执')
 }
 catch(e){
  if(scenario.value)uncertainScenario.value=!e.notStarted
  if(e.notStarted){protectedOpen.value=false;pendingInput.value=null;await loadContext(environment.value)}
  toast(e.message+(e.notStarted?'':'；请先核对执行记录，勿重复发送。'),'error');return
 }finally{starting.value=false}
 result.value=run
 if(scenario.value)scenarioValues.value=Object.create(null)
 syncReportRoute(run.id);selectedTab.value=props.recordsOnly?'report':'request';protectedOpen.value=false;pendingInput.value=null
 await readRun(run.id)
}
async function confirmProtected(){if(!reason.value.trim()||!pendingInput.value)return;await execute({...pendingInput.value,confirm_protected:true,reason:reason.value})}
async function stop(){if(!result.value)return;stopPolling();try{await api('runs/'+result.value.id+'/stop'+scope(),{method:'POST'});toast('已请求停止执行；已到达业务接口的操作不会被回滚','info');await readRun(result.value.id)}catch(e){toast(e.message,'error')}}
async function showRun(record){if(busy.value&&record.id!==result.value?.id)return;const from=selectedTab.value;stopPolling();result.value=null;historyView.value=true;await readRun(record.id);reportReturn.value=reportReturnTab(from,result.value,props.recordsOnly);if(result.value?.id===record.id)syncReportRoute(record.id)}
function returnToEditor(){if(active.value)return;stopPolling();historyView.value=false;result.value=null;selectedTab.value=reportReturn.value;syncReportRoute(null);contextMessage()}

const profileEditor=ref(null)
const profileScope=ref(''),profileContext=ref({}),profileSuites=ref([])
let profileRequest=0
async function openProfile(app){
 const scenarioApp=scenario.value?app:null,name=scenarioApp?.service||service.value,env=environment.value,generation=++profileRequest,viewEpoch=epoch
 if(!name||!env||!admin.value)return
 const q='?'+new URLSearchParams({service:name,environment:env})
 try{
  const [data,sets]=await Promise.all([api('profile'+q),scenarioApp?api('suites'+q):Promise.resolve({suites:suites.value})])
  if(generation!==profileRequest||epoch!==viewEpoch||environment.value!==env)return
  profileScope.value=q;profileContext.value=scenarioApp||context.value;profileSuites.value=sets.suites||[]
  profile.value=data;profileOpen.value=true
 }catch(e){toast(e.message,'error')}
}
async function saveProfile(){if(profileSaving.value)return;profileSaving.value=true;try{if(!profileEditor.value?.flush())return;await api('profile'+profileScope.value,json('PUT',profile.value));profileOpen.value=false;await loadContext(environment.value);toast('连接与认证已保存，该应用环境下的测试共用','success')}catch(e){toast(e.message,'error')}finally{profileSaving.value=false}}
function exportReport(){if(!result.value)return;const url=URL.createObjectURL(new Blob([JSON.stringify(result.value,null,2)],{type:'application/json'}));const a=document.createElement('a');a.href=url;a.download='api-test-'+result.value.id+'.json';a.click();setTimeout(()=>URL.revokeObjectURL(url),1000)}
function copyTrace(){return copyText(result.value.result.trace_id,{successMessage:'请求标识已复制',failureMessage:'请手动复制请求标识'})}
function stepLogs(step){const run={...result.value,service:step.service||result.value.service,environment:step.environment||result.value.environment,result:step.result},hash=logTarget(run);if(window.parent!==window){const q=new URL(hash.slice(1),'https://workspace.invalid').searchParams;window.parent.postMessage({type:'workspace.open',plugin:'logs',hash,context:{service:run.service,environment:run.environment,range:[Number(q.get('from')),Number(q.get('to'))]}},location.origin)}else window.open('/api/plugins/logs/ui'+hash,'_blank','noopener')}
function openLogs(){const hash=logTarget(result.value);if(window.parent!==window){const q=new URL(hash.slice(1),'https://workspace.invalid').searchParams;window.parent.postMessage({type:'workspace.open',plugin:'logs',hash,context:{service:result.value.service,environment:result.value.environment,range:[Number(q.get('from')),Number(q.get('to'))]}},location.origin)}else window.open('/api/plugins/logs/ui'+hash,'_blank','noopener')}
function openTrace(){if(window.parent!==window){window.parent.postMessage({type:'workspace.open',plugin:'monitor',hash:'#/trace?trace='+encodeURIComponent(result.value.result.trace_id),context:{service:result.value.service,environment:result.value.environment}},location.origin)}else window.open('/api/plugins/monitor/ui#/trace?trace='+encodeURIComponent(result.value.result.trace_id),'_blank','noopener')}
watch([dirty,busy,profileOpen,profileSaving,saveOpen,evidenceState],()=>{if(props.embeddedHistory){emit('history-state',{dirty:evidenceState.value.dirty,busy:evidenceState.value.busy});return}if(window.parent!==window)window.parent.postMessage({type:'workspace.dirty',dirty:dirty.value||profileOpen.value||saveOpen.value||evidenceState.value.dirty,busy:busy.value||profileSaving.value||evidenceState.value.busy},location.origin)})
watch(pageTitle,()=>{if(initialized)contextMessage()})
onMounted(async()=>{try{const initialQuery={...route.query};const [s,u]=await Promise.all([fetch('api/services').then(r=>r.json()),fetch('/api/me').then(r=>r.json())]);services.value=s;me.value=u;service.value=s.some(v=>v.name===(initialQuery.service||props.recordService))?(initialQuery.service||props.recordService):'';if(scenario.value){executionMode.value='case';if(selectedTab.value==='manualHistory')selectedTab.value='caseHistory';if(initialQuery.case)caseID.value=Number(initialQuery.case);await loadCollections();if(caseID.value)await loadScenarioContext(initialQuery.environment);if(initialQuery.run)await showRun({id:Number(initialQuery.run)})}else if(service.value){await loadContext(initialQuery.environment);await loadCollections();if(initialQuery.case){caseID.value=Number(initialQuery.case);executionMode.value='case'}if(initialQuery.suite){suiteID.value=Number(initialQuery.suite);executionMode.value='suite'}if(!props.recordsOnly&&initialQuery.snapshot&&initialQuery.operation){const d=await fetch('api/api-documents/'+encodeURIComponent(initialQuery.snapshot)+scope()).then(async r=>{const raw=await r.text(),b=JSON.parse(raw);if(!r.ok)throw Error(b.error);b.document=parseDocumentText(documentTextFromResponse(raw));return b});const o=d.operations.find(o=>o.id===initialQuery.operation);if(o){const seed=operationDraft(o,d.document);editor.value=requestDraft(seed.request,{pathValues:seed.pathValues,queryRows:seed.query});name.value=o.summary||o.path;documentID.value=d.id;documentOrigin.value=testDocumentOrigin(d,o,initialQuery.work_item)}}if(initialQuery.run){const id=Number(initialQuery.run);if(Number.isSafeInteger(id)&&id>0)await showRun({id})}}lastSeed=[service.value,initialQuery.snapshot,initialQuery.operation,initialQuery.work_item].join('|');markClean();initialized=true;contextMessage();if(window.parent!==window)window.parent.postMessage({type:'context.visibility',service:false,environment:false},location.origin)}catch(e){toast(e.message,'error')}})
watch(()=>[route.query.service,route.query.environment,route.query.case,route.query.suite,route.query.snapshot,route.query.operation,route.query.work_item,route.query.run,route.query.view,route.query.source,route.query.scope],async()=>{
 if(!initialized||routeWrites||props.recordsOnly)return
 const q={...route.query};if((q.scope==='scenario')!==scenario.value){if(!await leaveDraft()){contextMessage();return}scenario.value=q.scope==='scenario';service.value=scenario.value?'':String(q.service||'');caseID.value=q.case?Number(q.case):null;executionMode.value=scenario.value||q.case?'case':'manual';result.value=null;historyView.value=false;selectedTab.value=initialConsoleTab(q);await loadCollections();await loadContext(q.environment);if(q.run)await showRun({id:Number(q.run)});return}
 const sequence=++routeSequence,app=q.service||service.value,seed=[app,q.snapshot,q.operation,q.work_item].join('|')
 const modeRemoved=!q.case&&!q.suite&&!q.run&&executionMode.value!=='manual'
 const viewChange=!q.run&&initialConsoleTab(q)!==selectedTab.value,appChange=app!==service.value,envChange=q.environment&&q.environment!==environment.value,caseChange=q.case&&(Number(q.case)!==caseID.value||executionMode.value!=='case'),suiteChange=q.suite&&(Number(q.suite)!==suiteID.value||executionMode.value!=='suite'),docChange=q.snapshot&&q.operation&&seed!==lastSeed,runChange=q.run&&(Number(q.run)!==result.value?.id||!historyView.value),runRemoved=!q.run&&historyView.value
 if(!appChange&&!envChange&&!caseChange&&!suiteChange&&!docChange&&!runChange&&!runRemoved&&!viewChange&&!modeRemoved)return
 if((appChange||envChange||caseChange||suiteChange||docChange||modeRemoved)&&!await leaveDraft()){contextMessage();return}
 if(runRemoved&&busy.value){syncReportRoute(result.value?.id);return}
 try{
  if(modeRemoved){executionMode.value='manual';caseID.value=null;suiteID.value=null;result.value=null}
  if(runRemoved)returnToEditor()
  if(viewChange&&!busy.value)selectedTab.value=initialConsoleTab(q)
  if(appChange){if(!services.value.some(s=>s.name===app))throw Error('应用不存在');await changeService(app,true)}
  if(envChange)await changeEnvironment(q.environment)
  if(sequence!==routeSequence||destroyed)return
  if(runChange){const id=Number(q.run);if(!Number.isSafeInteger(id)||id<=0)throw Error('执行记录编号无效');await showRun({id})}
  else if(caseChange){await loadCollections();if(!cases.value.some(c=>c.id===Number(q.case)))throw Error('用例不存在或无权访问');executionMode.value='case';await selectCase(Number(q.case))}
  else if(suiteChange){await loadCollections();if(!suites.value.some(s=>s.id===Number(q.suite)))throw Error('测试集不存在或无权访问');executionMode.value='suite';await selectSuite(Number(q.suite))}
  else if(docChange){const r=await fetch('api/api-documents/'+encodeURIComponent(q.snapshot)+scope()),raw=await r.text(),d=JSON.parse(raw);if(r.ok)d.document=parseDocumentText(documentTextFromResponse(raw));if(!r.ok)throw Error(d.error);if(sequence!==routeSequence||destroyed)return;const operation=d.operations.find(o=>o.id===q.operation);if(!operation)throw Error('文档接口不存在');const seedDraft=operationDraft(operation,d.document);executionMode.value='manual';caseID.value=null;suiteID.value=null;selectedTab.value='request';documentID.value=d.id;documentOrigin.value=testDocumentOrigin(d,operation,q.work_item);editor.value=requestDraft(seedDraft.request,{pathValues:seedDraft.pathValues,queryRows:seedDraft.query});name.value=operation.summary||operation.path;lastSeed=seed;result.value=null;markClean()}
 }catch(e){toast(e.message,'error')}
})
async function canCloseHistory(){return !evidenceState.value.busy&&(!evidenceState.value.dirty||await confirmAction('当前报告关联说明尚未保存，确认放弃改动？','关闭执行记录'))}
defineExpose({canCloseHistory})
onBeforeUnmount(()=>{destroyed=true;stopPolling()})
async function locateFailure(){const i=summary.value?.firstFailure;if(i<0)return;unitFilter.value=null;openSteps.value=[i];await nextTick();(stepPanels[i]?.$el||stepPanels[i])?.scrollIntoView({block:'nearest',behavior:'smooth'})}
async function addResponseAssertion(assertion){if(busy.value||historyView.value||executionMode.value!=='manual')return;if(editor.value.request.assertions.length>=30)return toast('每步最多 30 条断言','warning');await requestEditor.value?.addAssertion(assertion);toast('断言已加入请求草稿，下次发送时验证','success')}
function editReportField(field,index,kind){
 if(active.value||!result.value?.case_id||result.value?.units?.length>1)return
 const hash='#/test-cases?'+new URLSearchParams({...(scenario.value?{scope:'scenario'}:{service:service.value}),case:String(result.value.case_id),seed_run:String(result.value.id),seed_step:String(index),seed_kind:kind,seed_path:field.path,...(field.event?{seed_event:field.event,seed_select:field.select}:{}),...(kind==='extraction'?{seed_name:field.name}:{})})
 if(window.parent!==window)window.parent.postMessage({type:'workspace.open',plugin:'api-center',hash},location.origin);else window.open(location.pathname+hash,'_blank','noopener')
}
const variableLabel=key=>'{{var.'+key+'}}'

import OptionPicker from '../shared/components/OptionPicker.vue'

import {PlusIcon as IconPlus,MinusIcon as IconMinus} from '@lucide/vue'

import {confirmAction} from '../shared/shadcnFeedback.js'

import {ref as _viewRef} from 'vue'
const _view1=_viewRef([])
const snapshotData=computed(()=>{
 const text=result.value?.case_snapshot?.test_data
 if(!text) return ''
 try {return stringifyLossless(parseLossless(text),null,2)} catch {return text}
})
watch(()=>result.value?.id,()=>{issuesOnly.value=false;reportCanvas.value=false;matrixView.value=true;expandedGroups.value=[]})
watch(unitFilter,()=>{issuesOnly.value=false;expandedGroups.value=[]})
const _view3=_viewRef("response")
const _view4=_viewRef([])
const _view5=_viewRef([])

import {focusControl} from '../shared/focusControl.js'


import {Accordion,AccordionContent,AccordionItem,AccordionTrigger,Badge,Button,Dialog,DialogContent,DialogDescription,DialogFooter,DialogHeader,DialogTitle,DropdownMenu,DropdownMenuContent,DropdownMenuItem,DropdownMenuTrigger,Empty,EmptyContent,EmptyDescription,EmptyHeader,EmptyTitle,Field,FieldDescription,FieldError,FieldLabel,Input,Spinner,Switch,Table,TableBody,TableCell,TableHead,TableHeader,TableRow,Tabs,TabsContent,TabsList,TabsTrigger,Textarea,Tooltip,TooltipContent,TooltipTrigger} from '../shared/shadcn-ui.js'

const _suiteExpanded=ref([])
watch(()=>selectedSuite.value?.id,()=>_suiteExpanded.value=[])
const rpcResult=computed(()=>result.value?.mode==='dubbo'||result.value?.result?.protocol==='dubbo')
</script>
<template><main v-bind="$attrs" class="api-testing"><PageSurface :fill="!service&&!scenario"><PageHeader v-if="!props.embeddedHistory" :title="pageTitle" help="调试复用应用环境地址和认证。保存为用例后可重复执行；用例和测试集从各自列表发起。请求不自动重试，测试结果不代表发布或运行健康。"><template #actions><template v-if="historyView"><Button @click="returnToEditor" variant="outline" size="default" type="button" :disabled="(active)">{{reportReturn==='caseHistory'?'返回用例执行记录':reportReturn==='manualHistory'?'返回调试历史':'返回调试'}}</Button></template><template v-else-if="historyPage"><OptionPicker :model-value="service" @update:model-value="changeService" :disabled="busy" placeholder="选择应用" all-label="业务场景（可跨应用）" aria-label="记录所属应用" style="width:220px" :options="services.map(applicationOption)"/><Button v-if="props.recordsOnly" @click="emit('back')" variant="outline" size="default" type="button">返回测试用例</Button><Button v-else @click="chooseView('request')" variant="outline" size="default" type="button">{{executionMode==='manual'?'返回调试':'返回执行确认'}}</Button></template><template v-else><Button v-if="executionMode!=='manual'" @click="openCaseList" variant="outline" size="default" type="button" :disabled="(busy)">{{executionMode==='suite'?'返回测试集':'返回测试用例'}}</Button><Button v-else @click="openCaseList" variant="outline" size="default" type="button" :disabled="(busy)">测试用例</Button><DropdownMenu :disabled="busy"><DropdownMenuTrigger as-child><Button variant="outline" size="default" type="button" :disabled="(busy)">测试记录</Button></DropdownMenuTrigger><DropdownMenuContent align="end"><DropdownMenuItem v-if="!scenario" @select="chooseView('manualHistory')">调试历史</DropdownMenuItem><DropdownMenuItem @select="chooseView('caseHistory')">用例执行记录</DropdownMenuItem></DropdownMenuContent></DropdownMenu></template></template></PageHeader><TestOriginLinks v-if="!historyPage" :origin="result?result.document_origin:executionMode==='case'?selectedCase?.document_origin:executionMode==='manual'?documentOrigin:null"/><div v-if="props.embeddedHistory" class="mb-4 flex min-w-0 flex-wrap items-center gap-3"><Button v-if="historyView" variant="outline" @click="returnToEditor" :disabled="active">返回用例执行记录</Button><OptionPicker v-else :model-value="service" @update:model-value="changeService" :disabled="busy" placeholder="选择应用" all-label="业务场景（可跨应用）" aria-label="记录所属应用" class="w-56 max-w-full" :options="services.map(applicationOption)"/></div><div v-if="editorPage&&route.query.bug" class="regression-context"><Badge :variant="(&quot;blue&quot;)==='red'?'destructive':'secondary'">回归 Bug #{{route.query.bug}}</Badge><span>执行结束后关联本次结果，Bug 状态由人工验证。</span><Badge v-if="route.query.evidence_revision&&selectedCase&&Number(route.query.evidence_revision)!==selectedCase.revision" :variant="(&quot;orange&quot;)==='red'?'destructive':'secondary'">原证据 v{{route.query.evidence_revision}}；将使用当前用例 v{{selectedCase.revision}}</Badge><Badge v-if="route.query.evidence_suite_revision&&selectedSuite&&Number(route.query.evidence_suite_revision)!==selectedSuite.revision" :variant="(&quot;orange&quot;)==='red'?'destructive':'secondary'">原测试集 v{{route.query.evidence_suite_revision}}；将使用当前测试集 v{{selectedSuite.revision}}</Badge></div><ScenarioRunSetup v-if="editorPage&&scenario" :key="[caseID,environment,context.case?.revision].join('|')" :admin="admin" :context="context" :cases="cases" :caseID="caseID" :environment="environment" :selection="scenarioSelection" :values="scenarioValues" :blocker="runBlocker" :loading="loading" :busy="busy" :starting="starting" :active="active" :uncertain="uncertainScenario" @case="selectCase" @environment="changeEnvironment" @target="selectScenarioTarget" @parameters="(service,values)=>scenarioValues[service]=values" @configure="app=>openProfile(app)" @refresh="loadContext(environment)" @send="send" @stop="stop" @history="chooseView('caseHistory')"/>
<div v-if="editorPage&&!scenario" class="execution-context"><fieldset class="target-form min-w-0" ><Field><FieldLabel>应用</FieldLabel><OptionPicker :model-value="service" @update:model-value="changeService" :disabled="busy" placeholder="选择应用" aria-label="测试应用" class="min-w-36" :options="services.map(applicationOption)"/></Field><Field><FieldLabel>环境</FieldLabel><OptionPicker :model-value="environment" @update:model-value="changeEnvironment" :disabled="busy||!service" placeholder="选择环境" aria-label="测试环境" class="min-w-36" :options="context.environments.map(e=>({value:e.name,label:e.display_name||e.name}))"/></Field><Field><FieldLabel>目标</FieldLabel><OptionPicker v-model="target" :disabled="busy||!service||!environment" placeholder="环境入口或已绑定机器" aria-label="测试目标" class="min-w-36" :options="targetChoices.map(t=>({value:t.key,label:t.label}))"/></Field><div class="context-actions"><DropdownMenu :disabled="busy||!service"><DropdownMenuTrigger as-child><Button aria-label="环境与认证设置" variant="outline" size="default" type="button" :disabled="(busy||!service)">设置</Button></DropdownMenuTrigger><DropdownMenuContent align="end"><DropdownMenuItem @select="loadContext(environment)" :disabled="loading">刷新目标</DropdownMenuItem><DropdownMenuItem v-if="admin" @select="openProfile" :disabled="!environment">连接与认证</DropdownMenuItem><DropdownMenuItem @select="configureEnvironment">应用环境配置</DropdownMenuItem></DropdownMenuContent></DropdownMenu><Badge v-if="currentEnv?.protected" :variant="(&quot;orange&quot;)==='red'?'destructive':'secondary'">受保护环境</Badge><HelpTip v-if="targetInfo" :text="targetInfo.base_url+'；制品 #'+(targetInfo.artifact_id||'未记录')+'。地址来自配置，不代表目标在线。'"/></div></fieldset><div v-if="blocker&&service" role="status" class="context-feedback"><span>{{blocker.message}}</span><Button v-if="blocker.action&&(admin||blocker.action!=='profile')" @click="resolveBlocker" variant="ghost" size="default" type="button" :disabled="(busy)">{{blocker.action==='environment'?'配置应用环境':blocker.action==='refresh'?'重新加载':'配置连接'}}</Button><span v-else-if="blocker.action==='profile'">请联系管理员配置</span></div></div><Empty v-if="!service&&!scenario" class="console-empty"><EmptyHeader><EmptyTitle>选择应用开始调试</EmptyTitle><EmptyDescription>环境与目标将沿用该应用的配置。</EmptyDescription></EmptyHeader></Empty><template v-else><div v-if="!scenario" v-show="editorPage" class="request-workspace"><template v-if="executionMode==='suite'"><div class="case-toolbar"><strong class="execution-name">{{selectedSuite?.name||'测试集不存在或无权访问'}}</strong><Button @click="loadCollections" variant="outline" size="default" type="button" :disabled="(busy)">刷新用例版本</Button><Button v-if="!active" @click="send" variant="default" size="default" type="button" :disabled="(!!runBlocker)||(starting)"><Spinner v-if="starting"/>执行测试集</Button><Button v-else @click="stop" class="text-destructive" :variant="'destructive'" size="default" type="button">停止</Button></div><div v-if="runBlocker&&!blocker" role="status" class="context-feedback">{{runBlocker}}</div><div v-if="selectedSuite" class="case-toolbar"><Badge variant="secondary">v{{selectedSuite.revision}} · {{selectedSuite.case_ids.length}} 个用例 · {{executionPlan.units}} 个数据组合 · {{executionPlan.steps}} 步</Badge><HelpTip text="执行以下用例的当前保存版本。每个用例的数据组分别执行；步骤变量互相隔离，任一组合未通过即停止。不会自动重试。"/></div><div v-if="selectedSuite" class="min-w-0 max-w-full"><div class="max-w-full overflow-auto rounded-lg border" :style="{maxHeight:({x:650}).y?({x:650}).y+'px':undefined}"><Table class="table-fixed min-w-[var(--table-min-width)]" :style="{'--table-min-width':(({x:650}).x||({x:650}).minWidth||470)+'px'}"><TableHeader><TableRow><TableHead class="w-16">预览</TableHead><TableHead :style="{width:(70)+'px'}">顺序</TableHead><TableHead>用例</TableHead><TableHead :style="{width:(90)+'px'}">版本</TableHead><TableHead :style="{width:(160)+'px'}">数据组 / 步骤</TableHead></TableRow></TableHeader><TableBody><template v-for="(record,rowIndex) in (executionPlan.selected.map((c,i)=>({...c,missing:!c,id:selectedSuite.case_ids[i]}))||[])" :key="typeof (&quot;id&quot;)==='function'?(&quot;id&quot;)(record):record[&quot;id&quot;]??rowIndex"><TableRow><TableCell><Button variant="ghost" size="icon-xs" :aria-label="_suiteExpanded.includes(record.id)?'收起用例预览':'预览用例数据'" @click="_suiteExpanded=_suiteExpanded.includes(record.id)?_suiteExpanded.filter(id=>id!==record.id):[..._suiteExpanded,record.id]">{{_suiteExpanded.includes(record.id)?'−':'+'}}</Button></TableCell><TableCell class="align-top"><div class="min-w-0 break-words" :class="{truncate:!!(false)}"><template v-for="{rowIndex} in [{record,rowIndex}]">{{rowIndex+1}}</template></div></TableCell><TableCell class="align-top"><div class="min-w-0 break-words" :class="{truncate:!!(false)}"><template v-for="{record} in [{record,rowIndex}]">TC-{{record.id}} · {{record.name||'不可访问，请检查测试集'}}</template></div></TableCell><TableCell class="align-top"><div class="min-w-0 break-words" :class="{truncate:!!(false)}"><template v-for="{record} in [{record,rowIndex}]">v{{record.revision||'—'}}</template></div></TableCell><TableCell class="align-top"><div class="min-w-0 break-words" :class="{truncate:!!(false)}"><template v-for="{record} in [{record,rowIndex}]">{{Math.max(1,record.data_rows?.length||0)}} 组 · {{record.steps?.length||1}} 步</template></div></TableCell></TableRow><TableRow v-if="(_suiteExpanded||[]).includes(record[&quot;id&quot;])"><TableCell :colspan="5"><dl class="grid min-w-0 gap-4 sm:grid-cols-2"><div class="min-w-0 space-y-1"><dt class="text-sm text-muted-foreground">前置条件</dt><dd class="min-w-0 break-words">{{record.preconditions||'未填写'}}</dd></div><div class="min-w-0 space-y-1"><dt class="text-sm text-muted-foreground">测试数据说明</dt><dd class="min-w-0 break-words">{{record.test_data||'未填写'}}</dd></div></dl><DataSetEditor v-if="record.data_rows?.length" :model-value="record.data_rows" readonly/></TableCell></TableRow></template><TableRow v-if="!(executionPlan.selected.map((c,i)=>({...c,missing:!c,id:selectedSuite.case_ids[i]}))||[]).length"><TableCell :colspan="4"><Empty><EmptyHeader><EmptyDescription>暂无数据</EmptyDescription></EmptyHeader></Empty></TableCell></TableRow></TableBody></Table></div></div></template><template v-else-if="executionMode==='case'"><div class="case-toolbar"><strong class="execution-name">{{selectedCase?.name||'用例不存在或无权访问'}}</strong><Button v-if="scenario&&uncertainScenario" variant="outline" @click="chooseView('caseHistory')">核对执行记录</Button><Badge v-if="selectedCase" variant="secondary">v{{selectedCase.revision}} · {{selectedCase.steps?.length||1}} 步 · {{Math.max(1,selectedCase.data_rows?.length||0)}} 组数据</Badge><Button v-if="!active" @click="send" variant="default" size="default" type="button" :disabled="(!!runBlocker)||(starting)"><Spinner v-if="starting"/>执行用例</Button><Button v-else @click="stop" class="text-destructive" :variant="'destructive'" size="default" type="button">停止</Button></div><div v-if="runBlocker&&!blocker" role="status" class="context-feedback">{{runBlocker}}</div><dl v-if="selectedCase" class="grid min-w-0 gap-4 sm:grid-cols-2"><div class="min-w-0 space-y-1"><dt class="text-sm text-muted-foreground">前置条件</dt><dd class="min-w-0 break-words">{{selectedCase.preconditions||'未填写'}}</dd></div><div class="min-w-0 space-y-1"><dt class="text-sm text-muted-foreground">测试数据</dt><dd class="min-w-0 break-words">{{selectedCase.test_data||'未填写'}}</dd></div></dl><Accordion v-if="selectedCase?.data_rows?.length" class="data-preview" type="multiple" :model-value="(_view1||[]).map(String)" @update:model-value="_view1=$event"><AccordionItem :value="String(&quot;data-preview&quot;)"><AccordionTrigger>详细设置</AccordionTrigger><AccordionContent force-mount v-show="!(!(_view1||[]).map(String).includes(String(&quot;data-preview&quot;)))"><DataSetEditor :model-value="selectedCase.data_rows" readonly/></AccordionContent></AccordionItem></Accordion><div v-if="selectedCase" class="min-w-0 max-w-full"><div class="max-w-full overflow-auto rounded-lg border" :style="{maxHeight:({}).y?({}).y+'px':undefined}"><Table class="table-fixed min-w-[var(--table-min-width)]" :style="{'--table-min-width':(({}).x||({}).minWidth||750)+'px'}"><TableHeader><TableRow><TableHead>步骤</TableHead><TableHead>操作</TableHead><TableHead>请求</TableHead><TableHead>预期结果</TableHead><TableHead>响应提取</TableHead></TableRow></TableHeader><TableBody><template v-for="(record,rowIndex) in (selectedCase.steps||[{name:selectedCase.name,request:selectedCase.request}]||[])" :key="typeof ('id')==='function'?('id')(record):record['id']??rowIndex"><TableRow><TableCell class="align-top"><div class="min-w-0 break-words" :class="{truncate:!!(false)}"><template v-for="{record,rowIndex} in [{record,rowIndex}]">{{rowIndex+1}}. {{record.name}}</template></div></TableCell><TableCell class="align-top"><div class="min-w-0 break-words" :class="{truncate:!!(false)}">{{record["action"]}}</div></TableCell><TableCell class="align-top"><div class="min-w-0 break-words" :class="{truncate:!!(false)}"><template v-for="{record} in [{record,rowIndex}]"><Badge v-if="record.service" variant="outline">{{record.service}}</Badge> {{record.kind&&!['http','dubbo'].includes(record.kind)?({condition:'条件判断',parallel:'并行开始',join:'汇合'})[record.kind]:(record.request.mode==='dubbo'?'DUBBO '+record.request.rpc?.interface+'#'+record.request.rpc?.method:record.request.method+' '+record.request.path)}}</template></div></TableCell><TableCell class="align-top"><div class="min-w-0 break-words" :class="{truncate:!!(false)}">{{record["expected"]}}</div></TableCell><TableCell class="align-top"><div class="min-w-0 break-words" :class="{truncate:!!(false)}"><template v-for="{record} in [{record,rowIndex}]">{{(record.extractions||[]).map(e=>e.name).join('、')||'—'}}</template></div></TableCell></TableRow></template><TableRow v-if="!(selectedCase.steps||[{name:selectedCase.name,request:selectedCase.request}]||[]).length"><TableCell :colspan="5"><Empty><EmptyHeader><EmptyDescription>暂无数据</EmptyDescription></EmptyHeader></Empty></TableCell></TableRow></TableBody></Table></div></div></template><template v-else><RequestEditor ref="requestEditor" :editor="editor" :disabled="busy" :auth-mode="context.auth_mode"><template #actions><Tooltip><TooltipTrigger as-child><span><Button v-if="!active" @click="send" variant="default" size="default" type="button" :disabled="(!!runBlocker)||(starting)"><Spinner v-if="starting"/>发送请求</Button><Button v-else @click="stop" class="text-destructive" :variant="'destructive'" size="default" type="button">{{result?.mode==='sse'?'停止接收':'停止执行'}}</Button></span></TooltipTrigger><TooltipContent>{{runBlocker}}</TooltipContent></Tooltip></template><template #tools><Button @click="openSaveCase" variant="ghost" size="default" type="button" :disabled="(busy)">保存为用例</Button><DropdownMenu :disabled="busy"><DropdownMenuTrigger as-child><Button variant="ghost" size="default" type="button" :disabled="(busy)">更多</Button></DropdownMenuTrigger><DropdownMenuContent align="end"><DropdownMenuItem @select="newCase">清空请求</DropdownMenuItem></DropdownMenuContent></DropdownMenu></template></RequestEditor></template><BindingsSummary v-if="executionMode==='suite'&&!historyView" :bindings="selectedSuite?.bindings||[]" :cases="executionPlan.selected.filter(Boolean)"/></div><section v-if="(historyView||result)&&!historyPage" :class="{'report-only':historyView}" class="result-section"><div class="result-heading">
 <div class="min-w-0 flex-1 basis-72">
  <div class="flex flex-wrap items-baseline gap-x-3 gap-y-1">
   <h3 class="font-semibold [overflow-wrap:anywhere]">{{result?.name || (result ? '测试报告 #'+result.id : '测试结果')}}</h3>
   <Badge v-if="result" :data-status="result.status" :variant="result.status==='failed'?'destructive':'secondary'" class="report-status">{{statusLabel(result.status)}}</Badge>
  </div>
  <div v-if="result" class="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
   <span>报告 #{{result.id}}</span>
   <span v-if="result.suite_id">TS-{{result.suite_id}} · v{{result.suite_revision}}</span>
   <span v-if="result.case_id">TC-{{result.case_id}} · v{{result.case_revision}}</span>
   <span v-if="!result.case_id&&!result.suite_id&&result.source==='manual'">手动调试</span>
   <span v-if="result.started_at">{{reportTime(result.started_at)}}</span>
   <span v-if="result.mode==='sse'">已接收 {{result.result.events?.length||0}} 条事件</span>
   <Button v-if="result.delivery_run_id" @click="openDelivery" variant="link" size="sm">交付单 #{{result.delivery_run_id}}</Button>
  </div>
 </div>
 <div class="flex min-w-0 flex-wrap items-center gap-2">
  <Button v-if="historyView&&active" @click="stop" variant="destructive" size="sm">{{result?.mode==='sse'?'停止接收':'停止执行'}}</Button>
  <Button v-if="summary?.firstFailure>=0" @click="locateFailure" variant="default" size="sm">定位首个未通过步骤</Button>
  <Button v-if="summary?.firstFailure>=0&&result.steps[summary.firstFailure]?.result?.trace_id" @click="stepLogs(result.steps[summary.firstFailure])" variant="outline" size="sm">查询步骤日志</Button>
  <Button v-if="reviewCase" @click="openWorkspace(reviewCase.hash)" variant="outline" size="sm" title="打开该用例的当前版本；原报告保留执行时的快照">维护当前用例</Button>
  <Button v-if="pollError" @click="readRun(pendingRunID)" variant="outline" size="sm">继续核对</Button>
  <DropdownMenu v-if="result&&!active"><DropdownMenuTrigger as-child><Button variant="ghost" size="sm">更多操作</Button></DropdownMenuTrigger><DropdownMenuContent align="end"><DropdownMenuItem @select="linkBug">{{result.status==='failed'?'创建 / 关联 Bug':'关联 Bug'}}</DropdownMenuItem><DropdownMenuItem v-if="result.bug_id" @select="evidenceWorkspace('research','#/work/'+result.bug_id)">回归 Bug #{{result.bug_id}}</DropdownMenuItem><DropdownMenuItem @select="exportReport">导出报告</DropdownMenuItem></DropdownMenuContent></DropdownMenu>
 </div>
</div>
<div v-if="result?.bug_evidence_error" class="mb-3 flex flex-wrap items-center gap-2 text-sm text-destructive"><span>{{result.bug_evidence_error}}</span><Button :disabled="retryingLink" @click="retryRegression" variant="outline" size="sm">重试关联回归结果</Button></div>
<Empty v-if="!result"><EmptyHeader><EmptyDescription>{{historyView?(pollError?'报告读取失败，请重试':'正在读取测试报告'):'发送后查看响应、断言和事件；选择接口不会自动发请求'}}</EmptyDescription></EmptyHeader></Empty><template v-else>
<dl class="report-facts" aria-label="执行概况">
 <div v-if="summary.total"><dt>步骤通过</dt><dd>{{summary.passed}} / {{summary.total}} <small v-if="summary.skipped">{{summary.skipped}} 未执行</small></dd></div>
 <div><dt>断言通过</dt><dd :class="{'text-destructive':summary.failedChecks}">{{summary.checks ? (summary.checks-summary.failedChecks)+' / '+summary.checks : '暂无断言结果'}}</dd></div>
 <div v-if="result.environment"><dt>执行环境</dt><dd>{{result.environment}}</dd></div>
 <div v-if="result.duration_ms!=null&&!active"><dt>{{result.units?.some(unit=>unit.case_snapshot?.graph)?'累计请求耗时':'执行耗时'}}</dt><dd>{{result.duration_ms}} <small>ms</small></dd></div>
</dl>
<Accordion v-if="result.case_snapshot" :key="result.id" type="single" collapsible class="mb-2 border-b">
 <AccordionItem value="snapshot">
  <AccordionTrigger>执行时的用例信息</AccordionTrigger>
  <AccordionContent>
   <dl class="grid min-w-0 gap-4 sm:grid-cols-2">
    <div><dt class="text-muted-foreground">用例名称</dt><dd>{{result.case_snapshot.name}}</dd></div>
    <div><dt class="text-muted-foreground">模块</dt><dd>{{result.case_snapshot.module||'—'}}</dd></div>
    <div><dt class="text-muted-foreground">前置条件</dt><dd class="whitespace-pre-wrap [overflow-wrap:anywhere]">{{result.case_snapshot.preconditions||'未填写'}}</dd></div>
    <div class="min-w-0"><dt class="text-muted-foreground">测试数据</dt><pre v-if="snapshotData" class="mt-1">{{snapshotData}}</pre><dd v-else>未填写</dd></div>
   </dl>
  </AccordionContent>
 </AccordionItem>
</Accordion>
<AuthenticationSummary v-if="!result.scenario" :authentication="result.result?.authentication"/>
<BindingsSummary :bindings="result.bindings||[]" :cases="(result.units||[]).map(u=>u.case_snapshot)"/>
<template v-if="result.units?.length>1"><div class="min-w-0 max-w-full"><div class="max-w-full overflow-auto rounded-lg border" :style="{maxHeight:({x:650}).y?({x:650}).y+'px':undefined}"><Table class="table-fixed min-w-[var(--table-min-width)]" :style="{'--table-min-width':(({x:650}).x||({x:650}).minWidth||550)+'px'}"><TableHeader><TableRow><TableHead>用例 / 版本</TableHead><TableHead :style="{width:(160)+'px'}">数据组</TableHead><TableHead :style="{width:(130)+'px'}">结果</TableHead><TableHead :style="{width:(110)+'px'}">操作</TableHead></TableRow></TableHeader><TableBody><template v-for="(record,rowIndex) in (result.units||[])" :key="typeof ('id')==='function'?('id')(record):record['id']??rowIndex"><TableRow><TableCell class="align-top"><div class="min-w-0 break-words" :class="{truncate:!!(false)}"><template v-for="{record} in [{record,rowIndex}]">TC-{{record.case_snapshot.id}} · {{record.case_snapshot.name}} · v{{record.case_snapshot.revision}}</template></div></TableCell><TableCell class="align-top"><div class="min-w-0 break-words" :class="{truncate:!!(false)}">{{record["row_name"]}}</div></TableCell><TableCell class="align-top"><div class="min-w-0 break-words" :class="{truncate:!!(false)}"><template v-for="{record} in [{record,rowIndex}]"><Badge :variant="(record.status==='success'?'green':record.status==='failed'?'red':'orange')==='red'?'destructive':'secondary'">{{statusLabel(record.status)}}</Badge></template></div></TableCell><TableCell class="align-top"><div class="min-w-0 break-words" :class="{truncate:!!(false)}"><template v-for="{record,rowIndex} in [{record,rowIndex}]"><Button @click="unitFilter=rowIndex;openSteps=[result.steps.findIndex((s,i)=>i>=record.start&&i<record.end&&['failed','unknown','canceled'].includes(s.status))>=0?result.steps.findIndex((s,i)=>i>=record.start&&i<record.end&&['failed','unknown','canceled'].includes(s.status)):record.start]" variant="ghost" size="default" type="button">查看步骤</Button></template></div></TableCell></TableRow></template><TableRow v-if="!(result.units||[]).length"><TableCell :colspan="4"><Empty><EmptyHeader><EmptyDescription>暂无数据</EmptyDescription></EmptyHeader></Empty></TableCell></TableRow></TableBody></Table></div></div>
<div class="case-toolbar unit-filter"><OptionPicker v-model="unitFilter" placeholder="全部用例与数据组" aria-label="报告数据组筛选" style="width:min(420px,100%)" :options="result.units.map((u,i)=>({value:i,label:u.case_snapshot.name+' / '+u.row_name}))" all-label="不限"/><Button v-if="unitFilter!=null" @click="unitFilter=null" variant="ghost" size="default" type="button">查看全部步骤</Button></div></template>
<div v-if="summary.total" class="my-3 flex flex-wrap items-center gap-2">
 <div class="mr-auto flex flex-wrap items-baseline gap-x-3">
  <h4 class="font-semibold">执行步骤 <span class="ml-1 text-sm font-normal text-muted-foreground">{{issuesOnly?listedSteps.length+' / '+visibleSteps.length:visibleSteps.length}}</span></h4>
  <span v-if="sharedStepService" class="text-xs text-muted-foreground">{{sharedStepService}}</span>
 </div>
 <Button v-if="issueSteps.length||issuesOnly" :aria-pressed="issuesOnly" :variant="issuesOnly?'secondary':'outline'" size="sm" @click="issuesOnly=!issuesOnly">只看异常（{{issueSteps.length}}）</Button>
 <Button v-if="canSummarize||!matrixView" variant="outline" size="sm" @click="matrixView=!matrixView;expandedGroups=[];openSteps=[]">{{matrixView?'合并连续步骤':'查看步骤矩阵'}}</Button>
 <Button variant="outline" size="sm" :aria-expanded="reportCanvas" @click="reportCanvas=!reportCanvas">{{reportCanvas?'收起运行画布':'运行画布'}}</Button>
</div>
<p v-if="reportCanvas&&result.units?.length>1" class="mb-2 text-sm text-muted-foreground">当前画布：{{reportFlowUnit?.case_snapshot?.name}} / {{reportFlowUnit?.row_name}}</p>
<TestFlowCanvas v-if="reportCanvas&&result.steps?.length" :key="String(result.id)+':'+String(unitFilter)" :steps="reportFlowSteps" :graph="reportFlowUnit?.case_snapshot?.graph" readonly @select="local=>{issuesOnly=false;openSteps=[(reportFlowUnit?.start||0)+local]}"/>
<div v-if="!matrixView&&reportRows.some(row=>row.step)" class="step-line step-columns" aria-hidden="true">
 <span>#</span><span>步骤名称</span><span>断言通过</span><span>耗时</span><span>状态</span>
</div>
<Accordion v-if="result.steps?.length" :class="{'step-matrix':matrixView}" type="multiple" :model-value="openSteps.map(String)" @update:model-value="openSteps=$event.map(Number)">
<template v-for="{group,expanded,step,index:i} in reportRows" :key="group?'group-'+group.start:i">
<Button v-if="group" class="step-group" variant="ghost" :aria-expanded="expanded" @click="toggleStepGroup(group,expanded)">
 <span class="text-xs tabular-nums text-muted-foreground">{{stepNo(group.start)}}–{{stepNo(group.end)}}</span>
 <span>{{group.entries.length}} 步{{statusLabel(group.status)}}</span>
 <span v-if="group.service&&!sharedStepService" class="truncate text-xs font-normal text-muted-foreground">{{group.service}}</span>
 <span v-if="group.skipReason==='branch_not_selected'" class="text-xs font-normal text-muted-foreground">分支未选中</span>
 <span class="ml-auto text-xs font-normal text-muted-foreground">{{expanded?'收起':'展开'}}</span>
</Button>
<AccordionItem v-else :ref="el=>stepPanels[i]=el" :value="String(i)" :class="{'matrix-cell':matrixView,'matrix-detail':matrixView&&openSteps.includes(i)}">
<AccordionTrigger class="items-center gap-2">
 <span v-if="matrixView" class="tile-summary">
  <span class="tile-number">{{stepNo(i)}}</span>
  <span class="tile-title">{{step.name}}</span>
  <span class="tile-facts">
   <span class="step-status" :data-status="step.status">{{statusLabel(step.status)}}</span>
   <span v-if="step.service&&!sharedStepService">{{step.service}}</span>
   <span v-if="step.result?.checks?.length">断言 {{step.result.checks.filter(check=>check.passed).length}}/{{step.result.checks.length}}</span>
   <span v-if="step.result?.duration_ms!=null&&['success','failed'].includes(step.status)">{{step.result.duration_ms}} ms</span>
   <span v-if="step.skip_reason==='branch_not_selected'">分支未选中</span>
  </span>
  <span v-if="step.status==='failed'&&step.result?.error&&!openSteps.includes(i)" class="tile-error">{{step.result.error}}</span>
 </span>
 <span v-else class="step-line">
  <span class="text-xs font-normal tabular-nums text-muted-foreground">{{stepNo(i)}}</span>
  <span class="min-w-0 [overflow-wrap:anywhere]">
   {{step.name}}<span v-if="step.service&&!sharedStepService" class="step-service">{{step.service}}</span>
   <span v-if="step.status==='failed'&&step.result?.error&&!openSteps.includes(i)" class="step-error" :title="step.result.error">{{step.result.error}}</span>
  </span>
  <span class="step-checks"><template v-if="step.result?.checks?.length"><span class="sr-only">断言通过 </span>{{step.result.checks.filter(check=>check.passed).length}} / {{step.result.checks.length}}</template><template v-else>—</template></span>
  <span class="step-time">{{step.result?.duration_ms!=null&&['success','failed'].includes(step.status)?step.result.duration_ms+' ms':'—'}}</span>
  <span class="step-status" :data-status="step.status">{{statusLabel(step.status)}}</span>
 </span>
</AccordionTrigger>
<AccordionContent>
 <ReportStepDetails :step="step" :active="active" :can-edit="!active&&!!result.case_id&&!(result.units?.length>1)" @logs="stepLogs(step)" @assert="field=>editReportField(field,i,'assertion')" @extract="field=>editReportField(field,i,'extraction')"/>
</AccordionContent></AccordionItem>
</template>
</Accordion><dl class="grid min-w-0 gap-4 sm:grid-cols-2"><div class="min-w-0 space-y-1"><dt class="text-sm text-muted-foreground">执行环境</dt><dd class="min-w-0 break-words">{{result.environment}}</dd></div><div class="min-w-0 space-y-1"><dt class="text-sm text-muted-foreground">{{rpcResult?'RPC 结果':(result.steps?.length?'最近步骤 HTTP 状态':'HTTP 状态')}}</dt><dd class="min-w-0 break-words">{{rpcResult?(result.result.rpc_success===true?'调用成功':result.result.exception_type?'业务异常':active?'等待结果':result.result.unknown?'结果未知':'未完成'):result.result.status||(active?'等待响应':['authentication','validation'].includes(result.result.phase)?'业务请求未发送':'未收到响应')}}</dd></div><div class="min-w-0 space-y-1"><dt class="text-sm text-muted-foreground">{{active?(rpcResult?'调用耗时':'首包耗时'):result.steps?.length?'最近步骤耗时':'总耗时'}}</dt><dd class="min-w-0 break-words">{{result.result.duration_ms||0}} ms</dd></div><div v-if="result.steps?.length" class="min-w-0 space-y-1"><dt class="text-sm text-muted-foreground">{{result.units?.some(u=>u.case_snapshot?.graph)?'累计请求耗时':result.suite_id?'测试集总耗时':'用例总耗时'}}</dt><dd class="min-w-0 break-words">{{result.duration_ms||0}} ms</dd></div><div class="min-w-0 space-y-1"><dt class="text-sm text-muted-foreground">目标</dt><dd class="min-w-0 break-words">{{result.scenario?'跨应用 · '+result.targets.map(t=>t.service).join(' / '):rpcResult?(result.result.url||result.target.label):result.target.label}}</dd></div><div class="min-w-0 space-y-1"><dt class="text-sm text-muted-foreground">运行制品</dt><dd class="min-w-0 break-words">{{result.scenario?'详见各节点冻结目标':result.target.artifact_id?'#'+result.target.artifact_id:'未记录'}}</dd></div><div v-if="result.document_id" class="min-w-0 space-y-1"><dt class="text-sm text-muted-foreground">文档快照</dt><dd class="min-w-0 break-words">#{{result.document_id}}<Badge v-if="result.document_artifact_id&&result.document_artifact_id!==result.target.artifact_id" :variant="(&quot;orange&quot;)==='red'?'destructive':'secondary'">文档与运行制品未匹配</Badge><HelpTip v-if="result.document_commit" :text="'文档 Commit '+result.document_commit+'；文档制品 #'+result.document_artifact_id"/></dd></div><div v-if="result.result.trace_id" class="min-w-0 space-y-1"><dt class="text-sm text-muted-foreground">请求标识</dt><dd class="min-w-0 break-words"><code>{{result.result.trace_id}}</code><Button @click="copyTrace" variant="ghost" size="default" type="button">复制</Button><Button v-if="!scenario" @click="openLogs" variant="ghost" size="default" type="button">查询日志</Button><Button @click="openTrace" variant="ghost" size="default" type="button">查询调用链</Button><HelpTip text="请求携带 X-Request-ID 和 traceparent；需要应用记录或透传这些标识，才能在日志和调用链中找到。"/></dd></div></dl>
<p v-if="result.result.error" class="error-text">{{result.result.error}}</p><p v-if="result.status==='unknown'||result.result.outcome_unknown" class="error-text">{{result.result.phase==='authentication'?'前置认证结果不确定，业务请求尚未发送；请先核对认证服务。':'结果不确定，不能据此判断业务未执行；请先核对，勿直接重发。'}}</p><Badge v-if="result.result.stop_reason" variant="secondary">{{({event_limit:'达到事件数量',eof:'事件流已结束',time_limit:'观察时间结束',user_stop:'已停止接收'})[result.result.stop_reason]||result.result.stop_reason}}</Badge><Badge v-if="result.result.truncated" :variant="(&quot;orange&quot;)==='red'?'destructive':'secondary'">响应超过 1 MiB，已截断</Badge>
<Tabs v-if="!result.steps?.length" :model-value="_view3" @update:model-value="_view3=$event"><div class="flex min-w-0 items-center gap-2"><TabsList class="h-auto! max-w-full flex-wrap gap-y-1 [&>[data-slot=tabs-trigger]]:h-7"><TabsTrigger :value="&quot;sent&quot;">{{result.case_id?'请求模板':'已发送请求'}}</TabsTrigger><TabsTrigger :value="&quot;response&quot;">{{result.mode==='sse'?'实时事件':'响应正文'}}</TabsTrigger><TabsTrigger :value="&quot;checks&quot;">断言结果</TabsTrigger><TabsTrigger v-if="!rpcResult" :value="&quot;responseHeaders&quot;">响应头</TabsTrigger></TabsList></div><TabsContent :value="&quot;sent&quot;" force-mount v-show="!(_view3!==&quot;sent&quot;)" class="min-w-0"><pre>{{JSON.stringify(result.request||{},null,2)}}</pre></TabsContent><TabsContent :value="&quot;response&quot;" force-mount v-show="!(_view3!==&quot;response&quot;)" class="min-w-0"><SSEViewer v-if="result.mode==='sse'" :events="result.result.events||[]" :active="active" :can-assert="!busy&&!historyView&&executionMode==='manual'" @assert="addResponseAssertion"/><ResponseViewer v-else :body="result.result.body||''" :truncated="result.result.truncated" :can-assert="!busy&&!historyView&&executionMode==='manual'" @assert="addResponseAssertion"/></TabsContent><TabsContent :value="&quot;checks&quot;" force-mount v-show="!(_view3!==&quot;checks&quot;)" class="min-w-0"><AssertionResults :checks="result.result.checks||[]"/></TabsContent><TabsContent :value="&quot;responseHeaders&quot;" force-mount v-show="!(_view3!==&quot;responseHeaders&quot;)" class="min-w-0"><pre>{{JSON.stringify(result.result.headers||{},null,2)}}</pre></TabsContent></Tabs>
</template></section><div v-show="historyPage"><Tabs :model-value="selectedTab" @update:model-value="chooseView($event)"><div class="flex min-w-0 items-center gap-2"><TabsList class="h-auto! max-w-full flex-wrap gap-y-1 [&>[data-slot=tabs-trigger]]:h-7"><TabsTrigger v-if="!props.recordsOnly&&!scenario" :value="&quot;manualHistory&quot;">调试历史</TabsTrigger><TabsTrigger :value="&quot;caseHistory&quot;">用例执行记录</TabsTrigger></TabsList></div><TabsContent v-if="!props.recordsOnly&&!scenario" :value="&quot;manualHistory&quot;" force-mount v-show="!(selectedTab!==&quot;manualHistory&quot;)" class="min-w-0"><RunHistory :service="service" source="manual" :environments="context.environments" :busy="busy" :current-i-d="result?.id" :refresh-key="historyRefresh" @open="showRun"/></TabsContent><TabsContent :value="&quot;caseHistory&quot;" force-mount v-show="!(selectedTab!==&quot;caseHistory&quot;)" class="min-w-0"><RunHistory :scenario="scenario" :service="service" source="case" :environments="context.environments" :cases="cases" :suites="suites" :busy="busy" :current-i-d="result?.id" :refresh-key="historyRefresh" @open="showRun"/></TabsContent></Tabs></div></template></PageSurface><Dialog :open="saveOpen" @update:open="async v=>{if(!v){saveOpen=false;}}"><DialogContent class="flex max-h-[92dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-[var(--editor-width)]" :class="false?'inset-0 h-dvh max-h-dvh w-screen max-w-none translate-x-0 translate-y-0 rounded-none sm:max-w-none':''" :style="{'--editor-width':typeof (520)==='number'?(520)+'px':(520)}" :show-close-button="!saving" @interact-outside="e=>{if(!(!saving))e.preventDefault()}"><DialogHeader class="shrink-0 border-b p-5 pr-12"><DialogTitle>保存为测试用例</DialogTitle><DialogDescription class="sr-only">详情与操作</DialogDescription></DialogHeader><div class="min-h-0 flex-1 overflow-auto p-5"><fieldset class="min-w-0 space-y-5" ><Field><FieldLabel>用例名称 <span class="text-destructive">*</span></FieldLabel><Input ref="saveNameInput" v-model="saveName" :disabled="saving" placeholder="例如：查询已有订单，返回订单详情" aria-label="保存用例名称" :maxlength="200" @keydown.enter="saveCase"/><FieldError v-if="saveNameError">{{saveNameError}}</FieldError></Field></fieldset></div><DialogFooter class="shrink-0 flex-wrap border-t p-4"><Button variant="outline" @click="async()=>{saveOpen=false;}" :disabled="({disabled:saving}).disabled">取消</Button><Button :disabled="saving" @click="async()=>{if(await (saveCase)()!==false){saveOpen=false;}}"><Spinner v-if="saving"/>确认</Button></DialogFooter></DialogContent></Dialog><Dialog :open="profileOpen" @update:open="async v=>{if(!v){profileOpen=false;}}"><DialogContent class="flex max-h-[92dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-[var(--editor-width)]" :class="false?'inset-0 h-dvh max-h-dvh w-screen max-w-none translate-x-0 translate-y-0 rounded-none sm:max-w-none':''" :style="{'--editor-width':typeof (880)==='number'?(880)+'px':(880)}" :show-close-button="!profileSaving" @interact-outside="e=>{if(!(!profileSaving))e.preventDefault()}"><DialogHeader class="shrink-0 border-b p-5 pr-12"><DialogTitle>连接与认证</DialogTitle><DialogDescription>{{profileContext.display_name||profileContext.service||service}} · {{currentEnv?.display_name||environment}}</DialogDescription></DialogHeader><div class="min-h-0 flex-1 overflow-auto p-5"><TestProfileEditor v-if="profileOpen" ref="profileEditor" v-model="profile" :variables="profileContext.variables" :suites="profileSuites" :targets="profileContext.targets" :disabled="profileSaving"/></div><DialogFooter class="shrink-0 flex-wrap border-t p-4"><Button variant="outline" @click="async()=>{profileOpen=false;}" :disabled="({disabled:profileSaving}).disabled">取消</Button><Button :disabled="profileSaving" @click="async()=>{if(await (async()=>{await saveProfile();return false})()!==false){profileOpen=false;}}"><Spinner v-if="profileSaving"/>确认</Button></DialogFooter></DialogContent></Dialog><Dialog :open="protectedOpen" @update:open="async v=>{if(!v){protectedOpen=false;}}"><DialogContent class="flex max-h-[92dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-[var(--editor-width)]" :class="false?'inset-0 h-dvh max-h-dvh w-screen max-w-none translate-x-0 translate-y-0 rounded-none sm:max-w-none':''" :style="{'--editor-width':typeof ('min(960px,94vw)')==='number'?('min(960px,94vw)')+'px':('min(960px,94vw)')}" :show-close-button="true" @interact-outside="e=>{e.preventDefault()}"><DialogHeader class="shrink-0 border-b p-5 pr-12"><DialogTitle>确认受保护环境接口测试</DialogTitle><DialogDescription class="sr-only">详情与操作</DialogDescription></DialogHeader><div class="min-h-0 flex-1 overflow-auto p-5"><dl class="grid min-w-0 gap-4 sm:grid-cols-2"><div class="min-w-0 space-y-1"><dt class="text-sm text-muted-foreground">环境</dt><dd class="min-w-0 break-words">{{environment}}</dd></div><div class="min-w-0 space-y-1"><dt class="text-sm text-muted-foreground">目标</dt><dd class="min-w-0 break-words"><template v-if="scenario"><p v-for="app in context.applications" :key="app.service">{{app.display_name||app.service}} · {{app.targets.find(t=>t.key===scenarioSelection[app.service])?.base_url}}</p></template><template v-else>{{targetInfo?.base_url}}</template></dd></div><div v-if="pendingInput?.suite_id" class="min-w-0 space-y-1"><dt class="text-sm text-muted-foreground">测试集</dt><dd class="min-w-0 break-words">TS-{{pendingInput.suite_id}} · v{{pendingInput.suite_revision}} · {{executionPlan.units}} 个数据组合 · {{executionPlan.steps}} 步</dd></div><div v-else-if="pendingInput?.case_id" class="min-w-0 space-y-1"><dt class="text-sm text-muted-foreground">用例</dt><dd class="min-w-0 break-words">TC-{{pendingInput.case_id}} · v{{pendingInput.case_revision}} · {{selectedCase?.steps?.length||1}} 步，{{selectedCase?.graph?'按画布执行':'顺序执行'}}</dd></div><div v-else class="min-w-0 space-y-1"><dt class="text-sm text-muted-foreground">请求</dt><dd class="min-w-0 break-words">{{pendingInput?.request?.method}} {{pendingInput?.request?.path}}</dd></div></dl><fieldset class="min-w-0 space-y-5" ><Field><FieldLabel>执行原因 <span class="text-destructive">*</span></FieldLabel><Input v-model="reason" aria-label="受保护环境测试原因"/></Field></fieldset></div><DialogFooter class="shrink-0 flex-wrap border-t p-4"><Button variant="outline" @click="async()=>{protectedOpen=false;}">取消</Button><Button :disabled="starting" @click="async()=>{if(await (async()=>{await confirmProtected();return false})()!==false){protectedOpen=false;}}"><Spinner v-if="starting"/>确认</Button></DialogFooter></DialogContent></Dialog></main><BugEvidenceLink :input="evidenceInput" :title="evidenceTitle" @state="evidenceState=$event" @close="evidenceInput=null"/></template>
<style scoped>.api-testing{flex:1;width:100%;min-width:0;height:100dvh;overflow:auto;box-sizing:border-box;background:var(--bg);color:var(--text)}.execution-context{background:var(--card);border:1px solid var(--border);border-radius:var(--radius);padding:16px;margin-bottom:20px}.execution-context{flex-shrink:0}.target-form{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,.7fr) minmax(0,1.4fr) auto;align-items:end;gap:16px;margin:0}.context-actions{display:flex;align-items:center;gap:8px;flex-wrap:wrap;min-height:32px}.console-empty{min-height:240px;border:1px dashed var(--border)}.request-workspace,.result-section{min-width:0}.context-feedback{display:flex;gap:8px;align-items:center;flex-wrap:wrap;margin-top:8px;color:var(--muted-foreground);font-size:.875rem}.execution-name{font-size:1.125rem;margin-right:auto;overflow-wrap:anywhere}.case-toolbar{display:flex;align-items:center;flex-wrap:wrap;gap:12px;margin-bottom:16px}.result-section{border-top:1px solid var(--border);margin-top:24px;padding-top:20px}.result-section.report-only{margin-top:8px;padding-top:8px;border-top:0}.result-heading{display:flex;flex-wrap:wrap;gap:12px;align-items:center;margin-bottom:16px}.result-heading h3{margin:0;font-size:1.125rem}pre{white-space:pre-wrap;overflow-wrap:anywhere;font-family:var(--mono);font-size:.75rem;background:var(--panel2);padding:12px;max-height:500px;overflow:auto}.error-text{color:var(--destructive);overflow-wrap:anywhere}.report-summary{display:flex;align-items:center;gap:12px;flex-wrap:wrap;margin:16px 0}.history-actions{margin-bottom:16px}.unit-filter{margin-top:16px}.data-preview{margin-bottom:16px}.variable-list{display:flex;gap:8px;flex-wrap:wrap;align-items:center;margin-top:16px}code{overflow-wrap:anywhere}@media(max-width:1024px){.target-form{grid-template-columns:repeat(2,minmax(0,1fr))}}@media(max-width:640px){.target-form{grid-template-columns:minmax(0,1fr)}}</style>

<style scoped>.regression-context{display:flex;align-items:center;gap:8px;flex-wrap:wrap;margin-bottom:16px;color:var(--muted-foreground)}</style>

<style scoped>
.report-facts {
 display: flex;
 flex-wrap: wrap;
 gap: .75rem 2.5rem;
 margin: 0 0 .5rem;
 padding: .875rem 0;
 border-block: 1px solid var(--border);
}
.report-facts dt, .report-facts small, .step-time, .step-service {
 color: var(--muted-foreground);
 font-size: .75rem;
 font-weight: 400;
}
.report-facts dd { margin-top: .125rem; font-weight: 600; font-variant-numeric: tabular-nums; }
.step-matrix {
 display: grid;
 grid-template-columns: repeat(auto-fill, minmax(min(100%, 17rem), 1fr));
 gap: 1px;
 margin-bottom: 1rem;
 border: 1px solid var(--border);
 border-radius: .5rem;
 background: var(--muted);
 overflow: clip;
}
.matrix-cell { min-width: 0; border: 0; background: var(--background); }
.matrix-cell :deep(header), .matrix-cell :deep(h3) { height: 100%; }
.matrix-cell :deep([data-slot=accordion-trigger]) { min-width: 0; align-items: start; padding: .625rem .75rem; border-radius: 0; }
.matrix-cell :deep([data-slot=accordion-trigger]:hover) { background: var(--accent); text-decoration: none; }
.matrix-cell :deep([data-slot=accordion-trigger]:focus-visible) { outline: 2px solid var(--ring); outline-offset: -2px; }
.matrix-detail { grid-column: 1 / -1; }
.matrix-detail :deep(h3) { height: auto; }
.matrix-detail :deep([data-slot=accordion-content]) { padding-inline: .75rem; }
.tile-summary { flex: 1; min-width: 0; display: grid; grid-template-columns: auto minmax(0,1fr); gap: .125rem .5rem; align-items: baseline; }
.tile-number, .tile-facts { font-size: .75rem; font-weight: 400; color: var(--muted-foreground); font-variant-numeric: tabular-nums; }
.tile-title, .tile-facts, .tile-error { overflow-wrap: anywhere; }
.tile-facts, .tile-error { grid-column: 2; }
.tile-facts { display: flex; align-items: baseline; flex-wrap: wrap; gap: .125rem .625rem; }
.tile-facts .step-status { font-size: inherit; font-weight: 500; }
.tile-error { color: var(--destructive); font-size: .75rem; font-weight: 400; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.step-line {
 display: grid;
 flex: 1;
 min-width: 0;
 grid-template-columns: 3ch minmax(0, 1fr) 7ch 9ch 6em;
 align-items: baseline;
 gap: .875rem;
}
.step-service { margin-inline-start: .75rem; overflow-wrap: anywhere; }
.step-time, .step-checks { text-align: end; font-variant-numeric: tabular-nums; }
.step-checks { font-size: .8125rem; }
.step-group { display:flex; width:100%; justify-content:flex-start; gap:.75rem; padding:.4rem .5rem; height:auto; min-height:2.25rem; border-bottom:1px solid var(--border); border-radius:0; }
.step-columns { padding: .375rem calc(1.5rem + 1px) .375rem 1px; background: var(--muted); color: var(--muted-foreground); font-size: .75rem; }
.step-columns span:nth-child(n+3) { text-align: end; }
.step-status { justify-self: end; font-size: .8125rem; }
.step-error { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--destructive); font-size: .75rem; font-weight: 400; }
.step-status[data-status="failed"] { color: var(--destructive); }
.step-status[data-status="success"], .report-status[data-status="success"] { color: var(--color-emerald-700); }
:global(.dark) .step-status[data-status="success"], :global(.dark) .report-status[data-status="success"] { color: var(--color-emerald-300); }
@media (max-width: 640px) {
 .report-facts { gap: .625rem 1.25rem; }
 .step-line { gap: .5rem; grid-template-columns: 2ch minmax(0,1fr) 4em 5em; }
 .step-service { display: block; margin-inline-start: 0; }
 .step-time, .step-columns span:nth-child(4) { display: none; }
 .step-columns span:nth-child(3) { white-space: nowrap; justify-self: end; }
}
</style>
