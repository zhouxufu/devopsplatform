import test from 'node:test'
import assert from 'node:assert/strict'
import {sessionGroups,receiptSummary,deliverySelection,addToSelection} from './eventReview.js'

const event=(id,extra={})=>({operation_id:id,actor:'alice',session_ref:'a',started_at:100,service:'orders',status:'success',digest:'x',...extra})
test('sessions stay distinct across actors and hints never use time proximity',()=>{
  const groups=sessionGroups([event('1'),event('2',{actor:'bob'}),event('3',{session_ref:''}),event('4',{session_ref:'b'})],{a:{id:8}})
  assert.equal(groups.length,4)
  assert.equal(groups[0].hint.id,8)
  assert.equal(groups[2].hint,null)
  assert.equal(groups[3].hint,null)
})
test('review counts formal items separately from merged, ignored and ambiguous receipts',()=>{
  const events=[event('1',{promoted_change_id:4}),event('2',{promoted_change_id:4}),event('3',{ignored_by:'bob'}),event('4',{status:'partial'}),event('5'),event('6',{status:'failed'})]
  assert.deepEqual(receiptSummary(events),{promoted:2,items:1,merged:1,pending:1,ignored:1,uncertain:1,failed:1})
  assert.equal(deliverySelection(events,events.map(e=>e.operation_id),[]).chosen.length,1)
})
test('preserve independently chosen occurrences across sessions',()=>{
  const events=[event('1'),event('2'),event('3',{session_ref:'b'}),event('4',{actor:'bob'})]
  assert.equal(deliverySelection(events,['1','2','3'],[]).count,1)
  assert.equal(deliverySelection(events,['1','2','3'],['3']).count,2)
  assert.equal(deliverySelection(events,['1','2','3','4'],['3']).count,3)
  assert.equal(deliverySelection(events,['1','2','3'],['1','2','3']).count,3)
})
test('additions retain full original scope, explicit exclusions and unique order',()=>{
  const rows=[{id:7},{id:8}]
  assert.deepEqual(addToSelection(null,rows,[8,9]),[7,8,9])
  assert.deepEqual(addToSelection([8],rows,[9,9]),[8,9])
  assert.deepEqual(addToSelection([],rows,[9]),[9])
})
