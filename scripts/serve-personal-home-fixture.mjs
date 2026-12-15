// Supported-browser QA server. Synthetic data only; writes are rejected except the opt-in local personal-disposition proxy.
import http from 'node:http'
import {readFile} from 'node:fs/promises'
import path from 'node:path'
const dist=path.resolve('web/dist'),port=Number(process.env.HOME_FIXTURE_PORT||19825)
const calls=[],writes=[],fixture={taskError:false,deliveryError:false,sourceDelay:0}
const ops=process.env.HOME_OPS_PREVIEW==='1'?await import('./fixtures/operations-preview.mjs'):null
const preview=process.env.HOME_STYLE_PREVIEW==='1'
const plugins=[...(preview?['api-center','devtools']:[]),'research','deploy','dbms','redis','logs','monitor'].map(name=>({name,display:{research:'研发工作台',deploy:'部署平台',dbms:'数据库工作台',redis:'Redis 工作台',logs:'日志查询',monitor:'监控大盘'}[name],url:'/api/plugins/'+name+'/ui'}))
const task={id:'11:qa',source_kind:'delivery',run_id:11,node_id:'qa',kind:'approval',title:'菜单修复 · 测试审批',owner:'dev',environment:'生产',services:['menus'],version:'v1.2',at:1792022400,digest:'fixture-only',status:'pending_approval',assignees:['alice'],stage:'测试审批',next_action:'核对 SQL 与配置变更后审批',progress:'1 / 3'}
const conflict={...task,id:'12:conflict',run_id:12,kind:'exception',title:'订单服务 · 异常待核对',stage:'部署失败',status:'failed',blocked_reason:'健康检查超时，需要核对实例状态',next_action:'查看执行记录核对异常'}
const delivery={...task,id:'delivery:11',read_only:true,title:'菜单修复交付',owner:'alice',status:'running',stage:'等待测试审批',assignees:['qa']}
const sampleWork=['登录态失效后未跳转至登录页','订单导出支持门店筛选','修复支付回调重复入账','结算报表增加退款金额','门店列表分页查询优化','修复优惠券过期时间偏差'].map((title,index)=>({
 id:index+101,title,kind:[0,2,5].includes(index)?'bug':'requirement',source:'manual',assigned_to:'alice',priority:index<2?1:2,status:'open',status_label:'处理中',description:'验证测试环境中的业务流程与回归结果。'
}))
const now=Math.floor(Date.now()/1000)
const sampleLoops=['delivery','preparation','development','acceptance'].map((stage,index)=>{
 const item=sampleWork[index],state=['running','blocked','developing','completed'][index],service=['auth-web','order-api','payment-api','reports'][index]
 const message=['正在测试环境核对登录跳转与会话状态','合入测试分支前需要处理冲突','等待提交本轮开发记录','已完成人工验收'][index]
 return {id:'a'.repeat(31)+index,stage,state,message,owner:'alice',updated_at:now-300*index,authority:'fixture',grant:{spec:{work_item_id:item.id,applications:[service],environment:'test',max_iterations:3}},iterations:[{number:1,change_ids:[]}],events:[{at:now-4500,state:'developing',message:'已授权当前工作项的开发与交付跟进'},{at:now-300*index,state,message}]}
})
const server=http.createServer(async(req,res)=>{
 const url=new URL(req.url,'http://fixture'),original=url.pathname,p=original.replace(/^\/api\/plugins\/[^/]+/,'')
 const json=(body,status=200)=>{res.writeHead(status,{'Content-Type':'application/json','Cache-Control':'no-store'});res.end(JSON.stringify(body))}
 if(process.env.HOME_ATTENTION_BACKEND&&(/^\/api\/research\/(tasks|deliveries|attention)(\/|$)/.test(p)||original==='/__attention/status')){
  const body=req.method==='GET'?undefined:await new Promise(resolve=>{let body='';req.on('data',d=>body+=d);req.on('end',()=>resolve(body))})
  const target=original==='/__attention/status'?'/__fixture/status':p+url.search
  try { const response=await fetch(process.env.HOME_ATTENTION_BACKEND+target,{method:req.method,headers:{'Content-Type':'application/json'},body})
  res.writeHead(response.status,{'Content-Type':'application/json','Cache-Control':'no-store'});res.end(await response.text());return } catch {return json({error:'Local attention fixture is restarting'},503)}
 }
 if(req.method!=='GET'){writes.push(original);return json({error:'Fixture rejects every mutation'},405)}
 if(original==='/__fixture/control'){for(const k of ['taskError','deliveryError'])if(url.searchParams.has(k))fixture[k]=url.searchParams.get(k)==='1';return json(fixture)}
 if(original==='/__fixture/status')return json({calls,writes,fixture})
 if(original.startsWith('/api/'))calls.push(original+url.search)
 if(ops){
  if(original==='/api/me')return json({username:'alice',display_name:'研发同学',role:'admin',auth_enabled:true})
  const applications=[
   ['order-api','订单服务',['deploy','logs','otel']],['menus','菜单服务',['deploy','logs']],
   ['auth-web','认证服务',['otel','logs']],['store-api','门店服务',['manual']],['reports','报表服务',['logs']],['stock-api','库存服务',['deploy','otel']],
  ].map(([name,display_name,sources])=>({application_id:'app-'+name,name,display_name,sources,status:sources.some(s=>s==='manual'||s==='deploy')?'managed':'observed'}))
  if(original==='/api/resources/hosts')return json([{name:'test-node-01',addr:'node-01.example.test',environment:'test',user:'deploy'},{name:'test-node-02',addr:'node-02.example.test',environment:'test',user:'deploy'}])
  if(original==='/api/resources/connections')return json(['mysql','redis','git'].map((kind,i)=>({kind,name:['orders-test','menu-cache','code'][i],endpoint:kind+'.example.test',secret_configured:true,last_check:{status:['passed','stale','unchecked'][i]}})))
  if(original==='/api/resources/environments/workflow-bindings')return json({test:{status:'unbound'},prod:{status:'unbound'}})
  if(original==='/api/resources/environments')return json([{name:'test',display_name:'测试环境',protected:false},{name:'prod',display_name:'生产环境',protected:true}])
  if(['/api/resources/host-groups','/api/resources/variable-groups','/api/resources/runners','/api/resources/resource-groups'].includes(original))return json([])
  if(original==='/api/resources/audit/page')return json({items:[],total:0,page:1})
  if(p==='/api/research/overview')return json({actor:'alice',aliases:['alice'],connections:[{name:'研发协作',public_read_configured:true,account:'alice',auth_status:'connected',credential_saved:true},{name:'测试反馈',auth_status:'unverified'}]})
  if(p.endsWith('/release-rules'))return json({provider:'builtin',rules:[]})
  if(p.endsWith('/release-rules/options'))return json({options:{}})
  if(p.endsWith('/account-hint'))return json({account:''})
  if(original==='/api/registry/applications')return json(applications)
  if(original==='/api/plugins/deploy/api/application-references')return json({complete:true,applications})
  if(original==='/api/plugins/deploy/api/environments')return json([{name:'test',display_name:'测试环境'}])
  if(original==='/api/extensions')return json(['通知中心','质量检查'].map((name,i)=>({manifest:{id:'demo-'+i,name,version:'1.0.'+i,configuration:[],capabilities:[i?'检查测试结果':'推送通知']},state:i?'stopped':'running',enabled:!i})))
  const data=ops.operationsPreview(url)
  if(data!==undefined)return json(data)
 }
 if(original==='/api/plugins')return json(plugins)
 if(p==='/api/me')return json({username:'alice',display_name:'研发同学',role:'member',auth_enabled:true})
 if(p==='/api/users')return json([])
 if(p==='/api/health')return json({ok:true})
 if(p==='/api/resources/setup')return json({completed:true,environments:[{name:'test',display_name:'测试'},{name:'prod',display_name:'生产'}]})
 if(['/api/registry/services','/api/registry/deployments','/api/environments'].includes(p))return json([])
// Application & build page: synthetic services with their summary, catalog and git connections.
if(p==='/api/services')return json([{name:'menus',application_id:'app-menus',display_name:'菜单服务',artifact_type:'jar',build_tool:'maven',git_url:'https://git.example.com/menus.git',branch:'master',tags:['后端']},{name:'order-api',application_id:'app-order',display_name:'订单服务',artifact_type:'image',git_url:'https://git.example.com/order.git',branch:'main',tags:['核心']}])
if(p==='/api/services/summary')return json([{name:'menus',latest_run:{id:11,number:1,status:'success',version:'v1.2'},latest_artifact:{id:77,version:'v1.2'},environments:[{name:'prod',display_name:'生产',ready:true}],delivery:{}},{name:'order-api',latest_run:{id:12,number:2,status:'failed',version:'v1.1'},latest_artifact:null,environments:[{name:'test',display_name:'测试',ready:false}],delivery:{}}])
if(p==='/api/registry/applications')return json([{application_id:'app-menus',display_name:'菜单服务',identifier:'menus',sources:['deploy']},{application_id:'app-order',display_name:'订单服务',identifier:'order-api',sources:['deploy','logs']}])
if(p==='/api/connections')return json([])
 if(p==='/api/research/overview')return json({actor:'alice',aliases:['alice'],connections:[]})
 if(p==='/api/research/work-items/sources')return json([])
 if(p==='/api/research/deliveries'&&url.searchParams.get('scope')==='work-loop'){
  const items=(preview?sampleLoops:[]).map(loop=>{
   const spec=loop.grant.spec,item=sampleWork.find(work=>work.id===spec.work_item_id)
   return {id:'work-loop:'+loop.id,work_loop_id:loop.id,work_item_id:item.id,kind:'work-loop',title:item.title,status:loop.state,stage:loop.stage,environment:spec.environment,services:spec.applications,progress:'第 1 轮',updated_at:loop.updated_at}
  }).filter(item=>url.searchParams.get('attention')!=='archived'&&(!url.searchParams.get('status')||item.status===url.searchParams.get('status'))&&(item.title+item.services+item.environment).includes(url.searchParams.get('q')||''))
  return json({items,total:items.length,page:1})
 }
 if(preview){
  if(p==='/api/research/work-items/page')return json({items:sampleWork,total:sampleWork.length,page:1,people:{},products:{}})
  if(p==='/api/work-loops')return json(sampleLoops.filter(loop=>String(loop.grant.spec.work_item_id)===url.searchParams.get('work_item_id')))
  if(p.startsWith('/api/work-loops/'))return json(sampleLoops.find(loop=>p.endsWith('/'+loop.id))||{})
  if(p.endsWith('/tracking'))return json({deliveries:[],versions:[]})
  if(p.endsWith('/delivery-records'))return json({items:[]})
  if(p.endsWith('/delivery-content'))return json({changes:[]})
  if(sampleWork.some(item=>p==='/api/research/work-items/'+item.id))return json({item:sampleWork.find(work=>p.endsWith('/'+work.id)),activity:[]})
 }
 if(p==='/api/research/work-items/page')return json({items:process.env.HOME_ATTENTION_BACKEND?[{id:101,kind:'bug',external_id:'26820',title:'这个按他们的走',source:'platform',status_label:'处理中'},{id:102,kind:'bug',external_id:'26696',title:'用户需求 AI 总结与测试环境交付追踪',source:'platform',status_label:'处理中'}]:[],total:process.env.HOME_ATTENTION_BACKEND?2:0,page:1,people:{},products:{}})
 if(p==='/api/research/tasks'){
  if(fixture.taskError)return json({error:'模拟待办服务暂不可用'},503)
  let items=[conflict,task,...(preview?[{...task,id:'13:review',kind:'manual',title:'核对订单导出的 SQL 变更',environment:'测试',services:['order-api'],next_action:'确认影响范围'}]:[])];for(const key of ['id','kind'])if(url.searchParams.get(key))items=items.filter(t=>t[key]===url.searchParams.get(key))
  if(url.searchParams.get('q'))items=items.filter(t=>t.title.includes(url.searchParams.get('q')))
  return json({items,total:items.length,page:1})
 }
 if(preview&&p==='/api/research/deliveries'&&!url.searchParams.get('id')&&!fixture.deliveryError){
  const items=[delivery,{...delivery,id:'delivery:14',title:'认证服务已部署至测试环境',status:'success',stage:'部署完成',environment:'测试',services:['auth-web']},{...delivery,id:'delivery:15',title:'门店列表回归通过',status:'success',stage:'回归完成',environment:'测试',services:['store-api']}]
  return json({items,total:items.length,page:1})
 }
 if(p==='/api/research/deliveries')return fixture.deliveryError?json({error:'模拟交付进度不可用'},503):json({items:url.searchParams.has('id')&&url.searchParams.get('id')!==delivery.id?[]:[delivery],total:1,page:1})
 if(p==='/api/research/deliveries/delivery/11')return json({summary:task,run:{id:11,status:'pending_approval',digest:task.digest,plan:{template:{name:'标准交付'},environment:{name:'prod',display_name:'生产'},scope:{work_items:[],changes:[]},nodes:[{id:'qa',kind:'approval',name:'测试审批',approvers:['alice']}]},steps:[{node_id:'qa',kind:'approval',name:'测试审批',status:'pending',reviews:[]}]},releases:[]})
 if(p==='/api/research/deliveries/delivery/12')return json({summary:conflict,run:{id:12,status:'failed',steps:[]},releases:[]})
 if(!ops&&p==='/ui'&&/^\/api\/plugins\/(logs|monitor|dbms|redis)\//.test(original)){
  res.writeHead(200,{'Content-Type':'text/html'});return res.end('<!doctype html><title>工作区保活测试夹具</title><label>查询条件<input aria-label="查询条件"></label><p>仅用于窗口保活验证，不连接任何真实资源</p><script>parent.postMessage({type:"context.visibility",service:false,environment:false},location.origin)</script>')
 }
 // Serve each plugin's own built entry so a workspace shows that plugin's page, not another one's.
 const entry={dbms:'workbench.html',redis:'workbench.html',research:'research.html',deploy:'deploy.html','api-center':'api-center.html',logs:'logs.html',monitor:'monitor.html',devtools:'devtools.html'}[original.split('/')[3]]
 let file=original==='/'?'shell.html':p==='/ui'?(entry||'research.html'):/\/assets\/[^/]+\.(css|js)$/.test(original)?'assets/'+path.basename(original):''
 if(file){try{const body=await readFile(path.join(dist,file));res.writeHead(200,{'Content-Type':file.endsWith('.js')?'text/javascript':file.endsWith('.css')?'text/css':'text/html','Cache-Control':'no-store'});res.end(body);return}catch{}}
 json({error:'Unimplemented fixture route '+original},404)
})
ops?.streamPreview(server)
server.listen(port,'127.0.0.1',()=>console.log('Personal home fixture: http://127.0.0.1:'+port+(process.env.HOME_ATTENTION_BACKEND?' (local personal-disposition writes only)':' (all mutations rejected)')))
