import test from 'node:test'
import assert from 'node:assert/strict'
import {executionEntries, groupSummary} from './executionGroups.js'

test('ownership survives old resource steps and fan-out, shared steps appear only once', () => {
  const steps = [{node_id:'db'}, {node_id:'config'}, {node_id:'shared'}, {node_id:'approval'}, {node_id:'deploy',service:'orders'}, {node_id:'deploy',service:'catalog'}]
  const plan = {nodes:[{id:'db',service:'orders'}, {id:'config',change_ids:[1]}, {id:'shared'}, {id:'deploy'}], scope:{changes:[{id:1,service:'catalog'}]}, resource_targets:[{node_id:'shared',service:'orders'},{node_id:'shared',service:'catalog'}]}
  const entries = executionEntries(steps, plan, [{name:'orders',display_name:'订单'}])
  assert.deepEqual(entries.map(e => e.title), ['订单','catalog','公共步骤','公共步骤','订单','catalog'])
  assert.deepEqual(entries.map(e => e.index), [0,1,2,3,4,5])
})

test('summaries use the failed node and the actual cross-service prerequisite, without hiding an eligible sibling', () => {
  const steps = [{node_id:'cfg',name:'房源配置',service:'house',status:'failed'}, {node_id:'app',name:'房源发布',service:'house',status:'pending'}, {node_id:'gateway',name:'网关发布',service:'gateway',status:'pending'}, {node_id:'independent',name:'网关 SQL',service:'gateway',status:'pending'}]
  const entries = executionEntries(steps,{nodes:[{id:'cfg'},{id:'app',depends_on:['cfg']},{id:'gateway',depends_on:['app']},{id:'independent'}]},[])
  const summary = items => groupSummary(items,steps,s=>s.status,s=>s.status==='failed'?'失败':'待执行')
  assert.equal(summary(entries.slice(0,2)), '房源配置 · 失败')
  assert.equal(summary([entries[2]]), '等待房源发布')
  assert.equal(summary(entries.slice(2)), '网关 SQL · 待执行')
})
