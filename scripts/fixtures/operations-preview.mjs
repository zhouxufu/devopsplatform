import {WebSocketServer} from '../../web/node_modules/ws/wrapper.mjs'

const services=['order-api','menus']
const environment='test'
const now=Date.now()
const seconds=Math.floor(now/1000)
const events=Array.from({length:36},(_,index)=>{
 const [level,message]=[
  ['INFO','GET /api/orders · 200 · 42 ms'],
  ['DEBUG','OrderRepository 读取订单明细，命中缓存'],
  ['WARN','InventoryClient 库存服务响应较慢，耗时 840 ms'],
  ['INFO','OrderService 订单状态已更新'],
  ['ERROR','PaymentCallback 支付回调超时，等待重试\nTimeoutException: upstream did not respond'],
  ['INFO','GET /api/menus · 200 · 18 ms'],
 ][index%6]
 return {ts:now-(36-index)*1428,event_id:'preview-'+index,service:services[Number(index%6===5)],environment,host:'test-node-01',level,message,trace_id:'a'.repeat(32)}
})
const machine={agent_id:'test-node-01',environment,cpu:32.8,mem_used:6.4,mem_total:16,disk_used:55,disk_total:128,net_rx_kbs:152,net_tx_kbs:78}
const points=Array.from({length:16},(_,index)=>{
 const scale=1+Math.sin(index*1.8)*.24+Math.sin(index*.8)*.2
 return {minute:now-(15-index)*60000,cpu:32*scale,mem_used:6+index*.05,counts:{ERROR:index%4,WARN:index%5+1,INFO:Math.round(60*scale),OTHER:7},cnt:Math.round(120*scale),avg:.063*scale,p50:.038*scale,p95:.134*scale,p99:.192*scale,max:.25*scale,ok:119,total:120,val:.32*scale}
})
export function streamPreview(server){
 const socket=new WebSocketServer({server,path:'/api/plugins/logs/api/tail'})
 socket.on('connection',client=>events.slice(-15).forEach(hit=>client.send(JSON.stringify({type:'log',hit}))))
}
export function operationsPreview(url){
 const [,plugin,raw]=url.pathname.match(/^\/api\/plugins\/(logs|monitor|dbms|redis)\/api\/(.+)/)||[]
 if(!plugin)return
 const route=raw.replace(/^workbench\/(redis|dbms)\//,'')
 const redis=plugin==='redis'
 const query=url.searchParams
 const data={
  services:plugin==='logs'?Object.fromEntries(services.map(name=>[name,{}])):plugin==='monitor'?services:services.map(name=>({name})),
  environments:['dbms','redis'].includes(plugin)?[{name:environment,display_name:'测试环境'}]:[environment],
  search:{hits:events.filter(hit=>(!query.get('q')||hit.message.includes(query.get('q')))&&['service','level','environment','host'].every(key=>!query.get(key)||query.get(key).split(',').includes(hit[key])))},
  stats:{disk_used:740000000,retention_days:14,services:{'order-api':12890,menus:8392},agents:[{id:'test-node-01',name:'test/test-node-01',online:true,last_seen:seconds,events:21282,dropped:0,queue_depth:0,spool_bytes:0}]},
  alerts:[{id:1,name:plugin==='logs'?'支付回调异常':'订单接口响应时间',type:'latency',service:services[0],environment,window_min:3,min_sample:10,quantile:.99,threshold:300,enabled:true,level:'ERROR',keyword:'支付',window_sec:60},{id:2,name:'菜单服务错误率',type:'error_rate',service:services[1],environment,window_min:3,min_sample:10,quantile:.99,threshold:5,enabled:false,level:'WARN'}],
  'alerts/status':{1:{firing:true,last_fire:seconds-600}},
  'alert-notifications':[],
  'avail-rules':[{service:services[0],environment,name:'http.server.request.duration',ok_codes:['200','201'],ignore_codes:['404']}],
  'arthas/targets':[],instances:['test-node-01'],metrics:{points},machines:[machine],'machine-series':points,
  'otlp/services':services,'otlp/names':['process_cpu_utilization','jvm.memory.used','http.server.request.duration'],
  'otlp/interfaces':[{iface:'/api/orders',cnt:7652}],'otlp/iface-attrs':[{meth:'GET',status:'200'}],
  'otlp/series':query.get('name')==='jvm.memory.used'?points.map(point=>({...point,val:point.val*1e10})):points,
  'otlp/availability':points,'otlp/quantiles':points,
  'otlp/traces/recent':[{trace_id:'a'.repeat(32),environment,service:services[0],start_ms:now-40000,total_ms:420,spans:2,errors:1}],
  'otlp/trace':[{span_id:'a',name:'GET /api/orders',service:services[0],start_ms:now-40000,dur_ms:420},{span_id:'b',parent_id:'a',name:'PaymentCallback',service:services[0],start_ms:now-39920,dur_ms:300,status:2}],
  'debug-sql':{events:[],suggestions:{},has_more:false},
  policy:{query_approval:false,change_approval:true},
  connections:[{name:redis?'cache-test':'orders-test',environment,kind:redis?'redis':'mysql',config:{database:'orders',db:0}}],
  changes:['ready','draft'].map((status,index)=>({id:155-index,kind:redis?'redis':'mysql',status,owner:'alice',service:services[0],title:redis?['更新订单缓存策略','清理过期索引'][index]:['订单表增加支付时间索引','修正门店名称'][index]})),
  'delivery/runs':['success','failed'].map((status,index)=>({id:28-index,owner:'alice',status,created_at:seconds-400,plan:{environment:{name:environment},reason:'测试数据维护',nodes:[]},steps:[]})),
  'query-requests':[],'data-sync/tasks':[],'services/order-api/resources':{requirements:[]},
 }
 return Object.hasOwn(data,route)?data[route]:[]
}
