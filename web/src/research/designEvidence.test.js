import test from 'node:test'
import assert from 'node:assert/strict'
import { designBindings, evidenceLabel, designAction, designStatus } from './designEvidence.js'

test('design evidence requires exact attribution and distinguishes unavailable links', () => {
  const links = { changes: { 'change:96': 'draft' }, operations: { 'api:shop:test:81:post /pay': 81 } }
  assert.match(evidenceLabel({kind:'change',ref:'change:96'},links), /草稿/)
  assert.match(evidenceLabel({kind:'api',ref:'api:shop:test:81:post /other'},links), /设计引用/)
  assert.equal(evidenceLabel({kind:'change'},{}),'')
})

test('step decisions require exact verified evidence and unknown states stay read-only', () => {
  assert.equal(designAction({decision:'verified',next_action:'none'}),'已验证')
  assert.equal(designAction({decision:'uncertain',next_action:'link_change'}),'核对原回执')
  assert.equal(designAction({decision:'observe',next_action:'none'}),'核对原回执')
  assert.equal(designStatus('stale'),'基线已变')
  assert.equal(designStatus('unknown'),'结果待核对')
})

test('候选步骤须主动选择，批量关联只提交当前版本的有效引用', () => {
  const progress = { change_options: [{ref:'change:8', candidate_steps:['a']}], steps: [{id:'a',missing_scenarios:['t']}] }
  assert.deepEqual(designBindings(progress, {}, {}), [])
  assert.deepEqual(designBindings(progress, {'change:8':'a','change:9':'a'}, {t:'12',other:'7'}), [{step:'a',change_id:8},{item:'t',scenario_id:12}])
  for (const id of ['0','-1','1.5','1e2','9007199254740993']) assert.equal(designBindings(progress, {}, {t:id}), null)
})
