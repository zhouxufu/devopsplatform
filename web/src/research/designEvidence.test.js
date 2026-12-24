import test from 'node:test'
import assert from 'node:assert/strict'
import { evidenceLabel } from './designEvidence.js'

test('design evidence requires exact attribution and distinguishes unavailable links', () => {
  const links = { changes: { 'change:96': 'draft' }, operations: { 'api:shop:test:81:post /pay': 81 } }
  assert.match(evidenceLabel({kind:'change',ref:'change:96'},links), /草稿/)
  assert.match(evidenceLabel({kind:'api',ref:'api:shop:test:81:post /other'},links), /设计引用/)
  assert.equal(evidenceLabel({kind:'change'},{}),'')
})
