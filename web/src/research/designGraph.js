import dagre from '@dagrejs/dagre'

export const names={doc:'文档阅读',arch:'架构全景',flow:'业务流程',seq:'调用时序',code:'代码实现',er:'ER 图',impact:'变更影响'}
export const kinds={section:'设计说明',step:'业务步骤',app:'应用',api:'接口',method:'方法',table:'数据表',field:'字段',config:'配置',change:'变更',test:'测试用例',rule:'规则',edge:'关系'}
export const sorted=items=>[...items].sort((a,b)=>(a.order||0)-(b.order||0))
export const keyOf=x=>x?.kind==='step'?x.id:x?.step
export function decisionFor(items, section){
 const byId = new Map(items.map(item => [item.id, item]))
 const outgoing = new Map()
 for(const edge of items){
  if(edge.kind !== 'edge' || !edge.views?.includes('flow'))continue
  if(!outgoing.has(edge.from))outgoing.set(edge.from, [])
  outgoing.get(edge.from).push(edge)
 }
 const root = section.related?.find(id => {
  const choices = outgoing.get(id) || []
  return choices.length > 1 && choices.some(edge => section.related.includes(edge.to))
 })
 if(!root)return null
 const paths = outgoing.get(root).map(edge => {
  const next = outgoing.get(edge.to)
  const follow = next?.length === 1 && next[0].to !== root && next[0].to !== edge.to ? next[0] : null
  return {edge, result:byId.get(edge.to), follow, end:byId.get(follow?.to)}
 })
 return {source:byId.get(root), paths}
}
export function activePath(decision, selected) {
  return decision?.paths.find(path => path.edge.id === selected) || decision?.paths[0]
}

// The chapter supplies shared rules. Only the active route supplies branch-specific details.
export function designDetails(items, current, decision, selected) {
  const path = activePath(decision, selected)
  const index = new Map(items.map(item => [item.id, item]))
  const related = new Set()
  const excluded = new Set([current.id])
  if (path) {
    excluded.add(decision.source.id)
    for (const route of decision.paths) {
      for (const node of [route.edge, route.result, route.follow, route.end]) {
        if (node) excluded.add(node.id)
      }
    }
    for (const node of [path.edge, path.result, path.follow, path.end]) {
      for (const id of node?.related || []) related.add(id)
    }
  }
  for (const id of current.related || []) related.add(id)
  for (const item of items) {
    if (item.related?.includes(current.id) || item.step === current.id) related.add(item.id)
  }
  const multipleSteps = current.related?.filter(key => index.get(key)?.kind === 'step').length > 1
  const details = []
  for (const id of related) {
    const item = index.get(id)
    if (!item || excluded.has(id) || ['change','section','edge'].includes(item.kind)) continue
    if (item.kind === 'config' && item.ref?.startsWith('schema:')) continue
    if (item.kind === 'step' && (path || multipleSteps)) continue
    details.push(item)
  }
  return details.sort((a,b) => Number(b.kind === 'rule') - Number(a.kind === 'rule'))
}

