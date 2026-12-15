import test from 'node:test'
import assert from 'node:assert/strict'
import {canDispose,dependentNodes,focusStep,waitingSteps,scheduledStep,needsReceipt,reviewProgress,recoveryScope} from './deliverySchedule.js'

test('a recovery draft preserves approval and maps dependencies to only the remaining applications',()=>{
 const run={plan:{nodes:[
  {id:'review',kind:'approval',approvers:['qa']},{id:'ship',kind:'deploy',depends_on:['review']},
  {id:'check',kind:'manual',depends_on:['ship']}
 ],services:[{service:'b',artifact:{id:22}}]},steps:[
  {node_id:'review',status:'success'},{node_id:'ship',service:'a',status:'manual_done'},
  {node_id:'ship',service:'b',status:'failed'},{node_id:'check',status:'pending'}
 ]}
 const result=recoveryScope(run,()=>'new-b')
 assert.deepEqual(result.apps,['b'])
 assert.deepEqual(result.artifacts,{b:22})
 assert.deepEqual(result.nodes[0].approvers,['qa'])
 assert.deepEqual(result.nodes[1].depends_on,['review'])
 assert.deepEqual(result.nodes[2].depends_on,['new-b'])
 assert.deepEqual(run.plan.nodes[2].depends_on,['ship'])
 run.steps[1].status='skipped'
 assert.throws(()=>recoveryScope(run,()=>'new-b'),/前置/)
 run.steps[1].status='uncertain'
 assert.throws(()=>recoveryScope(run,()=>'new-b'),/回执/)
 run.steps[1].status='success'
 run.plan.services=null
 assert.throws(()=>recoveryScope(run,()=>'new-b'),/原制品/)
})

test('inspection finds an unresolved receipt without changing graph eligibility',()=>{
 const steps=['skipped','manual_done','pending','failed','uncertain'].map(status=>({status}))
 const run={status:'running',steps,next_step_index:-1}
 assert.equal(focusStep(steps),4)
 assert.equal(needsReceipt(run),true)
 assert.equal(scheduledStep(run),undefined)
 steps.pop()
 assert.equal(focusStep(steps),3)
 assert.equal(needsReceipt(run),false)
 run.next_step_index=2
 assert.equal(scheduledStep(run),steps[2])
 assert.equal(focusStep(steps),3)
 steps[3].status='success'
 assert.equal(focusStep(steps),2)
})

test('current approval shows only remaining reviewers and advances to the manual step',()=>{
 const review={kind:'approval',node_id:'qa',status:'reviewing',name:'测试审核',reviews:[{actor:'qa1',approved:true}]}
 const run={status:'pending_approval',owner:'alice',steps:[{status:'skipped'},{status:'manual_done'},review,{kind:'manual',status:'pending'}],plan:{nodes:[{id:'qa',approval_mode:'all',approvers:['qa1','qa2']}]}}
 assert.equal(scheduledStep(run),review)
 assert.equal(reviewProgress(run),'测试审核 · 会签 1/2 · 待审核 · qa2')
 run.status='approved'
 review.status='success'
 assert.equal(scheduledStep(run),run.steps[3])
 assert.equal(reviewProgress(run),'')
})

test('skipping preserves the dependent chain while a manual receipt satisfies the original edge',()=>{
 const nodes=[{id:'gis'},{id:'gateway',depends_on:['gis']},{id:'statistics'},{id:'verify',depends_on:['gateway']}]
 assert.deepEqual(dependentNodes(nodes,'gis').map(n=>n.id),['gateway','verify'])
 const steps=[{node_id:'gis',status:'skipped'},{node_id:'statistics',status:'failed'}]
 assert.equal(waitingSteps(steps,nodes[1])[0],steps[0]);assert.equal(focusStep(steps),1)
 steps[0].status='manual_done';assert.deepEqual(waitingSteps(steps,nodes[1]),[])
 assert.equal(canDispose({kind:'approval'}),false);assert.equal(canDispose({kind:'verify',verification:{mode:'manual'}}),false)
})
