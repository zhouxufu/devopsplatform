import assert from 'node:assert/strict'
import test from 'node:test'
import {publicationDifference, differenceLines} from './publicationDifference.js'

test('代码和配置一起发布时只列出变化的配置', () => {
  const code={id:71,title:'代码',digest:'code'}, config={id:70,title:'配置',digest:'old'}
  const diff=publicationDifference({context:'dev',items:[code,config]}, {context:'dev',items:[code,{...config,digest:'new'}]})
  assert.equal(diff.unchanged,1)
  assert.equal(diff.shared,false)
  assert.deepEqual(differenceLines(diff),['修改 #70 · 配置','1 项变更内容沿用上次核对结果。'])
})

test('增减范围和共享策略变化均显示，无法解释的差异要求核对公共条件', () => {
  const before={context:'old',items:[{id:1,title:'旧',digest:'old'}]}
  const diff=publicationDifference(before,{context:'new',items:[{id:2,title:'新',digest:'new'}]})
  assert.deepEqual(differenceLines(diff).slice(0,2),['新增 #2 · 新','移除 #1 · 旧'])
  assert.ok(diff.shared)
  assert.ok(publicationDifference(before,before).shared)
})
