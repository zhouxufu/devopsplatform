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
