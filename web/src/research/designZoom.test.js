import {test} from 'node:test'
import assert from 'node:assert/strict'
import {anchoredScroll,boundedScale,isZoomWheel,wheelScale} from './designZoom.js'

test('diagonal trackpad pinch zooms while horizontal scrolling still pans',()=>{
 const diagonal={deltaX:8,deltaY:-3}
 assert.equal(isZoomWheel(diagonal),false)
 assert.equal(isZoomWheel({...diagonal,ctrlKey:true}),true)
 assert.equal(isZoomWheel({deltaX:0,deltaY:40,shiftKey:true}),false)
 assert.equal(isZoomWheel({deltaX:0,deltaY:40}),true)
 assert.equal(isZoomWheel({deltaX:3,deltaY:0,ctrlKey:true}),false)
})

test('zoom retains the diagram coordinate at the pointer on both sides of center',()=>{
 for(const offset of [-170,0,200]){
  const next=anchoredScroll(450,offset,0.8,1.5)
  assert.equal((next+offset)/1.5,(450+offset)/0.8)
  assert.equal(anchoredScroll(next,offset,1.5,0.8),450)
 }
})
test('wheel units, pinch direction and extreme zoom bounds',()=>{
 assert.equal(wheelScale({deltaY:3,deltaMode:1},600),wheelScale({deltaY:48},600))
 assert.ok(wheelScale({deltaY:1,deltaMode:2},600)<1)
 assert.ok(wheelScale({deltaY:-3,ctrlKey:true},600)>1)
 assert.equal(boundedScale(0),0.03)
 assert.equal(boundedScale(12),4)
})
