import {test} from 'node:test'
import assert from 'node:assert/strict'
import {ref,nextTick} from 'vue'
import {followDesignSidebar} from './designSidebar.js'

test('design sidebar stays temporary across direct and shell routes',async()=>{
  const override=ref(),plugin=ref('research'),path=ref('/work/42/design')
  const stop=followDesignSidebar(override,()=>plugin.value,()=>path.value)
  assert.equal(override.value,false)
  override.value=true
  path.value='#/work/42/design?return=todo'
  await nextTick()
  assert.equal(override.value,true)
  plugin.value='deploy'
  await nextTick()
  assert.equal(override.value,undefined)
  plugin.value='research'
  await nextTick()
  assert.equal(override.value,false)
  for (const next of ['/work/42','/work/42/designs','#/work?return=/work/42/design','/work/42/design/history','/']) {
    path.value=next
    await nextTick()
    assert.equal(override.value,undefined)
  }
  stop()
})
