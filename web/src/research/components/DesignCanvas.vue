<script setup>
import {computed,nextTick,onMounted,onBeforeUnmount,ref,watch} from 'vue'
import {Minus,Plus,Scan,Table2,Box,Braces,Network,GitPullRequest,ShieldCheck,ClipboardCheck} from '@lucide/vue'
import {Button} from '../../shared/shadcn-ui.js'
import {layout,kinds,peers} from '../designGraph.js'
const props=defineProps({items:Array,view:String,selected:String})
defineEmits(['select'])
const graph=computed(()=>layout(props.items,props.view))
const links=computed(()=>peers(props.items,props.selected))
const icons={table:Table2,api:Braces,app:Box,change:GitPullRequest,rule:ShieldCheck,test:ClipboardCheck,method:Braces}
const box=ref(null),scale=ref(1),manual=ref(false)
const style=n=>({left:n.x+'px',top:n.y+'px',width:n.w+'px',height:n.h+'px'})
function center(){
 const b=box.value,g=graph.value
 if(!b)return
 const card=g.cards.find(c=>c.id===props.selected||c.fields?.some(f=>f.id===props.selected))
 const p=card?{x:card.x+card.w/2,y:card.y+card.h/2}:g.lines.find(l=>l.id===props.selected)
 if(p){b.scrollLeft=p.x*scale.value-b.clientWidth/2;b.scrollTop=p.y*scale.value-b.clientHeight/2}
}
function fit(explicit=false){
 const b=box.value
 if(!b)return
 const g=graph.value
 scale.value=Math.max(explicit?0.03:0.8,Math.min(1.12,(b.clientWidth-4)/g.w,(b.clientHeight-4)/g.h))
 nextTick(center)
}
function zoom(d){manual.value=true;scale.value=Math.max(.1,Math.min(2,scale.value+d));nextTick(center)}
function pan(e){
 if(e.pointerType==='touch'||e.button!==0||e.target.closest('button,.line'))return
 const b=box.value,x=e.clientX+b.scrollLeft,y=e.clientY+b.scrollTop
 b.setPointerCapture(e.pointerId)
 b.onpointermove=v=>{b.scrollLeft=x-v.clientX;b.scrollTop=y-v.clientY}
 b.onlostpointercapture=()=>{b.onpointermove=null}
}
let observer
onMounted(()=>{observer=new ResizeObserver(()=>{if(!manual.value)fit()});observer.observe(box.value)})
onBeforeUnmount(()=>observer?.disconnect())
watch(graph,()=>{manual.value=false;nextTick(()=>fit())})
watch(()=>props.selected,()=>nextTick(center))
</script>
<template>
<div class="stage">
<div class="viewport" ref="box" @pointerdown="pan">
<div class="frame" :style="{width:graph.w*scale+'px',height:graph.h*scale+'px'}">
<div class="world" :style="{width:graph.w+'px',height:graph.h+'px',transform:'scale('+scale+')'}">
<svg :width="graph.w" :height="graph.h">
<defs><marker v-for="(color,id) in {normal:'#94a3b8',selected:'#4469ee'}" :id="'design-'+id" viewBox="0 0 10 10" refX="10" refY="5" markerWidth="6" markerHeight="6" orient="auto"><path d="M0 0L10 5L0 10Z" :fill="color"/></marker></defs>
<template v-if="view==='seq'"><line v-for="c in graph.cards" :key="c.id" :x1="c.x+c.w/2" :x2="c.x+c.w/2" :y1="c.y+c.h" :y2="graph.h-18" stroke="#a6b4ce" stroke-dasharray="6 5"/></template>
<g v-for="e in graph.lines" :key="e.id" class="line" :class="{lit:links.links.has(e.id)}" @click="$emit('select',e.id)">
<path :d="e.path" fill="none" stroke-width="18" stroke="transparent"/>
<path :d="e.path" fill="none" class="stroke" :marker-end="'url(#design-'+(links.links.has(e.id)?'selected':'normal')+')'"/></g>
</svg>
<button v-for="(e,i) in graph.lines" :key="e.id" class="link" :class="{lit:links.links.has(e.id),chosen:selected===e.id}" :title="e.title" @click="$emit('select',e.id)" :style="{left:e.x+'px',top:e.y+'px'}">{{view==='seq'?(i+1)+' · ':''}}{{e.title}}</button>
<div v-for="c in graph.cards" :key="c.id" class="card" :class="{lit:links.nodes.has(c.id)||c.fields?.some(f=>links.nodes.has(f.id)||f.id===selected),chosen:c.id===selected}" :style="style(c)">
<button class="heading" @click="$emit('select',c.id)" :title="c.title">
<span class="glyph" :class="c.kind"><component :is="icons[c.kind]||Network" :size="18"/></span>
<span class="min-w-0"><b>{{c.title}}</b><small>{{c.ref||kinds[c.kind]}}</small></span>
</button>
<button v-for="f in c.fields" :key="f.id" class="col" :class="{lit:links.nodes.has(f.id),chosen:f.id===selected}" :title="f.title+' '+(f.ref||'')" @click="$emit('select',f.id)"><b>{{f.title}}</b><small>{{f.ref}}</small></button>
</div></div></div></div>
<div class="tools"><span>点击节点或连线查看关联</span><Button size="icon" variant="ghost" title="缩小" @click="zoom(-.15)"><Minus/></Button>{{Math.round(scale*100)}}%<Button size="icon" variant="ghost" title="放大" @click="zoom(.15)"><Plus/></Button><Button size="icon" variant="ghost" title="适应画布" @click="fit(true)"><Scan/></Button></div>
</div>
</template>
<style scoped>
.stage{flex:1;min-height:0;display:flex;flex-direction:column;overflow:hidden}
.viewport{overflow:auto;display:flex;flex:1;min-height:0;cursor:grab;background:radial-gradient(color-mix(in srgb,var(--muted-foreground) 22%,transparent) .85px,transparent 1px) 0 0/17px 17px,color-mix(in srgb,var(--muted) 50%,var(--background))}
.viewport:active{cursor:grabbing}.frame{flex:none;margin:auto;overflow:hidden}.world{position:relative;transform-origin:0 0;user-select:none}
.line,.world button{cursor:pointer}.stroke{stroke:#94a3b8;stroke-width:1.7}.line:hover .stroke,.line.lit .stroke{stroke:#4469ee;stroke-width:2.6}
.card,.link{position:absolute;background:var(--background);box-shadow:0 0 0 1px var(--border),0 2px 4px #2037580b;border-radius:10px}
.card.lit,.card:hover,.link.lit{box-shadow:0 0 0 1.5px #88a3f6}
.card.chosen{box-shadow:0 0 0 2px #4267e9,0 0 0 6px #4167ec15}
.heading,.col{display:flex;width:100%;align-items:center;gap:10px;text-align:left;height:66px;padding:0 12px}
.glyph{width:31px;height:31px;display:grid;place-items:center;background:#5474ed18;color:var(--accent-ink);border-radius:8px;flex:none}
.glyph.table,.glyph.test{background:#0ab99118;color:#129b80}.glyph.method,.glyph.config{background:#985aff19;color:#9065e4}
.card b,.card small,.link{display:block;overflow:hidden;white-space:nowrap;text-overflow:ellipsis}
.card b{font-weight:600;font-size:14px}.card small{font-size:12px;color:var(--muted-foreground);margin-top:3px}
.col{height:32px;justify-content:space-between;border-top:1px solid var(--border);font-family:monospace}.col b{font-weight:400;font-size:13px}
.link{transform:translate(-50%,-50%);max-width:155px;padding:3px 8px;border-radius:5px;font-size:12px}
.col.lit,.col:hover,.card.chosen .heading,.link.lit,.link:hover{color:var(--accent-ink);background:color-mix(in srgb,#5179ec 10%,var(--background));border-radius:6px}
.link.chosen,.col.chosen{background:#345be0;color:white}.col.chosen small{color:inherit}
.tools{display:flex;align-items:center;gap:6px;border-top:1px solid var(--border);font-size:12px;color:var(--muted-foreground);padding:5px 9px}.tools span{margin-right:auto}
</style>
