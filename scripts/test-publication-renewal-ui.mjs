// Run the built console offline. All requests including submissions are intercepted.
import assert from 'node:assert/strict'
import {readFile} from 'node:fs/promises'
import path from 'node:path'
const {chromium}=await import(process.env.PLAYWRIGHT_MODULE||'playwright')
const base='http://127.0.0.1:9800',dist=path.resolve(process.env.CONSOLE_UI_DIST||'web/dist')
const browser=await chromium.launch({headless:true,executablePath:process.env.CHROME_PATH})
try{for(const stage of ['same','changed','create','blocked']){
const page=await browser.newPage({viewport:{width:1440,height:960}}),errors=[],unexpected=[],writes=[]
page.on('pageerror',e=>errors.push(e.message));page.on('dialog',d=>d.dismiss())
await page.addInitScript(()=>sessionStorage.clear())
const memo='1. 人工更新外部菜单\n2. 核对是否生效\n<script>window.__memoExecuted=true</script>'
const work={id:7,title:'菜单需求',kind:'requirement',owner:'alice',source:'manual'}
const changes=[{id:1,title:'更新外部菜单',kind:'manual',reference:memo,status:'ready',owner:'alice'},{id:2,title:'下次人工操作',kind:'manual',reference:'本次不处理',status:'ready',owner:'alice'}]
page.setDefaultTimeout(7000)
let previews=0
await page.route('**/*',async route=>{
 const req=route.request(),url=new URL(req.url()),p=url.pathname.replace(/^\/api\/plugins\/(research|deploy)/,''),method=req.method(),reply=json=>route.fulfill({json})
 if(url.origin!==base)return route.abort()
 if(/^\/api\/plugins\/(research|deploy)\/ui$/.test(url.pathname))return route.fulfill({body:await readFile(path.join(dist,url.pathname.includes('research')?'research.html':'deploy.html')),contentType:'text/html'})
 if(/\/assets\/[^/]+\.(js|css)$/.test(url.pathname))return route.fulfill({body:await readFile(path.join(dist,'assets',path.basename(url.pathname))),contentType:url.pathname.endsWith('.js')?'text/javascript':'text/css'})
 if(!['fetch','xhr'].includes(req.resourceType()))return route.abort()
 if(method==='GET'){
  if(p==='/api/me')return reply({username:'alice',role:'admin',auth_enabled:true})
  if(p==='/api/plugins')return reply([{name:'research'},{name:'deploy'}])
  if(p==='/api/services'||p==='/api/delivery/templates')return reply([])
  if(p==='/api/environments')return reply([{name:'test',display_name:'测试',purpose:'test'}])
  if(p==='/api/work-items')return reply([work])
  if(p==='/api/changes')return reply(changes)
  if(p==='/api/research/overview')return reply({actor:'alice',aliases:['alice'],connections:[]})
  if(p==='/api/delivery/runs/page')return reply({items:[],total:0,page:1,page_size:20})
  return reply([])
 }
 const body=req.postDataJSON();writes.push({p,body})
 if(p==='/api/delivery/draft-plan'){
  const selected=body.selected_change_ids||[1,2],cs=changes.filter(c=>selected.includes(c.id))
  return reply({strategy_kind:'standard',strategy_version:1,template:{id:0,name:'标准交付',mode:'version'},scope:{type:'work_items',work_items:[work],changes:cs,excluded_change_ids:changes.filter(c=>!selected.includes(c.id)).map(c=>c.id)},nodes:cs.map(c=>({id:'manual-'+c.id,kind:'manual',name:c.title,instructions:c.reference,change_ids:[c.id]})),blockers:[],warnings:[]})
 }

 if(p==='/api/delivery/preview'){
   previews++
   const digest=previews>1&&stage==='changed'?'new':'initial'
   return reply({template:{name:'标准交付'},environment:{name:'test',display_name:'测试',purpose:'test'},scope:{type:'work_items',work_items:[work],changes},services:[],nodes:body.nodes,
    blockers:previews>1&&stage==='blocked'?['目标不可用']:[],warnings:[],preflight_token:'proof-'+previews,preflight_expires:previews===1?1:Math.floor(Date.now()/1000)+600,
    execution_digest:digest,publication_review:{context:'stable',items:changes.map(c=>({...c,summary:c.id===2?(digest==='new'?'核对菜单和权限':'核对菜单'):'',digest:c.id===2?digest:'stable'}))}})
 }
 if(['/api/delivery/publications','/api/delivery/runs'].includes(p))return route.fulfill({status:503,json:{error:'模拟提交后响应丢失'}})
 unexpected.push(method+' '+p);return route.fulfill({status:404,json:{error:'unexpected fixture route'}})
})
const button=name=>page.getByRole('button',{name,exact:true})
try{

 await page.goto(base+'/api/plugins/deploy/ui?scenario='+stage+'#/orchestration?work_item=7&environment=test')
 await page.getByRole('checkbox',{name:'交付变更 #2',exact:true}).waitFor()
 await button('下一步：内容与步骤').click()
 await button('预检范围、制品与目标').click()
 const submit=button(stage==='create'?'仅创建执行单':'按清单发布')
 await submit.click()
 const submissions=()=>writes.filter(w=>['/api/delivery/publications','/api/delivery/runs'].includes(w.p))
 if(stage==='blocked'){
   await page.getByText('目标不可用',{exact:false}).first().waitFor()
   assert.equal(submissions().length,0)
   console.log(stage,'no submission')
   continue
 }
 if(stage==='changed'){
   const dialog=page.getByRole('alertdialog')
   await dialog.waitFor()
   const text=await dialog.innerText()
   assert.match(text,/修改 #2/)
   assert.doesNotMatch(text,/#1/)
   assert.match(text,/上次：核对菜单/)
   assert.match(text,/本次：核对菜单和权限/)
   assert.equal(submissions().length,0)
   if(process.env.REVIEW_SCREENSHOT)await page.screenshot({path:process.env.REVIEW_SCREENSHOT,animations:'disabled'})
   await dialog.getByRole('button',{name:'取消'}).click()
   await submit.click()
   await dialog.getByRole('button',{name:'确认',exact:true}).click()
 }
 await page.getByText('模拟提交后响应丢失',{exact:false}).first().waitFor()
 const [sent]=submissions()
 assert.equal(sent.p,stage==='create'?'/api/delivery/runs':'/api/delivery/publications')
 assert.equal(sent.body.preflight_token,'proof-'+(stage==='changed'?4:2))
 assert.equal(sent.body.nodes.length,2)
 await submit.click()
 await page.getByText('提交结果待核对',{exact:false}).first().waitFor()
 assert.equal(submissions().length,1)
 console.log(stage, 'previews',previews,'submits',submissions().length,sent.body.preflight_token)
 assert.deepEqual(errors,[])
 assert.deepEqual(unexpected,[])
} catch(e) {console.error((await page.locator('body').innerText()).slice(-900),errors,unexpected,writes.map(w=>w.p));throw e}
finally{await page.close()}
}}finally{await browser.close()}
