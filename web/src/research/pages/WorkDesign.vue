<script setup>
import {computed,onBeforeUnmount,ref,watch} from 'vue'
import {useRoute,useRouter,onBeforeRouteLeave,onBeforeRouteUpdate} from 'vue-router'
import {ListTree,ArrowLeft,BookOpen,Layers,Workflow,GitCompare,CodeXml,Database,Network,History,Plus,SquarePen,ChevronLeft,ChevronRight,RefreshCw} from '@lucide/vue'
import {Button,Input,Textarea,Popover,PopoverTrigger,PopoverContent,Collapsible,CollapsibleTrigger,CollapsibleContent} from '../../shared/shadcn-ui.js'
import {confirmDialog} from '../../shared/shadcnFeedback.js'
import MarkdownContent from '../../shared/components/MarkdownContent.vue'
import DesignCanvas from '../components/DesignCanvas.vue'
import DesignSplit from '../components/DesignSplit.vue'
import DesignTableDetails from '../components/DesignTableDetails.vue'
import DesignDecision from '../components/DesignDecision.vue'
import {decisionFor} from '../designGraph.js'
import {api,openWorkspace,post,stamp,operationId} from '../api.js'
import {resourceLink,names,kinds,sorted,peers,locate,contextStep,viewKeys,keyOf,changesBetween,diagram} from '../designGraph.js'

