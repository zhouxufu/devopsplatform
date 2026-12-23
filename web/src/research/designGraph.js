import dagre from '@dagrejs/dagre'

export const names={doc:'文档阅读',arch:'架构全景',flow:'业务流程',seq:'调用时序',code:'代码实现',er:'ER 图',impact:'变更影响'}
export const kinds={section:'设计说明',step:'业务步骤',app:'应用',api:'接口',method:'方法',table:'数据表',field:'字段',config:'配置',change:'变更',test:'测试用例',rule:'规则',edge:'关系'}
export const sorted=items=>[...items].sort((a,b)=>(a.order||0)-(b.order||0))
export const keyOf=x=>x?.kind==='step'?x.id:x?.step
export function diagram(items,view){
 const edges=items.filter(x=>x.kind==='edge'&&x.views?.includes(view))
 const ids=new Set(edges.flatMap(x=>[x.from,x.to]))
 for(const x of items)if(x.views?.includes(view)&&x.kind!=='edge')ids.add(x.id)
 if(view==='er')for(const x of items)if(x.kind==='field'&&ids.has(x.id))ids.add(x.table)
 const nodes=items.filter(x=>ids.has(x.id)&&!(view==='er'&&x.kind==='field'))
 const fields=items.filter(x=>view==='er'&&x.kind==='field'&&ids.has(x.table))
 return {nodes,edges,fields}
}
export function viewKeys(items){
 return Object.keys(names).filter(v=>v==='doc'||diagram(items,v).nodes.length>0)
}
export function peers(items,id){
 const links=new Set(),nodes=new Set()
 for(const x of items){
 if(x.id===id){
  for(const k of [x.table,x.from,x.to,...x.related||[]])if(k)nodes.add(k)
 }
 if(x.table===id||x.related?.includes(id))nodes.add(x.id)
 if(x.kind==='edge'&&[x.from,x.to,x.id].includes(id)){
  links.add(x.id);nodes.add(x.from);nodes.add(x.to)
 }
 }
 return {links,nodes}
}
export function contextStep(items,current,prior){
 if(!current)return ''
 if(keyOf(current))return keyOf(current)
 const nearby=peers(items,current.id)
 const options=new Set(items.filter(x=>nearby.links.has(x.id)||nearby.nodes.has(x.id)).map(keyOf).filter(Boolean))
 if(options.has(prior))return prior
 return options.size===1?[...options][0]:''
}
export function locate(items,view,current,step){
 if(view==='doc')return current
 const {nodes,edges,fields}=diagram(items,view)
 const all=[...edges,...fields,...nodes]
 const exact=all.find(x=>x.id===current?.id)
 if(exact)return exact
 const hit=step&&all.find(x=>keyOf(x)===step)
 if(hit)return hit
 const related=current&&peers(items,current.id)
 return all.find(x=>related?.nodes.has(x.id))||nodes[0]
}
export function changesBetween(before,after){
 const a=new Map(before.map(x=>[x.id,x])),b=new Map(after.map(x=>[x.id,x]))
 return [...new Set([...a.keys(),...b.keys()])].filter(k=>JSON.stringify(a.get(k))!==JSON.stringify(b.get(k))).map(id=>({id,old:a.get(id),next:b.get(id)}))
}
function sequence(nodes,edges){
 const cards=nodes.map((x,i)=>({...x,x:24+i*232,y:20,w:196,h:66}))
 const axis=id=>cards.find(x=>x.id===id).x+98
 const lines=edges.map((l,i)=>{
  const x=axis(l.from),end=axis(l.to),y=142+i*78
  if(x===end)return {...l,path:'M'+x+' '+y+'h78v26h-78',x:x+40,y:y-17}
  return {...l,path:'M'+x+' '+y+'H'+end,x:(x+end)/2,y:y-17}
 })
 return {cards,lines,w:Math.max(260,nodes.length*232+32),h:150+edges.length*78}
}
export function layout(items,view){
 const {nodes,edges,fields}=diagram(items,view)
 if(view==='seq')return sequence(nodes,edges)
 const g=new dagre.graphlib.Graph({multigraph:true})
 g.setGraph({rankdir:['arch','code'].includes(view)?'TB':'LR',nodesep:44,ranksep:86,marginx:32,marginy:36,edgesep:28})
 const fieldGroups=new Map(nodes.map(x=>[x.id,fields.filter(f=>f.table===x.id)]))
 const field=new Map(fields.map(x=>[x.id,x.table]))
 const node=id=>field.get(id)||id
 // Prefix external IDs to avoid prototype keys in third-party graph maps.
 const key=id=>'n:'+node(id)
 for(const x of nodes)g.setNode(key(x.id),{width:view==='er'?246:196,height:66+32*fieldGroups.get(x.id).length})
 for(const e of edges)g.setEdge(key(e.from),key(e.to),{width:Math.min(152,24+e.title.length*13),height:28,labelpos:'c'},'e:'+e.id)
 dagre.layout(g)
 const cards=nodes.map(x=>{const {x:cx,y,width:w,height:h}=g.node(key(x.id));return {...x,x:cx-w/2,y:y-h/2,w,h,fields:fieldGroups.get(x.id)}})
 const lines=edges.map(e=>{
  const line=g.edge(key(e.from),key(e.to),'e:'+e.id)
  const pts=line.points.map(p=>({...p}))
  for(const [id,i,near] of [[e.from,0,1],[e.to,pts.length-1,pts.length-2]]){
   if(!field.has(id))continue
   const box=cards.find(c=>c.id===node(id))
   pts[i].x=box.x+(pts[near].x>box.x+box.w/2?box.w:0)
   pts[i].y=box.y+82+32*box.fields.findIndex(f=>f.id===id)
  }
  return {...e,x:line.x,y:line.y,path:'M'+pts.map(p=>p.x+','+p.y).join('L')}
 })
 return {cards,lines,w:g.graph().width,h:g.graph().height}
}

// A design reference is a locator, not proof that the target was delivered.
// Never navigate to arbitrary URLs provided by a document or its author.
export function resourceLink(item){
 if(!item?.ref)return null
 const ref=item.ref
 let m
 if(item.kind==='app'&&/^[A-Za-z0-9_][A-Za-z0-9_.-]*$/.test(ref))
  return ['deploy','#/svc/'+encodeURIComponent(ref)]
 if(item.kind==='change'&&(m=/^change:([1-9]\d*)$/.exec(ref)))
  return ['deploy','#/changes?tab=changes&item='+m[1]]
 if(item.kind==='test'&&(m=/^scenario:([1-9]\d*)$/.exec(ref)))
  return ['api-center','#/test-cases?scope=scenario&case='+m[1]]
 if(item.kind==='api'&&(m=/^api:([\w.-]+):([\w.-]+):([1-9]\d*):(.+)$/.exec(ref)))
  return ['api-center','#/documents?'+new URLSearchParams({service:m[1],environment:m[2],snapshot:m[3],operation:m[4]})]
 return null
}
