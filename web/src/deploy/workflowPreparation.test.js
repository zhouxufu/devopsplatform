import test from 'node:test'
import assert from 'node:assert/strict'
import {preparationIdentity,environmentWorkflow,rebindDeliveryDraft} from './workflowPreparation.js'
const base={template_id:1,source_type:'work_items',work_item_ids:[7,8],environment:'test',artifact_sources:{orders:'build',billing:'existing'}}
test('refreshing a changed environment workflow keeps explicit scope and artifacts and requires a new review',()=>{
 const policy={workflow_template_id:9,hotfix_template_id:11}
 assert.equal(environmentWorkflow(policy,'normal'),9)
 assert.equal(environmentWorkflow(policy,'hotfix'),11)
 assert.equal(environmentWorkflow({...policy,hotfix_template_id:0},'hotfix'),9)
 const original={...base,strategy_kind:'custom',selected_change_ids:[2],reason:'修复订单',artifacts:{billing:21},nodes:[{id:'verify'}],skipped_nodes:{verify:'核对'},order_confirmed:true,code_confirmed:true}
 const updated=rebindDeliveryDraft(original,9,false)
 const expected={...original,template_id:9,nodes:[],order_confirmed:false,code_confirmed:false}
 delete expected.skipped_nodes
 assert.deepEqual(updated,expected)
 assert.deepEqual(original.nodes,[{id:'verify'}])
 assert.equal(rebindDeliveryDraft(original,0,false),original)
 assert.equal(rebindDeliveryDraft(original,1,true),original)
 for(const evidence of [{preparation_run_id:33},{preparation_client_id:'pending'},{code_preparation_id:'code-result'}]){
  assert.throws(()=>rebindDeliveryDraft({...original,...evidence},9,false),/冻结范围/)
 }
 assert.throws(()=>rebindDeliveryDraft({...original,preparation_run_id:33},9,false),/准备单 #33/)
 assert.throws(()=>rebindDeliveryDraft({...original,code_preparation_id:'code-result'},9,false),/代码准备任务 code-result/)
 assert.throws(()=>rebindDeliveryDraft(original,9,true),/冻结范围/)
 assert.throws(()=>rebindDeliveryDraft({...original,source_type:'fixed'},9,false),/选择工作项/)
})
test('preparation identity ignores Go/JS map key insertion order',()=>{
 assert.equal(preparationIdentity(base),preparationIdentity({...base,artifact_sources:{billing:'existing',orders:'build'}}))
})
test('scope, workflow, environment and artifact mode changes invalidate preparation',()=>{
 for(const change of [{template_id:2},{work_item_ids:[9]},{selected_change_ids:[12]},{environment:'prod'},{scene:'hotfix'},{artifact_sources:{orders:'existing',billing:'existing'}}])assert.notEqual(preparationIdentity(base),preparationIdentity({...base,...change}))
})
test('transient preflight and result fields do not break restoration',()=>{
 assert.equal(preparationIdentity(base),preparationIdentity({...base,preparation_run_id:123,code_preparation_id:'result',artifacts:{orders:42},preflight_token:'do-not-compare',reason:'updated release reason'}))
})
