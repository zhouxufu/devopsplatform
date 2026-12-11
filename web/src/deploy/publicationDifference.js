export function publicationDifference(before, after) {
  const previous = new Map((before?.items || []).map(item => [item.id, item]))
  const changed = []
  let unchanged = 0
  for (const item of after?.items || []) {
    const old = previous.get(item.id)
    if (!old || old.digest !== item.digest) changed.push({before: old, after: item})
    else unchanged++
    previous.delete(item.id)
  }
  for (const item of previous.values()) changed.push({before: item})
  return {changed, unchanged, shared: !before?.context || before.context !== after?.context || !changed.length}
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