function definitions(ddl, name){
 const start = ddl.match(/^CREATE\s+TABLE\s+(?:IF NOT EXISTS\s+)?(?:`?\w+`?\.)?`?([\w$]+)`?\s*\(/i)
 if(!start || start[1] !== name)return []
 const parts = []
 let quote = '', depth = 1, offset = start[0].length
 for(let index = offset; index < ddl.length; index++){
  const char = ddl[index]
  if(quote){
   if(char === '\\')index++
   else if(char === quote && ddl[index+1] === quote)index++
   else if(char === quote)quote = ''
   continue
  }
  if(['`',"'",'"'].includes(char))quote = char
  else if(char === '(')depth++
  else if(char === ')')depth--
  if(depth === 0 || (depth === 1 && char === ',')){
   parts.push(ddl.slice(offset,index).trim())
   if(!depth)return parts
   offset = index + 1
  }
 }
 return []
}
function orderedColumns(columns){
 return [...columns].sort((left,right)=>Number(!!right.item)-Number(!!left.item))
}
export function compactDefinition(definition=''){
 return definition.replace(/ CHARACTER SET \w+ COLLATE \w+/i,'')
}
export function columnDisplay(definition,complete){
 const text = compactDefinition(definition).replace(/ COLLATE \w+/i,'')
 const match = complete && text.match(/^([a-z]+(?:\([\d, ]+\))?(?: unsigned)?)(?: (NOT NULL|NULL))?(?: DEFAULT (NULL|-?[\d.]+|'(?:''|\\.|[^'\\])*'|CURRENT_TIMESTAMP(?:\(\d+\))?))?$/i)
 if(!match)return {type:text||'—',nullable:'—',defaultValue:'—'}
 const [,type,nullable,defaultValue] = match
 return {type:type.toUpperCase(),nullable:nullable?.toUpperCase()==='NOT NULL'?'否':'是',defaultValue:defaultValue??'—'}
}
export function fieldDictionary({columns, constraints, source}, tabular=false){
 const format = value => '`'+value.replaceAll('`','')+'`'
 const cell = value => value.replaceAll('|','\\|').replace(/\s*\r?\n\s*/g,' ')
 const fields = orderedColumns(columns).map(column => {
  const definition = compactDefinition(column.definition)
  if(tabular)return '| '+cell(format(column.name))+' **'+cell(definition)+'** | '+cell(column.description||'—')+' |'
  return '**'+column.name+'**  \n'+format(definition)+(column.description?'  \n'+column.description:'')
 })
 if(tabular)fields.unshift('| 字段与类型 | 说明 |','| --- | --- |')
 const indexes = constraints.map(constraint => format(constraint.replaceAll(',',', ')))
 const heading = '### 字段说明 · '+columns.length+'\n\n'+source
 const sections = [heading,fields.join(tabular?'\n':'\n\n')]
 if(indexes.length)sections.push('### 索引与约束 · '+indexes.length, ...indexes)
 return sections.join('\n\n')
}
export function tableStructure(items, table){
 const byId = new Map(items.map(item => [item.id,item]))
 const fields = items.filter(item => item.kind === 'field' && item.table === table.id)
 const snapshot = items.find(item => item.kind === 'config' && item.ref === 'schema:' + table.id)
 const block = snapshot?.text?.match(/^```sql\s*\n([\s\S]*?)\n```\s*$/im)
 const ddl = block?.[1].trim() || ''
 const source = block ? snapshot.text.slice(0,block.index).trim() : ''
 const columns = [], constraints = [], links = []
 for(const part of definitions(ddl, table.ref || table.title)){
  if(/^(?:(?:UNIQUE|FULLTEXT|SPATIAL)\s+)?(?:PRIMARY|FOREIGN|KEY|INDEX|CONSTRAINT|CHECK|UNIQUE)\b/i.test(part)){
   constraints.push(part)
   continue
  }
  const match = part.match(/^(?:`([^`]+)`|([\w$]+))\s+([\s\S]+)$/)
  if(!match){columns.length = 0; constraints.length = 0; break}
  const name = match[1] || match[2]
  const comment = match[3].match(/\s+COMMENT\s+'((?:''|\\.|[^'\\])*)'$/i)
  const definition = match[3].slice(0,comment?.index)
  const item = fields.find(field => field.title === name)
  const description = comment ? comment[1].replace(/''|\\'/g,"'") : item?.text
  columns.push({name,definition,description,item})
 }
 const complete = columns.length > 0
 if(!complete)for(const item of fields){
  const definition = item.ref?.endsWith('.'+item.title) ? '' : item.ref
  columns.push({name:item.title,definition,description:item.text,item})
 }
 const label = item => item.table ? byId.get(item.table)?.title+'.'+item.title : item.title
 for(const edge of items){
  if(edge.kind !== 'edge' || !edge.views?.includes('er'))continue
  const from = byId.get(edge.from), to = byId.get(edge.to)
  if(!from || !to)continue
  const target = (from.table || from.id) === table.id ? to : (to.table || to.id) === table.id ? from : null
  if(target)links.push({id:edge.id,title:edge.title,from:label(from),to:label(to),target})
 }
 const structure = {step:byId.get(table.step),source,columns:orderedColumns(columns),constraints,links,ddl,complete}
 const text = table.text || ''
 const dictionary = complete && text.includes('### 字段说明 · ') ? fieldDictionary(structure,text.includes('| 字段与类型 | 说明 |')) : ''
 const purpose = dictionary && text.endsWith(dictionary) ? text.slice(0,-dictionary.length).trimEnd() : text
 return {...structure,purpose}
}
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
 const endpoints=new Set([id,...items.filter(item=>item.table===id).map(item=>item.id)])
 for(const x of items){
 if(x.id===id){
  for(const k of [x.table,x.from,x.to,...x.related||[]])if(k)nodes.add(k)
 }
 if(x.table===id||x.related?.includes(id))nodes.add(x.id)
 if(x.kind==='edge'&&(x.id===id||endpoints.has(x.from)||endpoints.has(x.to))){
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
 const all=view==='er'?[...nodes,...fields,...edges]:[...edges,...fields,...nodes]
 const exact=all.find(x=>x.id===current?.id)
 if(exact)return exact
 const linked=current?.related?.map(id=>all.find(item=>item.id===id)).find(Boolean)
 if(linked)return linked
 const hit=step&&all.find(item=>keyOf(item)===step)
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
function erTextWidth(label){
 return Array.from(label).reduce((width,char)=>width+(char.codePointAt(0)>127?15:9),0)
}
export function layout(items,view){
 const {nodes,edges,fields}=diagram(items,view)
 if(view==='seq')return sequence(nodes,edges)
 const g=new dagre.graphlib.Graph({multigraph:true})
 const vertical = ['arch','code'].includes(view)
 g.setGraph({rankdir:vertical?'TB':'LR',nodesep:30,ranksep:vertical?56:42,marginx:26,marginy:26,edgesep:28})
 const fieldGroups=new Map(nodes.map(x=>[x.id,fields.filter(f=>f.table===x.id)]))
 const field=new Map(fields.map(x=>[x.id,x.table]))
 const node=id=>field.get(id)||id
 // Prefix external IDs to avoid prototype keys in third-party graph maps.
 const key=id=>'n:'+node(id)
 for(const item of nodes){
  const columns = fieldGroups.get(item.id)
  const width = view==='er' ? Math.max(250, erTextWidth(item.title)+78, ...columns.map(column=>erTextWidth(column.title)+32)) : view==='flow'?164:196
  g.setNode(key(item.id), {width, height:66+32*columns.length})
 }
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
