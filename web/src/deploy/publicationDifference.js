export function publicationDifference(before, after) {
  const idKey = value => String(value ?? '')
  const prerequisiteId = value => Number(typeof value === 'object' ? value?.change_id ?? value?.changeId ?? value?.id : value)
  const previous = new Map((before?.items || []).map(item => [idKey(item.id), item]))
  const changed = []
  let unchanged = 0
  for (const item of after?.items || []) {
    const old = previous.get(idKey(item.id))
    if (!old || old.digest !== item.digest) changed.push({before: old, after: item})
    else unchanged++
    previous.delete(idKey(item.id))
  }
  for (const item of previous.values()) changed.push({before: item})
  const changedIds = changed.map(({before, after}) => Number((after || before)?.id)).filter(id => Number.isSafeInteger(id) && id > 0).sort((a, b) => a - b)
  const changedSet = new Set(changedIds)
  const affected = new Set(changedIds)
  const currentItems = after?.items || []
  const graphs = [before?.items || [], currentItems]
  let expanded = true
  while (expanded) {
    expanded = false
    for (const items of graphs) {
      for (const item of items) {
        const id = Number(item.id)
        if (!Number.isSafeInteger(id) || affected.has(id)) continue
        if ((item.prerequisites || []).some(value => affected.has(prerequisiteId(value)))) {
          affected.add(id)
          expanded = true
        }
      }
    }
  }
  const affectedIds = [...affected].sort((a, b) => a - b)
  const reusedIds = currentItems.map(item => Number(item.id)).filter(id => Number.isSafeInteger(id) && id > 0 && !affected.has(id)).sort((a, b) => a - b)
  const shared = !before?.context || before.context !== after?.context
  return {changed, unchanged, changedIds, affectedIds, reusedIds, shared, decision: shared ? 'requires_shared_recheck' : 'requires_delta'}
}

export function differenceLines(delta) {
  const lines = []
  for (const {before, after} of delta.changed) {
    const item = after || before
    lines.push(`${before && after ? '修改' : after ? '新增' : '移除'} #${item.id} · ${item.title}`)
    const describe = value => [value?.summary, ...(value?.details || []).map(detail => [detail.target,detail.content].filter(Boolean).join(' · '))].filter(Boolean).join('\n')
    const prior = describe(before), latest = describe(after)
    if (prior && prior !== latest) lines.push(`上次：${prior}`)
    if (latest) lines.push(`本次：${latest}`)
  }
  if (delta.shared) lines.push('请同时核对最新的环境、制品与执行条件。')
  lines.push(`${delta.unchanged} 项变更内容沿用上次核对结果。`)
  return lines
}

// The signed submission still includes the latest reason. Nested reasons (e.g.
// SQL exclusions) are execution inputs and must never be stripped.
export function publicationInput({reason, ...execution}) {
  return JSON.stringify(execution)
}

export async function recheckPublication(previous, {refresh, valid, confirm, blocked}) {
  let accepted = previous
  while (valid()) {
    const current = await refresh()
    if (!valid()) return
    if (!current?.preflight_token || !current.execution_digest || current.blockers?.length) {
      blocked(current)
      return
    }
    if (current.execution_digest === accepted.execution_digest) return current
    const delta = publicationDifference(accepted.publication_review, current.publication_review)
    const lines = differenceLines(delta)
    if (delta.shared) {
      const describe = plan => [
        plan.environment?.name, plan.template?.name, plan.strategy_kind,
        ...(plan.services || []).map(s => [s.service, s.artifact?.id && '#' + s.artifact.id, s.artifact?.digest, s.destination_digest].filter(Boolean).join(' · ')),
        ...(plan.nodes || []).map(n => n.name || n.id)
      ].filter(Boolean).join(' / ')
      const before = describe(accepted), after = describe(current)
      if (before !== after) lines.push('上次：' + before, '本次：' + after)
      else lines.push('请核对最新预检中的策略、资源与目标配置。')
    }
    if (!await confirm(lines.join('\n'), current)) return
    // The dialog may stay open longer than the proof. Compare against just
    // what was accepted, not the first snapshot, on the next iteration.
    accepted = current
  }
}