const icons={doc:BookOpen,arch:Layers,flow:Workflow,seq:GitCompare,code:CodeXml,er:Database,impact:Network}
const route=useRoute(), router=useRouter()
const fromLibrary=computed(()=>route.query.return==='designs')
function goBack(){
 const {q,kind,page}=route.query
 if(fromLibrary.value)return router.replace({path:'/designs',query:{q,kind,page}})
 return router.push({path:'/work/'+id.value,query:route.query.return?{return:route.query.return}:{}})
}
const id=computed(()=>route.params.id),path=computed(()=>'research/work-items/'+id.value+'/design')
const work=ref(null),latest=ref(null),history=ref(null),compare=ref(false),view=ref('doc'),selected=ref(''),search=ref(''),busy=ref(false),error=ref(''),info=ref(''),draft=ref(null),note=ref(''),stale=ref(false),conflict=ref(null)
import DesignProgress from '../components/DesignProgress.vue'
import DesignGaps from '../components/DesignGaps.vue'
import { evidenceLabel } from '../designEvidence.js'
const impact=ref(null)
const doc=computed(()=>history.value||latest.value)
const items=computed(()=>sorted(doc.value?.items||[]))
const current=computed(()=>items.value.find(x=>x.id===selected.value))
const selectedTable = computed(() => {
 if (view.value !== 'er') return null
 const node = current.value
 const origin = node?.kind === 'edge' ? items.value.find(item => item.id === node.from) : node
 return origin?.kind === 'table' ? origin : items.value.find(item => item.id === origin?.table)
})
const target=computed(()=>resourceLink(current.value))
const tabs=computed(()=>viewKeys(items.value))
const steps=computed(()=>items.value.filter(x=>x.kind==='step'))
const chapters = computed(() => items.value.filter(item => item.kind === 'section'))
const reading = computed(() => view.value === 'doc' && current.value?.kind === 'section')
const chapterId = ref('')
const activeChapter = computed(() => chapters.value.find(item => item.id === chapterId.value) || chapters.value[0])
const decision = computed(() => reading.value && decisionFor(items.value, current.value))
const paragraphs = computed(() => {
 const text = current.value?.text || ''
 const splitAt = decision.value ? text.search(/\n\n#{2,3} /) : -1
 return splitAt > 0 ? [text.slice(0,splitAt),text.slice(splitAt)] : [text]
})
const references = computed(() => links.value.filter(item => !['section','step'].includes(item.kind) && !item.views?.includes('flow') && !decision.value?.paths.some(path => [path.result.id,path.end?.id].includes(item.id))))
function openFlow(item){
 pick(item)
 show('flow')
}
const stepId=ref(''),outlineOpen=ref(false)
watch(outlineOpen,open=>{if(!open)search.value=''})
const chapterSteps = computed(() => steps.value.filter(step => current.value?.related?.includes(step.id)))
const selectedBranch = ref('')
const currentStep = computed(() => steps.value.find(step => step.id === stepId.value))
const businessNotes = computed(() => {
 const step = currentStep.value
 const related = new Set([...(current.value?.related || []), ...(step?.related || [])])
 return items.value.filter(item => item.kind === 'rule' && item.id !== selected.value && item.text && related.has(item.id))
})
const stepTables = computed(() => {
 if(view.value!=='flow')return []
 const related = new Set([...(current.value?.related || []), ...(currentStep.value?.related || [])])
 return diagram(items.value,'er').nodes.filter(item=>item.kind==='table' && related.has(item.id))
})
const implementation = computed(() => links.value.filter(item => !businessNotes.value.includes(item) && !stepTables.value.includes(item) && item.id !== stepId.value))
function followStep(step){
 const destination = relatedDiagram(step)
 pick(step)
 if(destination)show(destination)
}
function inspectReference(item){
 if(item.kind==='step')return followStep(item)
 const diagramView = {table:'er',field:'er',method:'code',api:'code',change:'impact',test:'impact',app:'arch'}[item.kind]
 pick(item)
 if(!diagramView || !tabs.value.includes(diagramView))return
 const graph = diagram(items.value, diagramView)
 if([...graph.nodes,...graph.fields].some(node => node.id === item.id))show(diagramView)
}
function relatedDiagram(step){
 return ['flow','seq','code','arch','er','impact'].find(viewKey => {
  const graph = diagram(items.value,viewKey)
  return [...graph.nodes,...graph.edges,...graph.fields].some(item => keyOf(item) === step.id)
 })
}
const changes=computed(()=>changesBetween(history.value?.items||[],latest.value?.items||[]))
const links=computed(()=>{
 const a=peers(items.value,selected.value)
 return items.value.filter(x=>x.id!==selected.value&&(a.nodes.has(x.id)||a.links.has(x.id)||x.step===selected.value||x.id===current.value?.step))
})
const candidates=computed(()=>{
 if(view.value==='doc')return items.value
 const d=diagram(items.value,view.value)
 return [...d.nodes,...d.fields,...d.edges]
})
const filtered=computed(()=>{
 const term=search.value.trim().toLowerCase()
 const rows=candidates.value.filter(x=>x.kind!=='step')
 if(!term)return rows
 return [...steps.value,...rows].filter(x=>[x.title,x.ref,x.id].join(' ').toLowerCase().includes(term))
})
function lookup(id){
 const x=items.value.find(row=>row.id===id)
 return x?.table?items.value.find(row=>row.id===x.table)?.title+'.'+x.title:x?.title
}
const relatedViews=computed(()=>tabs.value.filter(k=>{
 if(k==='doc')return false
 const g=diagram(items.value,k)
 return [...g.nodes,...g.fields,...g.edges].some(n=>n.id===selected.value||stepId.value&&keyOf(n)===stepId.value)
}))
const previous=computed(()=>latest.value?.items?.find(x=>x.id===draft.value?.id))
const dirty=computed(()=>!!draft.value&&(!!note.value||draft.value.title!==(previous.value?.title||'')||draft.value.text!==(previous.value?.text||'')))
function warn(e){if(dirty.value||busy.value&&draft.value){e.preventDefault();e.returnValue=''}}
function notify(){if(window.parent!==window)window.parent.postMessage({type:'workspace.dirty',dirty:dirty.value,busy:busy.value&&!!draft.value},location.origin)}
watch([dirty,busy],notify)
window.addEventListener('beforeunload',warn)
let seq=0
onBeforeUnmount(()=>{seq++;window.removeEventListener('beforeunload',warn);if(window.parent!==window)window.parent.postMessage({type:'workspace.dirty',dirty:false,busy:false},location.origin)})
async function leave(){
 if(busy.value&&draft.value)return false
 if(!dirty.value)return true
 try{await confirmDialog.confirm('本次设计尚未保存。','放弃修改？',{confirmButtonText:'放弃修改',cancelButtonText:'继续编辑'});return true}catch{return false}
}
onBeforeRouteLeave(leave)
onBeforeRouteUpdate((to,from)=>to.params.id===from.params.id||leave())
function pick(x){
 if(!x)return
 if(x.kind==='section')chapterId.value=x.id
 selected.value=x.id
 stepId.value=contextStep(items.value,x,stepId.value)
 if(!candidates.value.some(c=>c.id===x.id))view.value='doc'
}
function show(v){
 if(v==='doc' && view.value!=='doc' && activeChapter.value){
  view.value='doc'
  pick(activeChapter.value)
  info.value=''
  return
 }
 const target=locate(items.value,v,current.value,stepId.value)
 view.value=v;search.value='';selected.value=target?.id||''
 if(v!=='doc'&&stepId.value&&contextStep(items.value,target,stepId.value)!==stepId.value){
 info.value='此视图未关联当前步骤，已定位到可用节点。';stepId.value=keyOf(target)||''
 }else {info.value='';if(v!=='doc'&&!stepId.value)stepId.value=contextStep(items.value,target,'')}
}
function jump(s){
 stepId.value=s.id;selected.value=s.id
 if(view.value!=='doc'&&!candidates.value.some(x=>keyOf(x)===s.id)){view.value='doc';info.value='当前图未关联此步骤，已打开步骤说明。';return}
 show(view.value)
}
function reset(){view.value='doc';search.value='';stepId.value='';selected.value='';selectedBranch.value='';pick(items.value.find(x=>x.kind==='section')||items.value[0])}
const bindingIssue = ref('')
const bindingStale = ref(false)
async function saveBindings(bindings) {
  if (busy.value || bindingStale.value || !bindings?.length || history.value) return
  const ticket = ++seq
  busy.value = true
  bindingIssue.value = ''
  try {
    const result = await post(path.value, {base_revision:latest.value.revision, bindings, note:'补充交付关联'}, 'PATCH')
    if (ticket !== seq) return
    bindingStale.value = true
    info.value = '已保存关联 · 设计 v' + result.revision
    await load(true)
  } catch (e) {
    if (ticket !== seq) return
    bindingIssue.value = e.message
    bindingStale.value = !e.status || e.status === 409 || e.status >= 500
  } finally {
    if (ticket === seq) busy.value = false
  }
}
async function load(preserve=false){
 const ticket=++seq,prev=selected.value
 busy.value=true;error.value='';history.value=null;compare.value=false
 try{
 const [item,data]=await Promise.all([api('work-items/'+id.value),api(path.value+'?history=true&links=true')])
 if(ticket!==seq)return
 bindingStale.value = false
 bindingIssue.value = ''
 work.value=item;latest.value=data;reset()
 if(preserve)pick(items.value.find(x=>x.id===prev))
 else if(fromLibrary.value&&data.revision===0&&data.can_edit)edit()
 }catch(e){if(ticket===seq)error.value=e.message}finally{if(ticket===seq)busy.value=false}
}
watch(id,()=>{draft.value=null;work.value=null;latest.value=null;info.value='';load()},{immediate:true})
async function compareWith(revision){
 const ticket=++seq
 busy.value=true;error.value=''
 try{
 const [prior,current]=await Promise.all([
   api(path.value+'?revision='+revision),
   api(path.value+'?links=true&compact=true&since='+revision).catch(()=>null)
 ])
 if(ticket!==seq)return
 impact.value=current?.revision===latest.value.revision ? current.delivery_context?.design : null
 history.value=prior
 compare.value=true
 reset()
 }catch(e){if(ticket===seq)error.value=e.message}finally{if(ticket===seq)busy.value=false}
}
function edit(x){
 draft.value=x?{...x}:{kind:'section',title:'',text:'',id:'sec_'+operationId()}
 note.value='';error.value='';info.value='';stale.value=false;conflict.value=null
}
async function cancel(){if(await leave()){draft.value=null;error.value='';if(stale.value)load(true)}}
async function save(){
 if(!draft.value||busy.value||!draft.value.title.trim()||stale.value)return
 busy.value=true;error.value=''
 const row={...draft.value,title:draft.value.title.trim()}
 try{
 const result=await post(path.value,{base_revision:latest.value.revision,upsert:[row],note:note.value},'PATCH')
 draft.value=null;selected.value=row.id
 info.value=[result.changed?.length?'已保存 v'+result.revision:'内容没有变化',...result.warnings||[]].join(' · ')
 await load(true)
 }catch(e){
 error.value=e.message
 if(!e.status||e.status===409||e.status>=500){
 stale.value=true
 try{
 const data=await api(path.value+'?history=true&links=true')
 conflict.value=data
 error.value+='。请核对服务器版本和当前草稿，未自动重新提交。'
 }catch{error.value+='。未能读取当前版本，请保留草稿。'}
 }
 }finally{busy.value=false}
}
const remoteItem=computed(()=>conflict.value?.items?.find(x=>x.id===draft.value?.id))
async function readConflict(){
 busy.value=true
 try{conflict.value=await api(path.value+'?history=true&links=true')}catch(e){error.value=e.message}finally{busy.value=false}
}
function rebase(){
 if(!conflict.value)return
 const text=draft.value.text,title=draft.value.title
 if(previous.value&&!remoteItem.value)return
 draft.value={...(remoteItem.value||draft.value),text,title}
 latest.value=conflict.value;stale.value=false;conflict.value=null;error.value=''
}
function detail(x){return Object.entries(x||{}).filter(([k])=>!['id','kind'].includes(k)).map(([k,v])=>k==='title'||k==='text'?v:k+' · '+v).join('\n')}
</script>

<template>
<div class="design">
<header class="flex items-center gap-2 flex-wrap">
<Button variant="ghost" size="icon" :title="fromLibrary?'返回设计文档列表':'返回工作项'" @click="goBack"><ArrowLeft/></Button>
<h1 class="flex-1 min-w-40 truncate text-lg font-semibold" :title="work?.title">设计文档 · {{work?.title||'#'+id}}</h1>
<span v-if="doc?.revision" class="text-sm text-muted-foreground">v{{doc.revision}} · {{doc.actor}} · {{stamp(doc.created_at)}}</span>
<template v-if="!draft">
<Button v-if="fromLibrary" variant="ghost" @click="router.push('/work/'+id)">工作项 #{{id}}</Button>
<Button variant="ghost" size="icon" :disabled="busy" title="刷新设计" @click="load(true)"><RefreshCw/></Button>
<Button v-if="history" variant="outline" :disabled="busy" @click="history=null;compare=false;reset()">返回最新版</Button>
<Button v-else-if="latest?.history?.length>1" variant="outline" :disabled="busy" @click="compareWith(latest.history[1].revision)"><History/>历史版本</Button>
<Button v-if="!history&&latest?.can_edit&&items.length" variant="outline" :disabled="busy" @click="edit()"><Plus/>新增章节</Button>
<Button v-if="!history&&latest?.can_edit&&current" :disabled="busy" @click="edit(current)"><SquarePen/>编辑所选内容</Button>
</template>
</header>
<p role="alert" v-if="error" class="text-destructive text-sm">{{error}}</p>
<p role="status" v-if="info" class="text-muted-foreground text-sm">{{info}}</p>
<p v-if="busy&&!doc">正在读取设计…</p>
<template v-if="draft">
<div class="writing">
<div class="space-y-3">
<h2>{{previous?'编辑'+kinds[draft.kind]:'新增章节'}}</h2>
<Input v-model="draft.title" placeholder="标题" :disabled="busy"/>
<Textarea class="min-h-60" v-model="draft.text" placeholder="用 Markdown 描述具体改动、条件和结果" :disabled="busy"/>
<Input v-model="note" placeholder="本次调整说明（选填）" :disabled="busy"/>
<div class="flex flex-wrap gap-2">
<Button :disabled="busy||!draft.title.trim()||stale" @click="save">保存新版本</Button>
<Button :disabled="busy" variant="outline" @click="cancel">取消</Button>
<Button v-if="conflict&&(!previous||remoteItem)" :disabled="busy" variant="outline" @click="rebase">核对后保留我的标题和正文</Button>
<Button v-if="stale&&!conflict" :disabled="busy" variant="outline" @click="readConflict">重新核对</Button>
</div>
</div>
<div><template v-if="conflict"><h2>服务器 v{{conflict.revision}}</h2><pre>{{remoteItem?detail(remoteItem):'此项不存在'}}</pre></template>
<h2>{{draft.title||'预览'}}</h2><MarkdownContent v-if="draft.text" :content="draft.text" label="设计预览"/></div>
</div>
</template>
<div v-else-if="compare" class="writing history">
<nav><button v-for="h in latest.history.slice(1)" :key="h.revision" class="row" :class="{active:h.revision===history.revision}" :disabled="busy" @click="compareWith(h.revision)">v{{h.revision}} · {{h.actor}} · {{stamp(h.created_at)}}<br>{{h.note}}</button></nav>
<div><div class="flex gap-3 items-center flex-wrap"><h2>v{{history.revision}} → v{{latest.revision}} · {{changes.length}} 项变化</h2><Button variant="outline" @click="compare=false">阅读此版本</Button></div>
<p v-if="impact" class="break-words text-muted-foreground">影响步骤 {{impact.affected_steps?.join('、') || '无'}} · 回归条目 {{impact.regression_items?.join('、') || '无'}}</p>
<p v-else class="text-muted-foreground">影响范围待核对，请刷新最新版</p>
<div v-for="d in changes" :key="d.id" class="diff"><h3>{{d.id}} · {{!d.old?'新增':!d.next?'移除':'修改'}}</h3><pre v-if="d.old" class="bg-red-500/10">{{detail(d.old)}}</pre><pre v-if="d.next" class="bg-emerald-500/10">{{detail(d.next)}}</pre></div></div>
</div>
<div v-else-if="doc&&!items.length" class="empty"><BookOpen/><h2>此工作项还没有设计文档</h2><p>让 Agent 为工作项 #{{id}} 生成技术设计，或从一段说明开始。</p><Button v-if="doc.can_edit" :disabled="busy" @click="edit()">新建设计文档</Button></div>
<template v-else-if="items.length">
<div class="design-nav">
<DesignProgress v-if="!history && doc.delivery_context?.design" :key="doc.work_item_id+'-'+doc.revision"
  :review="doc.links?.development_review" :progress="doc.delivery_context.design" :items="items" :editable="doc.can_edit && !draft" :busy="busy"
  :issue="bindingIssue" :stale="bindingStale" @bind="saveBindings" @refresh="load(true)" @locate="inspectReference"/>
<Popover v-model:open="outlineOpen">
<PopoverTrigger as-child><Button variant="ghost" size="sm" class="shrink-0" title="搜索目录和流程步骤"><ListTree/>目录</Button></PopoverTrigger>
<PopoverContent align="start" :side-offset="8" :collision-padding="12" aria-label="设计目录" class="w-80 max-h-[min(65dvh,var(--reka-popover-content-available-height))] p-3">
<Input v-model="search" aria-label="搜索目录" placeholder="搜索名称或标识"/>
<div class="outline-pane">
<template v-if="steps.length&&!search.trim()"><h3>流程导览</h3>
<button class="row" v-for="(s,i) in steps" :key="s.id" :class="{active:stepId===s.id}" @click="jump(s);outlineOpen=false">{{i+1}}　{{s.title}}</button></template>
<h3>{{search.trim()?'搜索结果':view==='doc'?'文档目录':'图中内容'}}</h3>
<button class="row" v-for="x in filtered" :key="x.id" :class="{active:x.id===selected}" @click="x.kind==='step'?jump(x):['field','table'].includes(x.kind)?inspectReference(x):pick(x);outlineOpen=false"><small>{{kinds[x.kind]}}</small> {{lookup(x.id)}}</button>
<p v-if="!filtered.length" class="text-muted-foreground">没有匹配的内容</p>
</div>
</PopoverContent>
</Popover>
<div class="viewtabs"><button v-for="v in tabs" :key="v" :aria-current="view===v?'page':null" @click="show(v)"><component :is="icons[v]" :size="16"/>{{names[v]}}</button></div>
</div>
<DesignSplit :view="view" :class="{reading}">
<main class="surface">
<nav v-if="steps.length && !reading" class="guide" aria-label="流程导览">
 <button v-for="step in steps" :key="step.id" :aria-current="stepId===step.id?'step':null" @click="jump(step)">{{step.title}}</button>
</nav>
<article v-if="view==='doc'&&current" :key="current.id">
<button v-if="!reading && activeChapter" class="back" @click="pick(activeChapter)"><ChevronLeft :size="16"/>{{activeChapter.title}}</button>
<h2>{{current.title}}</h2>
<p v-if="current.ref">{{current.ref}}</p>
<MarkdownContent v-if="paragraphs[0]" :content="paragraphs[0]" label="设计正文"/>
<DesignDecision v-if="decision" v-model="selectedBranch" :decision="decision" @inspect="pick" @open-flow="openFlow"/>
<nav v-else-if="reading && chapterSteps.length > 1" class="journey" aria-label="按业务步骤查看">
 <button v-for="step in chapterSteps" :key="step.id" @click="followStep(step)">
  <strong>{{step.title}}</strong>
  <span>{{step.text}}</span>
  <ChevronRight :size="16"/>
 </button>
</nav>
<MarkdownContent v-if="paragraphs[1]" :content="paragraphs[1]" label="设计说明"/>
<p v-if="current.kind==='edge'">{{lookup(current.from)}} → {{lookup(current.to)}}</p>
<div class="flex gap-2 flex-wrap mt-5"><Button v-for="v in relatedViews" :key="v" variant="outline" @click="show(v)">{{names[v]}} <ChevronRight/></Button></div>
</article>
<DesignCanvas v-else-if="view!=='doc'" :items="items" :view="view" :selected="selected"
 @select="key=>pick(items.find(x=>x.id===key))"/>
</main>
<template #inspector>
<DesignTableDetails v-if="selectedTable" :targets="doc.links?.targets" :path="path" :revision="doc.revision" :check="doc.links?.checks?.[selectedTable.id]" :key="selectedTable.id" :table="selectedTable" :items="items"
 :selected="selected" @locate="inspectReference"/>
<aside v-else-if="reading" class="inspector">
 <p v-if="doc.links?.delivery" class="text-sm font-medium">交接依据 · 设计 v{{doc.revision}} · {{Object.keys(doc.links.delivery).length}} 项环境跟踪</p>
 <Collapsible v-if="doc.links?.handoffs?.length" class="my-2">
  <CollapsibleTrigger class="flex items-center gap-2 text-sm">接口对接清单 · {{doc.links.handoffs.length}}{{doc.links.more_handoffs?'+':''}} <ChevronRight :size="14"/></CollapsibleTrigger>
  <CollapsibleContent><p v-for="entry in doc.links.handoffs" :key="entry.id" class="text-sm">清单 #{{entry.id}} · 修订 {{entry.revision}}</p></CollapsibleContent>
 </Collapsible>
 <Collapsible v-if="doc.links?.auto?.length" :default-open="true" class="my-3">
  <CollapsibleTrigger class="flex items-center gap-2 text-sm font-medium">按应用自动归属 · {{doc.links.auto.length}} <ChevronRight :size="14"/></CollapsibleTrigger>
  <Button v-for="entry in doc.links.auto" :key="entry.ref" variant="ghost" class="h-auto w-full justify-start whitespace-normal py-2 text-left" @click="openWorkspace(...resourceLink({kind:'change',ref:entry.ref}))"><span><span class="block text-xs text-muted-foreground">#{{entry.ref.slice(7)}} · {{entry.service}}</span>{{entry.title}}</span></Button>
 </Collapsible>
 <DesignGaps :gaps="doc.links?.gaps"/>
 <p v-if="doc.links?.changes" class="text-sm text-muted-foreground">本需求已登记 {{Object.keys(doc.links.changes).length}} 项变更<span v-if="doc.links.operations"> · {{Object.keys(doc.links.operations).length}} 条接口修订</span></p>
<nav aria-label="章节导航">
 <h3>本篇设计</h3>
 <button v-for="chapter in chapters" :key="chapter.id" class="row" :aria-current="chapter.id===selected?'location':null" @click="pick(chapter)">{{chapter.title}}</button>
</nav>
<template v-if="references.length">
 <h3>实现依据</h3>
 <button v-for="item in references" :key="item.id" class="row" @click="inspectReference(item)"><small>{{kinds[item.kind]}}</small> {{item.title}}</button>
</template>
<template v-if="steps.length && (decision || chapterSteps.length < 2)">
 <h3>流程导览</h3>
 <button v-for="step in steps" :key="step.id" class="row" @click="jump(step)">{{step.title}}</button>
</template>
</aside>
<aside v-else-if="current" :key="current.id" class="inspector">
 <p v-if="doc.links?.checks?.[current.id]" class="text-sm font-medium">{{doc.links.checks[current.id]}}</p>
 <p v-for="cell in doc.links?.delivery?.[current.ref]" :key="cell.environment" class="text-sm">{{cell.label || cell.environment}} · {{({no_receipt:'无交付回执',success:'执行成功',failed:'执行失败',pending:'待执行',changed:'内容已变化'})[cell.status] || cell.status}} <span v-if="cell.run_id">#{{cell.run_id}}</span></p>
 <p v-if="evidenceLabel(current,doc.links)" class="text-sm font-medium">{{evidenceLabel(current,doc.links)}}</p>
<template v-if="view!=='doc'">
 <button v-if="currentStep && currentStep.title!==current.title" class="step-link" @click="jump(currentStep)">{{currentStep.title}}<ChevronRight :size="14"/></button>
 <h2>{{current.title}}</h2>
 <p v-if="current.kind==='edge'">{{lookup(current.from)}} → {{lookup(current.to)}}</p>
 <MarkdownContent v-if="current.text || currentStep?.text" :content="current.text || currentStep.text" label="节点说明"/>
 <nav v-if="stepTables.length" aria-label="当前步骤的数据表" class="step-tables">
  <button v-for="table in stepTables" :key="table.id" @click="inspectReference(table)">{{table.title}}<ChevronRight :size="14"/></button>
 </nav>
</template>
<section v-for="noteItem in businessNotes" :key="noteItem.id" class="business-note">
 <button @click="pick(noteItem)">{{noteItem.title}}<ChevronRight :size="15"/></button>
 <MarkdownContent :content="noteItem.text" :label="noteItem.title"/>
</section>
<Collapsible v-if="current.ref || implementation.length" class="evidence" :default-open="!businessNotes.length && !current.text && !currentStep?.text">
 <CollapsibleTrigger>实现与引用<ChevronRight :size="15"/></CollapsibleTrigger>
 <CollapsibleContent>
 <p v-if="current.ref">{{current.ref}}</p>
 <Button v-if="target" variant="outline" size="sm" @click="openWorkspace(...target)">查看{{kinds[current.kind]}}详情<ChevronRight/></Button>
 <button v-for="item in implementation" :key="item.id" class="row" @click="inspectReference(item)"><small>{{kinds[item.kind]}}</small> {{item.title}}</button>
 </CollapsibleContent>
</Collapsible>
</aside>
</template>
</DesignSplit>
</template>
</div>
</template>
<style scoped>
.design{--accent-ink:#2356b6;display:flex;flex-direction:column;gap:10px;min-width:0;min-height:0;height:100%;overflow-wrap:anywhere}
.outline-pane{--accent-ink:#2852cf}
:global(.dark .design),:global(.dark .outline-pane){--accent-ink:#a8c0ff}
.viewtabs,.viewtabs button,.guide{display:flex;align-items:center;gap:8px}
.design-nav{display:flex;align-items:center;border-bottom:1px solid var(--border);gap:12px;flex:none}
.design-nav::before{content:"";order:1;height:18px;width:1px;background:var(--border);flex:none}
.viewtabs{order:2;overflow:auto;gap:18px}
.viewtabs button{height:40px;white-space:nowrap;cursor:pointer;border-bottom:2px solid transparent;padding:0 5px;font-size:14px;color:var(--muted-foreground)}
.viewtabs button[aria-current]{border-color:var(--accent-ink);color:var(--accent-ink)}.viewtabs button:hover{color:var(--accent-ink)}
.panes{background:var(--card);display:grid;grid-template-columns:minmax(0,1fr) clamp(220px,20%,288px);min-height:420px;flex:1;border:1px solid var(--border);border-radius:12px;overflow:hidden}
.surface{min-width:0;min-height:0;display:flex;flex-direction:column}
.guide{overflow:auto;flex:none;font-size:13px;padding:7px 12px;border-bottom:1px solid var(--border)}
.guide button,.back{display:flex;align-items:center;color:var(--muted-foreground);cursor:pointer}
.guide button{flex:none;padding:6px 10px;border-radius:6px}
.guide button:hover,.guide [aria-current],.back:hover{color:var(--accent-ink);background:var(--muted)}
.guide [aria-current]{font-weight:600}
.back{gap:4px;margin-bottom:15px}
aside,article{padding:18px;overflow:auto;font-size:14px;min-width:0}
.outline-pane{overflow:auto;overflow-wrap:anywhere;overscroll-behavior:contain}
.outline-pane h3{font-size:12px;color:var(--muted-foreground);margin:6px 7px}
.outline-pane button+h3{border-top:1px solid var(--border);padding-top:12px}
.outline-pane .row:focus-visible{outline:2px solid var(--ring);outline-offset:-2px}
.inspector{border-left:1px solid var(--border)}
.panes:not(.reading){grid-template-columns:minmax(0,1fr) clamp(300px,26%,380px)}
.design-split .surface,.design-split .inspector,.design-split .table-details{height:100%;max-height:none;min-height:0;border:0}
.business-note,.evidence{border-top:1px solid var(--border);margin-top:16px;padding-top:14px}
.business-note button,.step-link,.journey button,.evidence>button{cursor:pointer}
.business-note button,.step-link{display:flex;align-items:center;gap:4px;text-align:left;margin-bottom:6px;font-weight:600}
.business-note button:hover,.step-link,.evidence>button{color:var(--accent-ink)}
.business-note svg,.journey svg{flex:none}
.step-link,.evidence>button{font-size:13px;display:flex;align-items:center;gap:6px}
.evidence>button[aria-expanded=true]{margin-bottom:10px}
.evidence>button[aria-expanded=true] svg{transform:rotate(90deg)}
.step-tables{margin:8px 0 14px;display:grid;gap:4px}
.step-tables button{display:flex;align-items:center;gap:4px;font:13px/1.7 monospace;cursor:pointer;color:var(--accent-ink);text-align:left}
.step-tables button:hover{text-decoration:underline}
.journey{margin:18px 0;border-top:1px solid var(--border)}
.journey button{display:grid;grid-template-columns:minmax(120px,22%) 1fr 16px;align-items:center;gap:12px;width:100%;text-align:left;padding:15px 8px;border-bottom:1px solid var(--border);line-height:1.75}
.journey strong,.journey svg{color:var(--accent-ink)}
.journey button:hover{background:var(--muted)}
@media(max-width:930px){.panes:not(.reading){grid-template-columns:minmax(0,1fr)}}
@media(max-width:650px){.journey button{grid-template-columns:minmax(0,1fr) 16px;gap:4px}.journey span{grid-row:2}.journey svg{grid-column:2;grid-row:1/3}}
article{padding:clamp(18px,3vw,44px)}
h2,h3{font-weight:600}h2{font-size:18px;margin:6px 0 12px}article h2{font-size:24px}
h3{font-size:14px;margin-bottom:9px}h3:not(:first-child){margin-top:19px}
.row{display:block;width:100%;text-align:left;padding:9px 7px;margin:2px 0;cursor:pointer;font-size:13px;border-radius:7px}
.row:hover,.row.active{background:color-mix(in srgb,#527cf1 11%,transparent);color:var(--accent-ink)}
small,aside p,article p,.empty p{color:var(--muted-foreground);font-size:13px;margin-bottom:12px}
.writing{display:grid;grid-template-columns:1fr 1fr;overflow:auto;gap:24px;padding:10px 0}.writing>*{min-width:0}
.empty{margin:auto;text-align:center;padding:64px 0}.empty svg{margin:auto;color:var(--accent-ink);margin-bottom:20px}
.history{grid-template-columns:230px minmax(0,1fr)}
.diff{margin-top:25px}pre{white-space:pre-wrap;overflow-wrap:anywhere;padding:12px;font:13px/1.75 monospace}
@media(max-width:930px){.panes{grid-template-columns:minmax(0,1fr);grid-template-rows:minmax(380px,1fr) auto;overflow:auto}.inspector{grid-column:1/-1;max-height:210px;border-top:1px solid var(--border)}}
.reading .inspector{background:color-mix(in srgb,var(--muted) 42%,var(--card));padding:22px 14px}
.reading .inspector h3{margin:0 6px 9px;color:var(--muted-foreground);font-size:13px}
.reading .inspector>h3{margin-top:16px;padding-top:16px;border-top:1px solid var(--border)}
.reading .row[aria-current]{background:color-mix(in srgb,var(--accent-ink) 9%,transparent);color:var(--accent-ink);font-weight:600}
.reading article{padding:clamp(20px,2.4vw,36px) clamp(22px,4.2vw,72px);width:100%;max-width:1020px;margin:0 auto}
.reading article h2{margin:0 0 12px;font-size:clamp(22px,2vw,30px);letter-spacing:-.03em;line-height:1.35}
.reading article :deep(.description-body){font-size:15px;line-height:1.85}
.reading article :deep(h3){margin:24px 0 10px;font-size:18px}
.reading article :deep(table){width:100%;display:table}
.reading article :deep(th){text-align:left;background:var(--muted);font-size:13px}
.reading article :deep(td){font-size:14px;vertical-align:top}
.reading article :deep(code){font-size:90%;background:var(--muted);padding:2px 4px;border-radius:4px}
@media(max-width:930px){
 .panes.reading{display:flex;flex-direction:column-reverse}
 .reading .surface{flex:1;min-height:300px}
 .reading .inspector{flex:none;max-height:140px;padding:8px;border:0;border-bottom:1px solid var(--border)}
 .reading nav{display:flex;overflow:auto}
 .reading nav .row{width:auto;white-space:nowrap;margin:0}
 .reading .inspector>button,.reading .inspector h3{display:none}
}
@media(max-width:650px){.panes:not(.reading),.writing{display:flex;flex-direction:column}.panes:not(.reading) .surface{height:480px;flex:none}.inspector{max-height:none}.viewtabs{gap:8px}.reading article{padding:16px}.reading article :deep(table){display:block}}
</style>
