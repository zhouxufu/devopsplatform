import {test} from 'node:test'
import assert from 'node:assert/strict'
import {designEntry,designRoute} from './designEntry.js'
import {safeLoginReturn} from './loginNavigation.js'

test('design shares resolve inside the console after login, including legacy library return links',()=>{
 const target='/#/research/work/28/design'
 assert.equal(safeLoginReturn(target,'https://platform.test'),target)
 assert.equal(designEntry(target.slice(1)),'#/work/28/design')
 const old=designRoute('#/work/28/design?return=designs&q=abc&kind=bug&page=2&token=ignored')
 assert.equal(old,'#/work/28/design?return=designs&q=abc&kind=bug&page=2')
 assert.equal(designEntry('#/research'+old.slice(1)),old)
 assert.equal(designEntry('#/research/designs'),'#/designs')
})

test('design entry cannot open unrelated routes or forward arbitrary parameters',()=>{
 for(const hash of ['#/research/work/0/design','#/research/work/27','#/research//designs','#/deploy/designs','#/research/work/1/design/edit'])assert.equal(designEntry(hash),'')
 assert.equal(designRoute('#/work/42/design?return=elsewhere&action=preview'),'#/work/42/design')
})
