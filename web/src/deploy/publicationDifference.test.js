import assert from 'node:assert/strict'
import test from 'node:test'
import {publicationDifference, differenceLines} from './publicationDifference.js'

test('代码和配置一起发布时只列出变化的配置', () => {
  const code={id:71,title:'代码',digest:'code'}, config={id:70,title:'配置',digest:'old'}
  const diff=publicationDifference({context:'dev',items:[code,config]}, {context:'dev',items:[code,{...config,digest:'new'}]})
  assert.equal(diff.unchanged,1)
  assert.equal(diff.shared,false)
  assert.deepEqual(diff.changedIds,[70])
  assert.deepEqual(diff.affectedIds,[70])
  assert.deepEqual(diff.reusedIds,[71])
  assert.equal(diff.decision,'requires_delta')
  assert.deepEqual(differenceLines(diff),['修改 #70 · 配置','1 项变更内容沿用上次核对结果。'])
})

test('增减范围和共享策略变化均显示，无法解释的差异要求核对公共条件', () => {
  const before={context:'old',items:[{id:1,title:'旧',digest:'old'}]}
  const diff=publicationDifference(before,{context:'new',items:[{id:2,title:'新',digest:'new'}]})
  assert.deepEqual(differenceLines(diff).slice(0,2),['新增 #2 · 新','移除 #1 · 旧'])
  assert.ok(diff.shared)
  assert.equal(diff.decision,'requires_shared_recheck')
  assert.equal(publicationDifference(before,before).shared,false)
})

test('依赖闭包兼容字符串 ID，变化项移除仍复核其旧依赖',()=>{
  const before={context:'same',items:[{id:'1',title:'先决条件',digest:'old'},{id:'2',title:'下游一',digest:'stable',prerequisites:['1']},{id:'3',title:'下游二',digest:'stable',prerequisites:['2']}]}
  const after={context:'same',items:[{id:'2',title:'下游一',digest:'stable',prerequisites:['1']},{id:'3',title:'下游二',digest:'stable',prerequisites:['2']}]}
  const diff=publicationDifference(before,after)
  assert.deepEqual(diff.changedIds,[1])
  assert.deepEqual(diff.affectedIds,[1,2,3])
  assert.deepEqual(diff.reusedIds,[])
})

import {publicationInput, recheckPublication} from './publicationDifference.js'
const preview=(digest,proof,context='test')=>({
  execution_digest:digest,preflight_token:proof,preflight_expires:1,
  publication_review:{context,items:[{id:1,title:'代码',digest:'stable'}, {id:2,title:'配置',digest}]}
})

test('过期预览无变化自动使用新凭证，说明不使确认失效',async()=>{
  const before=preview('A','expired')
  const result=await recheckPublication(before,{valid:()=>true,refresh:async()=>preview('A','new')})
  assert.equal(result.preflight_token,'new')
  assert.equal(publicationInput({reason:'a',order:1}),publicationInput({reason:'b',order:1}))
  assert.notEqual(publicationInput({node:{reason:'a'}}),publicationInput({node:{reason:'b'}}))
})

test('等待确认期间再次变化只展示新差异，最终完整范围使用最后一次凭证',async()=>{
  const plans=[preview('B','b'),preview('C','c'),preview('C','final')], seen=[]
  const result=await recheckPublication(preview('A','old'),{valid:()=>true,refresh:async()=>plans.shift(),confirm:async msg=>{seen.push(msg);return true}})
  assert.equal(result.preflight_token,'final')
  assert.equal(result.publication_review.items.length,2)
  assert.equal(seen.length,2)
  for(const msg of seen){assert.match(msg,/修改 #2/);assert.doesNotMatch(msg,/#1/)}
})

test('取消、编辑中、阻塞、缺失摘要都不放行',async()=>{
  const before=preview('A','old')
  const changed=preview('B','b','another')
  let count=0
  assert.equal(await recheckPublication(before,{valid:()=>true,refresh:async()=>changed,confirm:async msg=>{assert.match(msg,/执行条件/);count++;return false}}),undefined)
  assert.equal(count,1)
  let valid=true
  assert.equal(await recheckPublication(before,{valid:()=>valid,refresh:async()=>{valid=false;return before}}),undefined)
  for(const plan of [{...before,blockers:['资源不可用']},{...before,execution_digest:''},{...before,preflight_token:''}]){
    assert.equal(await recheckPublication(before,{valid:()=>true,refresh:async()=>plan,blocked:()=>count++}),undefined)
  }
  assert.equal(count,4)
})
