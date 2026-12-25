import test from 'node:test'
import assert from 'node:assert/strict'
import {loopStageIndex,loopTone,loopStatusText,loopCanAdvance,loopScopeRows,loopCurrent,loopRelatedApplications,loopApplicationRows,loopDeliveryScope} from './workLoop.js'
test('工作项范围保留每个原编号，跟进只可选择本人授权应用的就绪代码和制品',()=>{
 const code={id:71,kind:'code',status:'ready',owner:'alice',service:'bus'}
 const changes=[code,{...code,id:70,kind:'nacos'},{...code,id:72,status:'draft'},{...code,id:73,owner:'bob'},{...code,id:74,kind:'artifact',service:'job'},{...code,id:75,kind:'extension'}]
 const rows=loopDeliveryScope(changes,{owner:'alice',grant:{spec:{applications:['bus']}}})
 assert.deepEqual(rows.map(row=>row.change.id),[71,70,72,73,74,75])
 assert.deepEqual(rows.map(row=>row.reason),['','需联合交付','尚未就绪','其他提交人','超出授权应用','需联合交付'])
 assert.deepEqual(loopDeliveryScope(changes.slice(0,2)).map(row=>row.reason),['','需联合交付'])
})
test('自动推进只处理仍有效的运行中任务',()=>{
 const task={state:'running',stage:'delivery',paused:false,revoked:false}
 assert.equal(loopCanAdvance(task),true)
 assert.equal(loopCanAdvance({...task,delivery_context:{decision:{decision:'uncertain'}}}),false)
 for(const state of ['blocked','waiting_human','developing','awaiting_acceptance','completed'])assert.equal(loopCanAdvance({...task,state}),false)
 assert.equal(loopCanAdvance({...task,paused:true}),false)
 assert.equal(loopCanAdvance({...task,revoked:true}),false)
})
test('展示授权目标公共分支，不把源提交当成目标',()=>{
 assert.deepEqual(loopScopeRows({policies:{bus:{code_policy:{mode:'integration',target_branch:'master-dev-optimize'},build_variant:{name:'dev'}}}}),[{app:'bus',target:'master-dev-optimize',mode:'公共分支',variant:'dev'}])
 const old={number:1,state:'success'},current={number:2,state:'developing'}
 assert.equal(loopCurrent({iterations:[old,current]}),current)
 assert.deepEqual(old,{number:1,state:'success'})
})
test('应用候选只来自有效代码和制品变更，按稳定标识去重',()=>{
 const changes=[{service:'bus',kind:'code',status:'ready'},{service:'bus',kind:'code',status:'draft'},{service:'job',kind:'artifact',status:'ready'},{service:'old',kind:'code',status:'archived'},{service:'canceled',kind:'code',status:'canceled'},{service:'sql-only',kind:'mysql',status:'ready'}]
 assert.deepEqual(loopRelatedApplications(changes),['bus','job'])
 assert.deepEqual(loopRelatedApplications(),[])
})
test('刷新候选和目录不扩大原授权、不丢失目录中已缺失的原授权应用',()=>{
 const grantApplications=['bus','removed-from-catalog'],before=[...grantApplications]
 const rows=loopApplicationRows([{service:'new-related',kind:'code',status:'ready'}],[{name:'bus',display_name:'总平台'},{name:'unrelated',display_name:'无关应用'}],grantApplications)
 assert.deepEqual(rows,[{name:'new-related',label:'new-related',related:true},{name:'bus',label:'总平台',related:false},{name:'removed-from-catalog',label:'removed-from-catalog',related:false}])
 assert.deepEqual(grantApplications,before)
})

test('跟进摘要与详情使用同一阶段，阻塞和未知阶段不显示为成功',()=>{
 assert.equal(loopStageIndex('代码与制品准备'),loopStageIndex('preparation'))
 assert.equal(loopStageIndex('交付与回归'),loopStageIndex('delivery'))
 assert.equal(loopStageIndex('unknown'),-1)
 assert.equal(loopTone('blocked'),'danger')
 assert.equal(loopTone('completed'),'ok')
 assert.equal(loopTone('unknown'),'mute')
 assert.equal(loopStatusText({status:'blocked',stage:'delivery'}),'需要处理')
})
