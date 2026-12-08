import test from 'node:test'
import assert from 'node:assert/strict'
import {reportStepGroups} from './reportStepGroups.js'

test('groups contiguous outcomes without merging anomalies, services, data rows or skip reasons',()=>{
 const entries=['success','success','success','failed','failed','skipped','skipped','skipped','skipped','unknown','running'].map((status,index)=>({
  index,step:{status,service:index===2?'payments':'orders',skip_reason:index===8?'branch_not_selected':undefined}
 }))
 const groups=reportStepGroups(entries,[{start:0,end:7},{start:7,end:11}])
 assert.deepEqual(groups.map(group=>group.entries.map(entry=>entry.index)),[[0,1],[2],[3],[4],[5,6],[7],[8],[9],[10]])
 assert.deepEqual(reportStepGroups([entries[0],{...entries[1],index:4}]).map(group=>group.start),[0,4])
})
