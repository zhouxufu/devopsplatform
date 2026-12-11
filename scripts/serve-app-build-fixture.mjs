// Isolated UI acceptance fixture for 应用与构建 and its sub-pages.
// Synthetic records only: every mutation is rejected, no repository/build/host is touched.
import http from 'node:http'
import {readFile} from 'node:fs/promises'
import path from 'node:path'
const port=Number(process.env.APP_BUILD_FIXTURE_PORT||19861),dist=path.resolve('web/dist'),calls=[],rejected=[]
const now=Math.floor(Date.now()/1000)
const me={username:'alice',display_name:'研发同学',role:'admin',auth_enabled:true,enabled:true}
const environments=[{name:'dev',display_name:'开发',purpose:'development'},{name:'test',display_name:'测试',purpose:'test'},{name:'prod',display_name:'生产',purpose:'production',protected:true,approvers:'qa'}]
const services=[
 {name:'estate-order',application_id:'app-order',display_name:'订单中心',artifact_type:'jar',build_tool:'maven',maven_executable:'auto',maven_goals:'clean package',artifact_glob:'target/*.jar',git_url:'https://code.example.invalid/estate/order.git',branch:'master',tags:['核心','交易'],steps:[]},
 {name:'estate-portal',application_id:'app-portal',display_name:'门户前端',artifact_type:'static',build_tool:'command',build_cmd:'npm ci && npm run build',artifact_glob:'dist',git_url:'https://code.example.invalid/estate/portal.git',branch:'main',tags:['前端'],steps:[]},
 {name:'estate-gis',application_id:'app-gis',display_name:'GIS 服务',artifact_type:'image',image_name:'registry.example.invalid/estate/gis',build_tool:'maven',git_url:'https://code.example.invalid/estate/gis.git',branch:'release',tags:['Java 整包'],steps:[]},
 {name:'estate-report',application_id:'app-report',display_name:'报表服务',artifact_type:'java-bundle',build_tool:'command',build_cmd:'bash deploy/jpom/build-release.sh',artifact_glob:'build/jpom-release',git_url:'https://code.example.invalid/estate/report.git',branch:'main',tags:[],steps:[]},
 ...Array.from({length:24},(_,i)=>({name:'estate-batch-'+String(i+1).padStart(2,'0'),application_id:'app-batch-'+i,display_name:'批处理任务 '+(i+1),artifact_type:i%3?'jar':'image',build_tool:i%3?'gradle':'maven',image_name:i%3?'':'registry.example.invalid/estate/batch-'+i,git_url:'https://code.example.invalid/estate/batch-'+i+'.git',branch:'main',tags:i%4?['后端']:['核心','后端'],steps:[]})),
]
const runStatus=['success','failed','success','running','canceled','success']
const runs=Array.from({length:46},(_,i)=>({id:900-i,service:services[i%4].name,number:46-i,version:'9f2c1a'+(i%10),branch:['master','main','release','feature/menu'][i%4],actor:['alice','bob','carol'][i%3],status:runStatus[i%6],started_at:now-3600*(i+1),ended_at:now-3600*(i+1)+180,created_at:now-3600*(i+1),artifact_id:runStatus[i%6]==='success'?300-i:0,stages:[{name:'拉取源码',status:'success'},{name:'编译',status:runStatus[i%6]==='failed'?'failed':runStatus[i%6]==='success'?'success':'running'},{name:'归档制品',status:runStatus[i%6]==='success'?'success':'waiting'}]}))
const artifacts=Array.from({length:18},(_,i)=>({id:300-i,service:services[i%4].name,kind:i%4===1?'static-archive':i%4===2?'oci-image':'jar',version:'9f2c1a'+(i%10),digest:'sha256:'+String(i).padStart(4,'a').repeat(16),size:64*1024*1024*(i+1),source:'pipeline-run',source_id:900-i,metadata:{branch:['master','main','release'][i%3]},published_environments:i%2?['test']:[],created_at:now-3600*(i+1)}))
const targets={}
for(const s of services.slice(0,4))targets[s.name]=environments.slice(0,s.name==='estate-gis'?2:3).map((e,i)=>({service:s.name,environment:e.name,display_name:e.display_name,protected:!!e.protected,target_type:s.artifact_type==='static'?'ssh-static':s.artifact_type==='image'?'docker-host':'ssh-jar',host_group:e.name+'-group',hosts:[e.name+'-01',e.name+'-02'].slice(0,i%2+1),remote_dir:'/opt/'+s.name,start_cmd:'systemctl start '+s.name,stop_cmd:'systemctl stop '+s.name,health_url:'http://127.0.0.1:8080/health',strategy:'rolling',batch_size:2,max_parallel:1,deploy_config:{java_mode:'managed',java_version:'21',java_port:'8080'}}))
const releases=Array.from({length:12},(_,i)=>({id:700-i,service:services[i%4].name,artifact_id:300-i,version:'9f2c1a'+(i%10),environment:environments[i%3].name,actor:['alice','bob'][i%2],approver:i%2?'qa':'',status:['success','running','pending_approval','failed','success','waiting_next_batch'][i%6],started_at:now-1800*(i+1),created_at:now-1800*(i+1),succeeded:i%6===0?2:0,failed:i%6===3?1:0,total:2,deploy_ids:[500-i,501-i],target_snapshot:targets[services[i%4].name]?.find(t=>t.environment===environments[i%3].name)}))
const deploys=Array.from({length:16},(_,i)=>({id:500-i,service:services[i%4].name,release_id:700-i,environment:environments[i%3].name,host:(environments[i%3].name)+'-0'+(i%2+1),status:['success','running','failed','success'][i%4],started_at:now-1800*(i+1),ended_at:now-1800*(i+1)+60,version:'9f2c1a'+(i%10)}))
const summary=services.map((s,i)=>({name:s.name,latest_run:runs.find(r=>r.service===s.name)||null,latest_artifact:artifacts.find(a=>a.service===s.name)||null,environments:targets[s.name]||(i%5?[]:[{environment:'test',display_name:'测试',ready:false}]),delivery:{runner:'local',variable_groups:[],build_environment:{mode:'local'}}}))
const paged=(items,u)=>{const page=Math.max(1,Number(u.searchParams.get('page'))||1),size=Number(u.searchParams.get('page_size'))||20;return {items:items.slice((page-1)*size,page*size),total:items.length,page,page_size:size,total_exact:true}}
const server=http.createServer(async(req,res)=>{
 const u=new URL(req.url,'http://fixture'),original=u.pathname,p=original.replace(/^\/api\/plugins\/[^/]+/,'')
 const json=(body,status=200)=>{res.writeHead(status,{'Content-Type':'application/json','Cache-Control':'no-store'});res.end(JSON.stringify(body))}
 if(original==='/__fixture/status')return json({calls,rejected})
 calls.push(req.method+' '+original+u.search)
 if(req.method!=='GET'){rejected.push(original);return json({error:'Fixture rejects mutations'},405)}
 if(p==='/api/me')return json(me)
 if(p==='/api/plugins')return json([['research','研发工作台'],['deploy','部署平台'],['logs','日志查询'],['monitor','监控大盘']].map(([name,display])=>({name,display,url:'/api/plugins/'+name+'/ui'})))
 if(p==='/api/resources/setup')return json({completed:true,environments})
 if(p==='/api/environments')return json(environments)
 if(p==='/api/services')return json(services)
 if(p==='/api/services/summary')return json(summary)
 if(p==='/api/registry/applications')return json(services.slice(0,4).map(s=>({application_id:s.application_id,name:s.name,display_name:s.display_name,identifier:s.name,sources:['deploy']})))
 if(p==='/api/connections')return json([{name:'demo-git',kind:'git',config:{auth_mode:'https'},secret_configured:true}])
 if(p==='/api/hosts')return json(environments.flatMap(e=>[1,2].map(i=>({name:e.name+'-0'+i,environment:e.name,addr:'192.0.2.'+(i+10)+':22',user:'deployer',credential_configured:true}))))
 if(p==='/api/host-groups')return json(environments.map(e=>({name:e.name+'-group',environment:e.name,hosts:[e.name+'-01',e.name+'-02']})))
 if(p==='/api/variable-groups')return json([{name:'build-common',description:'公共构建参数（模拟）',keys:['JAVA_HOME','MAVEN_OPTS']}])
 if(p==='/api/runners')return json([{name:'local',kind:'local',enabled:true,labels:'java21,docker'}])
 if(p==='/api/steps')return json([])
 if(p==='/api/users')return json([{username:'alice',display_name:'研发同学',enabled:true},{username:'qa',display_name:'测试同学',enabled:true}])
 if(p==='/api/pipeline/runs')return json(runs.filter(r=>!u.searchParams.get('service')||r.service===u.searchParams.get('service')).slice(0,30))
 if(p==='/api/pipeline/runs/page'){let rows=runs.filter(r=>r.service===u.searchParams.get('service'));if(u.searchParams.get('status'))rows=rows.filter(r=>r.status===u.searchParams.get('status'));if(u.searchParams.get('q'))rows=rows.filter(r=>(r.version+r.branch+r.actor).includes(u.searchParams.get('q')));return json(paged(rows,u))}
 if(p==='/api/artifacts')return json(artifacts.filter(a=>a.service===u.searchParams.get('service')))
 if(p==='/api/artifacts/page')return json(paged(artifacts.filter(a=>a.service===u.searchParams.get('service')),u))
 if(p==='/api/builds')return json([])
 if(p==='/api/releases')return json(releases.filter(r=>r.service===u.searchParams.get('service')))
 if(p==='/api/release-orders/page')return json(paged(releases.filter(r=>r.service===u.searchParams.get('service')),u))
 if(p==='/api/deploys')return json(deploys.filter(d=>d.service===u.searchParams.get('service')))
 if(/^\/api\/services\/[^/]+\/environments$/.test(p))return json(targets[decodeURIComponent(p.split('/')[3])]||[])
 if(/^\/api\/services\/[^/]+\/delivery$/.test(p))return json({runner:'local',variable_groups:[],git_connection:'demo-git',build_environment:{mode:'container',preset:'maven-jdk21'}})
 if(/^\/api\/services\/[^/]+\/build-environments$/.test(p))return json({documentation_environments:[]})
 if(/^\/api\/services\/[^/]+\/artifact-retention$/.test(p))return json({keep_count:Number(u.searchParams.get('keep_count')||5),total:18,cleaned:0,pending:0,protected:14,candidates:0,candidate_bytes:0,groups:[{scope:'environment',environment:'测试',total:6,protected:5,candidates:0},{scope:'common',total:8,protected:6,candidates:0},{scope:'unknown',total:4,protected:4,candidates:0}]})
 if(/^\/api\/artifacts\/\d+$/.test(p))return json(artifacts.find(a=>a.id===Number(p.split('/').pop()))||{})
 if(/^\/api\/pipeline\/runs\/\d+$/.test(p))return json(runs.find(r=>r.id===Number(p.split('/').pop()))||{})
 if(/^\/api\/pipeline\/runs\/\d+\/log$/.test(p))return json({log:'━━ 拉取源码 ━━\nclone ok\n━━ 编译 ━━\n[INFO] BUILD SUCCESS\n'})
 if(/^\/api\/pipeline\/runs\/\d+\/capabilities$/.test(p))return json({commit:'9f2c1a0',can_retry:true,can_stop:false,runner:'local'})
 if(p.startsWith('/api/'))return json([])
 const entry=original.split('/')[3]
 const file=original==='/'?'shell.html':p==='/ui'?({deploy:'deploy.html',research:'research.html',logs:'logs.html',monitor:'monitor.html'}[entry]||'deploy.html'):/\/assets\/[^/]+\.(css|js)$/.test(original)?'assets/'+path.basename(original):''
 if(file){try{const body=await readFile(path.join(dist,file));res.writeHead(200,{'Content-Type':file.endsWith('.js')?'text/javascript':file.endsWith('.css')?'text/css':'text/html','Cache-Control':'no-store'});return res.end(body)}catch{}}
 json({error:'Not found '+original},404)
})
server.listen(port,'127.0.0.1',()=>console.log('App/build fixture: http://127.0.0.1:'+port+'/api/plugins/deploy/ui#/ (synthetic data only)'))
