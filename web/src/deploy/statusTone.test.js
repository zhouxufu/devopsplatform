import test from 'node:test'
import assert from 'node:assert/strict'
import {statusTone} from './statusTone.js'
test('record statuses map to one semantic tone vocabulary',()=>{
 assert.equal(statusTone('blocked'),'danger')
 assert.equal(statusTone('waiting_confirmation'),'warn')
 assert.equal(statusTone('success'),'ok')
 assert.equal(statusTone('failed'),'danger')
 assert.equal(statusTone('rollback-failed'),'danger')
 assert.equal(statusTone('running'),'info')
 assert.equal(statusTone('pending_approval'),'warn')
 assert.equal(statusTone('needs_review'),'warn')
 assert.equal(statusTone('canceled'),'mute')
 assert.equal(statusTone(undefined),'mute')
 assert.equal(statusTone('unknown-status'),'mute')
})
