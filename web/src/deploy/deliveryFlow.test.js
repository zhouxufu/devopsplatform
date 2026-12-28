import test from 'node:test'
import assert from 'node:assert/strict'
import {deliveryFlow,deliveryStateLabel,deliveryHash} from './deliveryFlow.js'
test('settled preparation nodes and terminal exceptions do not invite replay',()=>{
 const steps=[{kind:'manual',status:'manual_done'},{kind:'code-prepare',status:'blocked'}]
 assert.equal(deliveryFlow({preparation:true,status:'blocked',steps}).index,2)
 assert.equal(deliveryStateLabel({record:{execution_id:42,status:'completed_with_exceptions'}}),'含人工处置')
 assert.equal(deliveryStateLabel({record:{execution_id:43,status:'success',manual_evidence:true}}),'含人工确认')
 assert.equal(deliveryStateLabel({record:{execution_id:44,status:'running',review_receipt:true}}),'结果待核对')
 assert.equal(deliveryFlow({status:'rejected'}).index,3)
 assert.doesNotMatch(deliveryFlow({status:'failed'}).next,/自动更新/)
 assert.doesNotMatch(deliveryStateLabel({record:{execution_id:42,status:'new_internal_token'}}),/new_internal_token/)
})
test('准备完成只进入预检，不表示发布成功',()=>{
 const run={id:8,status:'success',preparation:true}
 assert.equal(deliveryFlow(run).index,3)
 assert.equal(deliveryFlow(run).complete,false)
 assert.equal(deliveryStateLabel(run),'准备完成 · 尚未发布')
 assert.match(deliveryHash(run),/preparation=8/)
 assert.match(deliveryHash({run_id:9}),/run=9/)
})
test('阻塞显示在原代码节点，审批与执行有独立阶段',()=>{
 const blocked={status:'blocked',plan:{preparation_request:{}},steps:[{kind:'manual',status:'success'},{kind:'code-prepare',status:'blocked'}]}
 assert.equal(deliveryFlow(blocked).index,2)
 assert.equal(deliveryStateLabel(blocked),'代码准备待处理')
 assert.equal(deliveryFlow({status:'pending_approval'}).index,3)
 assert.equal(deliveryFlow({status:'running'}).index,4)
 assert.equal(deliveryFlow({status:'success'}).complete,true)
})
test('准备草稿不把表单步骤误标为范围已确认或代码已完成',()=>{
 assert.equal(deliveryFlow(null,1).index,0)
 assert.equal(deliveryFlow(null,2).index,0)
 assert.equal(deliveryFlow(null,3).index,3)
})
test('准备和正式执行使用同一记录入口，接续由执行回执决定',()=>{
 const record={id:33,preparation_id:33,execution_id:34,status:'success',next_action:'查看执行结果',can_continue_preparation:false}
 const prep={id:33,preparation:true,status:'success',record}
 assert.equal(deliveryStateLabel(prep),'执行完成')
 assert.equal(deliveryFlow(prep).next,'查看执行结果')
 assert.equal(deliveryFlow(prep).complete,true)
 assert.equal(deliveryFlow(prep).index,4)
 assert.equal(deliveryHash(prep),deliveryHash({id:34,record}))
 assert.equal(deliveryStateLabel({...prep,record:{...record,execution_id:0,status:'running'}}),'执行中')
})

import {serviceProgress} from './deliveryFlow.js'
test('原回执待核对优先于旧动作，人工与审批分开',()=>{
 const delivery_context={protocol_version:'devops-delivery-context/v1',decision:{decision:'uncertain'}}
 const run={status:'running',record:{next_action:'重试'},delivery_context}
 const view=deliveryFlow(run)
 assert.equal(view.attention,true)
 assert.match(view.next,/先核对/)
 delivery_context.decision={decision:'requires_approval'}
 assert.match(serviceProgress(run,{}),/审批/)
 delivery_context.decision={decision:'in_progress',next_action:'wait_for_human'}
 assert.match(serviceProgress(run,{}),/指定人员处理/)
 delivery_context.decision={decision:'in_progress',next_action:'collect_readback'}
 assert.equal(serviceProgress(run,{}),'等待外部资源核验')
})
