import test from 'node:test'
import assert from 'node:assert/strict'
import {changeBlocker,overviewGroups,jobDetails} from './workChangeOverview.js'
test('overview preserves identities, applications, draft status and original payloads',()=>{
 const rows=[{id:1,kind:'code',service:'a',reference:'shared'},{id:2,kind:'code',service:'b',reference:'shared'},{id:3,kind:'mysql',service:'a',status:'draft',sql:{content:'-- comment\nUPDATE t SET value=2 WHERE id=1;'}},{id:4,kind:'manual',reference:'人工确认'}]
 const before=JSON.stringify(rows),groups=overviewGroups(rows)
 assert.deepEqual(groups.map(g=>g.changes.map(c=>c.id)),[[1,3],[2],[4]])
 assert.equal(groups[0].changes[1],rows[2]);assert.equal(JSON.stringify(rows),before)
 assert.deepEqual(overviewGroups(rows,{application:'a',kind:'mysql',query:'UPDATE t'}).flatMap(g=>g.changes.map(c=>c.id)),[3])
 assert.deepEqual(overviewGroups(rows,{query:'not found'}),[])
})
test('state filters intersect with application, kind and keyword; ordinary drafts remain distinct',()=>{
 const entries=[{id:1,title:'修复',service:'orders',kind:'code',status:'draft'},
  {id:2,title:'修复',service:'orders',kind:'mysql',status:'draft'},
  {id:3,title:'修复',service:'other',kind:'code',status:'draft',delivery_ownership:{mode:'draft'}},
  {id:4,title:'修复',service:'orders',kind:'code',status:'ready',reference:'branch'}]
 const ids=options=>overviewGroups(entries,options).flatMap(group=>group.changes.map(change=>change.id))
 assert.deepEqual(ids({application:'orders',kind:'code',query:'修复',state:'blocked'}),[1])
 assert.deepEqual(ids({application:'orders',state:'draft'}),[1,2])
 assert.deepEqual(ids({state:'ready'}),[4])
 assert.equal(changeBlocker(entries[1]),'')
})

test('任务标题与变更标题相同时直接显示 Handler 和手动周期，搜索只覆盖展示字段', () => {
 const job = {kind:'xxl_job', title:'同步', xxl_job:{action:'create', config:{
  jobDesc:'同步', executorHandler:'syncIndexJob', scheduleType:'NONE', executorParam:'internalArgument'
 }}}
 assert.deepEqual(jobDetails(job), [['Job 名称','syncIndexJob'],['执行周期','仅手动触发']])
 for (const query of ['syncindexjob','手动触发']) assert.equal(overviewGroups([job],{query}).length,1)
 assert.deepEqual(overviewGroups([job],{query:'internalArgument'}),[])
})

test('修改、启停和创建引用都区分原有配置、缺失值和实际调度方式', () => {
 const details = xxl_job => Object.fromEntries(jobDetails({kind:'xxl_job',xxl_job}))
 const target = {target_handler:'priorJob', target_title:'同步'}
 for (const action of ['enable','disable','update']) {
  assert.deepEqual(details({...target,action}), {'任务标题':'同步','Job 名称':'priorJob','执行周期':'沿用原周期'})
 }
 assert.equal(details({action:'enable',created_by_change_id:9})['关联任务'],'由变更 #9 创建')
 assert.equal(details(undefined)['执行周期'],'未提供调度信息')
 const update = config => details({...target,action:'update',config})
 assert.equal(update({executorHandler:'nextJob'})['Job 名称'],'nextJob')
 assert.equal(update({scheduleType:'FIX_RATE',scheduleConf:'120'})['执行周期'],'每 120 秒')
 assert.equal(update({scheduleType:'CRON',scheduleConf:'0 0 8 * * ?'})['执行周期'],'Cron 0 0 8 * * ?')
 assert.equal(update({scheduleConf:'300'})['执行周期'],'沿用原调度方式 · 300')
})
