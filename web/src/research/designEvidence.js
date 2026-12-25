export function evidenceLabel(item, links) {
  if (!item || !links) return ''
  if (item.kind === 'change' && links.changes) {
    const state = links.changes[item.ref]
    if (!state) return '未在本需求的登记清单中找到该变更'
    return '已关联本需求 · ' + ({ draft: '草稿', ready: '已就绪' }[state] || state)
  }
  if (item.kind === 'api' && links.operations) {
    return links.operations[item.ref] ? '本次接口变更 · 快照 #' + links.operations[item.ref] : '设计引用 · 未查到对应的需求变更记录'
  }
  return ''
}

const states = {
  unbound:'未关联', unverified:'待核对', draft:'草稿', ready:'变更已就绪', passed:'通过',
  no_receipt:'无可见回执', failed:'失败', stale:'基线已变', target_mismatch:'制品不匹配',
  running:'执行中', queued:'排队中', canceled:'已取消', unknown:'结果待核对', conflict:'证据冲突'
}
const actions = {
  link_change:'关联变更', review_change:'核对草稿', review_design_delta:'核对设计差异',
  inspect_original_receipt:'查看交付记录', link_scenario:'关联测试场景', review_test_evidence:'核对测试报告',
  read_original_receipt:'核对原回执', wait_for_human:'等待人工处理', get_work_loop:'跟踪原任务',
  inspect_changes:'核对登记范围'
}
export const designStatus = state => states[state] || '待核对'
export function designAction(decision) {
  if (decision?.decision === 'uncertain') return '核对原回执'
  if (decision?.decision === 'verified' && decision.next_action === 'none') return '已验证'
  return actions[decision?.next_action] || '核对原回执'
}

// Only submit deliberate choices from the current revision.
export function designBindings(progress, changes, scenarios) {
  const bindings = []
  for (const option of progress.change_options || []) {
    const step = changes[option.ref]
    if (!step || !progress.steps.some(row => row.id === step)) continue
    const id = Number(option.ref.match(/^change:([1-9][0-9]*)$/)?.[1])
    if (!Number.isSafeInteger(id)) return null
    bindings.push({ step, change_id: id })
  }
  for (const step of progress.steps) {
    for (const item of step.missing_scenarios || []) {
      const value = String(scenarios[item] ?? '').trim()
      if (!value) continue
      if (!/^[1-9][0-9]*$/.test(value) || !Number.isSafeInteger(Number(value))) return null
      bindings.push({ item, scenario_id: Number(value) })
    }
  }
  return bindings
}
