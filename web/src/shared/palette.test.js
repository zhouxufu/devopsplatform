import test from 'node:test'
import assert from 'node:assert/strict'
import {appearancePresets,normalizeAppearance,migratePalette,normalizeDensity} from './palette.js'
import {appearanceTokens} from './appearanceTokens.js'
const luminance=hex=>hex.slice(1).match(/../g).map(v=>parseInt(v,16)/255).map(c=>c<=.04045?c/12.92:((c+.055)/1.055)**2.4).reduce((n,v,i)=>n+v*[.2126,.7152,.0722][i],0)
const contrast=(a,b)=>{const x=luminance(a),y=luminance(b);return (Math.max(x,y)+.05)/(Math.min(x,y)+.05)}
test('only the two supported designs are offered and unknown values fall back safely',()=>{
 assert.deepEqual(appearancePresets.map(p=>p.id),['neutral-tight','signal'])
 for(const value of [undefined,null,'x',{}, {design:'url(evil)'}])assert.deepEqual(normalizeAppearance(value),{design:'neutral-tight',colorway:'neutral-tight'})
 // A supported design never accepts another design's colorway.
 assert.deepEqual(normalizeAppearance({design:'signal',colorway:'sage'}),{design:'signal',colorway:'signal-blue'})
 assert.deepEqual(normalizeAppearance({design:'signal'}),{design:'signal',colorway:'signal-blue'})
 assert.deepEqual(normalizeAppearance({design:'neutral-tight',colorway:'signal-blue'}),{design:'neutral-tight',colorway:'neutral-tight'})
 assert.equal(normalizeDensity('comfortable;display:none'),'standard')
})
test('retired designs and legacy palettes resolve to the closest supported design',()=>{
 for(const [stored,design,colorway] of [['default','neutral-tight','neutral-tight'],['compact','signal','signal-blue'],['layered','signal','signal-blue'],['soft','neutral-tight','neutral-tight']]){
  assert.deepEqual(normalizeAppearance({design:stored}),{design,colorway})
 }
 assert.deepEqual(normalizeAppearance({design:'soft',colorway:'sand'}),{design:'neutral-tight',colorway:'neutral-tight'})
 for(const [legacy,design] of [['neutral','neutral-tight'],['blue','signal'],['violet','neutral-tight']])assert.equal(migratePalette(legacy).design,design)
})
test('both designs provide readable light and dark semantic pairs',()=>{
 for(const design of appearancePresets)for(const colorway of design.colorways)for(const dark of [false,true]){
  const t=appearanceTokens({design:design.id,colorway:colorway.id},dark)
  for(const [a,b] of [['--foreground','--background'],['--muted-foreground','--console-canvas'],['--primary-foreground','--primary'],['--accent-foreground','--accent'],['--sidebar-foreground','--sidebar'],['--sidebar-accent-foreground','--sidebar-accent']]){
   assert.ok(contrast(t[a],t[b])>=4.5,`${design.id}/${colorway.id}/${dark}: ${a} on ${b} = ${contrast(t[a],t[b])}`)
  }
 }
})
test('both designs define status semantics for light and dark',()=>{
 for(const design of appearancePresets)for(const dark of [false,true]){
  const t=appearanceTokens({design:design.id},dark)
  for(const tone of ['ok','warn','info','danger']){
   assert.ok(contrast(t['--'+tone],t['--'+tone+'-soft'])>=4.5,tone)
   assert.equal(t['--console-'+tone],t['--'+tone])
  }
  for(const key of ['--console-ok','--console-warn','--console-info','--console-ok-soft','--console-warn-soft','--console-info-soft'])assert.match(t[key],/^#[0-9a-f]{6}$/)
 }
})
