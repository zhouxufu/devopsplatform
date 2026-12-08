// Each colorway belongs to one complete design. Never combine arbitrary accents with surfaces.
export const appearancePresets = [
 {id:'neutral-tight',label:'黑白灰 · 紧凑',description:'浅色侧栏 · 黑白灰 · 收紧层级与密度',colorways:[
  {id:'neutral-tight',label:'黑白灰',swatches:['#fafafa','#ffffff','#18181b']},
 ]},
 {id:'signal',label:'深色侧栏 · 蓝',description:'深色侧栏 · 蓝色主操作 · 语义状态色',colorways:[
  {id:'signal-blue',label:'深色侧栏蓝',swatches:['#141b2d','#f4f6fb','#2a62f0']},
 ]},
]
// First-time visitors start on the tightened neutral design; stored preferences always win.
const DEFAULT_APPEARANCE=appearancePresets.find(p=>p.id==='neutral-tight')
// Retired designs resolve to the closest supported one instead of an unknown preset.
const RETIRED_DESIGNS={
 default:'neutral-tight',compact:'signal',layered:'signal',soft:'neutral-tight',
 neutral:'neutral-tight',graphite:'signal',steel:'signal',blue:'signal',indigo:'signal',sage:'neutral-tight',sand:'neutral-tight',
}
export function normalizeAppearance(value){
 const id=typeof value?.design==='string'?value.design:''
 const preset=appearancePresets.find(p=>p.id===id)||appearancePresets.find(p=>p.id===RETIRED_DESIGNS[id])||DEFAULT_APPEARANCE
 const colorway=preset.colorways.find(c=>c.id===value?.colorway)
 return {design:preset.id,colorway:colorway?colorway.id:preset.colorways[0].id}
}
export function migratePalette(value){
 return normalizeAppearance({design:value})
}
export const densityPresets=[{id:'standard',label:'标准'},{id:'compact',label:'紧凑'}]
export const normalizeDensity=value=>densityPresets.some(p=>p.id===value)?value:'standard'
