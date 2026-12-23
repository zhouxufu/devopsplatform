<script setup>
import {computed,onBeforeUnmount,ref,watch} from 'vue'
import {useRoute,useRouter,onBeforeRouteLeave,onBeforeRouteUpdate} from 'vue-router'
import {ListTree,ArrowLeft,BookOpen,Layers,Workflow,GitCompare,CodeXml,Database,Network,History,Plus,SquarePen,ChevronLeft,ChevronRight,RefreshCw} from '@lucide/vue'
import {Button,Input,Textarea,Popover,PopoverTrigger,PopoverContent} from '../../shared/shadcn-ui.js'
import {confirmDialog} from '../../shared/shadcnFeedback.js'
import MarkdownContent from '../../shared/components/MarkdownContent.vue'
import DesignCanvas from '../components/DesignCanvas.vue'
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
const doc=computed(()=>history.value||latest.value)
const items=computed(()=>sorted(doc.value?.items||[]))
const current=computed(()=>items.value.find(x=>x.id===selected.value))
const target=computed(()=>resourceLink(current.value))
const tabs=computed(()=>viewKeys(items.value))
const steps=computed(()=>items.value.filter(x=>x.kind==='step'))
const stepId=ref(''),outlineOpen=ref(false)
watch(outlineOpen,open=>{if(!open)search.value=''})
const index=computed(()=>steps.value.findIndex(x=>x.id===stepId.value))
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
 selected.value=x.id
 stepId.value=contextStep(items.value,x,stepId.value)
 if(!candidates.value.some(c=>c.id===x.id))view.value='doc'
}
function show(v){
 const target=locate(items.value,v,current.value,stepId.value)
 view.value=v;search.value='';selected.value=target?.id||''
 if(v!=='doc'&&stepId.value&&contextStep(items.value,target,stepId.value)!==stepId.value){
 info.value='此视图未关联当前步骤，已定位到可用节点。';stepId.value=keyOf(target)||''
 }else {info.value='';if(v!=='doc'&&!stepId.value)stepId.value=contextStep(items.value,target,'')}
}
function jump(s){
 stepId.value=s.id;selected.value=s.id
 if(view.value!=='doc'&&!candidates.value.some(x=>keyOf(x)===s.id)){show('doc');info.value='当前图未关联此步骤，已打开步骤说明。';return}
 show(view.value)
}
function reset(){view.value='doc';search.value='';stepId.value='';selected.value='';pick(items.value.find(x=>x.kind==='section')||items.value[0])}
async function load(preserve=false){
 const ticket=++seq,prev=selected.value
 busy.value=true;error.value='';history.value=null;compare.value=false
 try{
 const [item,data]=await Promise.all([api('work-items/'+id.value),api(path.value+'?history=true')])
 if(ticket!==seq)return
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
 const prior=await api(path.value+'?revision='+revision)
 if(ticket===seq){history.value=prior;compare.value=true;reset()}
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
 const data=await api(path.value+'?history=true')
 conflict.value=data
 error.value+='。请核对服务器版本和当前草稿，未自动重新提交。'
 }catch{error.value+='。未能读取当前版本，请保留草稿。'}
 }
 }finally{busy.value=false}
}
const remoteItem=computed(()=>conflict.value?.items?.find(x=>x.id===draft.value?.id))
async function readConflict(){
 busy.value=true
 try{conflict.value=await api(path.value+'?history=true')}catch(e){error.value=e.message}finally{busy.value=false}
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
<div v-for="d in changes" :key="d.id" class="diff"><h3>{{d.id}} · {{!d.old?'新增':!d.next?'移除':'修改'}}</h3><pre v-if="d.old" class="bg-red-500/10">{{detail(d.old)}}</pre><pre v-if="d.next" class="bg-emerald-500/10">{{detail(d.next)}}</pre></div></div>
</div>
<div v-else-if="doc&&!items.length" class="empty"><BookOpen/><h2>此工作项还没有设计文档</h2><p>让 Agent 为工作项 #{{id}} 生成技术设计，或从一段说明开始。</p><Button v-if="doc.can_edit" :disabled="busy" @click="edit()">新建设计文档</Button></div>
<template v-else-if="items.length">
<div class="design-nav">
<Popover v-model:open="outlineOpen">
<PopoverTrigger as-child><Button variant="ghost" size="sm" class="shrink-0" title="搜索目录和流程步骤"><ListTree/>目录</Button></PopoverTrigger>
<PopoverContent align="start" :side-offset="8" :collision-padding="12" aria-label="设计目录" class="w-80 max-h-[min(65dvh,var(--reka-popover-content-available-height))] p-3">
<Input v-model="search" aria-label="搜索目录" placeholder="搜索名称或标识"/>
<div class="outline-pane">
<template v-if="steps.length&&!search.trim()"><h3>流程导览</h3>
<button class="row" v-for="(s,i) in steps" :key="s.id" :class="{active:stepId===s.id}" @click="jump(s);outlineOpen=false">{{i+1}}　{{s.title}}</button></template>
<h3>{{search.trim()?'搜索结果':view==='doc'?'文档目录':'图中内容'}}</h3>
<button class="row" v-for="x in filtered" :key="x.id" :class="{active:x.id===selected}" @click="x.kind==='step'?jump(x):pick(x);outlineOpen=false"><small>{{kinds[x.kind]}}</small> {{x.title}}</button>
<p v-if="!filtered.length" class="text-muted-foreground">没有匹配的内容</p>
</div>
</PopoverContent>
</Popover>
<div class="viewtabs"><button v-for="v in tabs" :key="v" :aria-current="view===v?'page':null" @click="show(v)"><component :is="icons[v]" :size="16"/>{{names[v]}}</button></div>
</div>
<div class="panes">
<main class="surface">
<div v-if="steps.length" class="guide"><Button size="icon" variant="ghost" :disabled="index<=0" title="上一步" @click="jump(steps[index-1])"><ChevronLeft/></Button>{{index>=0?(index+1)+' / '+steps.length+'　'+steps[index].title:'从第一步开始'}}<Button size="icon" variant="ghost" title="下一步" :disabled="index===steps.length-1" @click="jump(steps[index+1])"><ChevronRight/></Button></div>
<article v-if="view==='doc'&&current"><small>{{kinds[current.kind]}} · {{current.id}}</small><h2>{{current.title}}</h2>
<p v-if="current.ref">{{current.ref}}</p><MarkdownContent v-if="current.text" :content="current.text" label="设计正文"/>
<p v-if="current.kind==='edge'">{{lookup(current.from)}} → {{lookup(current.to)}}</p>
<div class="flex gap-2 flex-wrap mt-5"><Button v-for="v in relatedViews" :key="v" variant="outline" @click="show(v)">{{names[v]}} <ChevronRight/></Button></div>
</article>
<DesignCanvas v-else-if="view!=='doc'" :items="items" :view="view" :selected="selected" @select="key=>pick(items.find(x=>x.id===key))"/>
</main>
<aside v-if="current" class="inspector">
<template v-if="view!=='doc'"><small>{{kinds[current.kind]}} · {{current.id}}</small><h2>{{current.title}}</h2>
<p>{{current.ref}}</p><p v-if="current.kind==='edge'">{{lookup(current.from)}} → {{lookup(current.to)}}</p>
<MarkdownContent v-if="current.text" :content="current.text" label="节点说明"/></template>
<Button v-if="target" variant="outline" size="sm" @click="openWorkspace(...target)">查看{{kinds[current.kind]}}详情<ChevronRight/></Button>
<h3>关联内容 · {{links.length}}</h3>
<button v-for="x in links" :key="x.id" class="row" @click="pick(x)"><small>{{kinds[x.kind]}}</small> {{x.title}}</button>
<p v-if="!links.length">此项暂无关联</p>
</aside>
</div>
</template>
</div>
</template>
<style scoped>
.design{--accent-ink:#2852cf;display:flex;flex-direction:column;gap:14px;min-width:0;min-height:0;height:100%;overflow-wrap:anywhere}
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
.guide{justify-content:center;font-size:13px;padding:6px;border-bottom:1px solid var(--border)}
aside,article{padding:18px;overflow:auto;font-size:14px;min-width:0}
.outline-pane{overflow:auto;overflow-wrap:anywhere;overscroll-behavior:contain}
.outline-pane h3{font-size:12px;color:var(--muted-foreground);margin:6px 7px}
.outline-pane button+h3{border-top:1px solid var(--border);padding-top:12px}
.outline-pane .row:focus-visible{outline:2px solid var(--ring);outline-offset:-2px}
.inspector{border-left:1px solid var(--border)}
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
@media(max-width:650px){.design{height:auto}.panes,.writing{display:flex;flex-direction:column}.surface{height:480px}.inspector{max-height:none}.viewtabs{gap:8px}.guide{justify-content:space-between}}
</style>
