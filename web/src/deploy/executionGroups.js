import {waitingSteps} from './deliverySchedule.js'

export const executionIssue = status => ['failed','interrupted','uncertain','needs_review','timed_out','rollback-failed','rejected'].includes(status)

// Resource steps on historical orders often carry the service only in the frozen plan.
export function executionEntries(steps, plan, services) {
  const nodes = new Map((plan.nodes || []).map(node => [node.id, node]))
  const changes = new Map((plan.scope?.changes || []).map(change => [change.id, change.service]))
  const targets = new Map()
  for (const target of plan.resource_targets || []) {
    if (!targets.has(target.node_id)) targets.set(target.node_id, [])
    targets.get(target.node_id).push(target.service)
  }
  const names = new Map(services.map(app => [app.name, app.display_name || app.name]))
  return steps.map((step, index) => {
    const node = nodes.get(step.node_id)
    const owners = new Set([...(targets.get(step.node_id) || []), ...(node?.change_ids || []).map(id => changes.get(id))].filter(Boolean))
    const service = step.service || node?.service || (owners.size === 1 ? [...owners][0] : '')
    return {step, index, node, service, title: service ? names.get(service) || service : '公共步骤'}
  })
}

export function groupSummary(entries, steps, statusOf, label) {
  const status = entry => statusOf(entry.step)
  const describe = entry => `${entry.step.name} · ${label(entry.step)}`
  const issue = entries.find(entry => executionIssue(status(entry)))
  if (issue) return describe(issue)
  const active = entries.find(entry => ['executing','running','waiting','waiting_next_batch','queued','reviewing','pending_target','paused','waiting_manual'].includes(status(entry)))
  if (active) return describe(active)
  const pending = entries.filter(entry => ['pending','approved','pending_approval'].includes(status(entry)))
  if (pending.length) {
    const waiting = pending.map(entry => waitingSteps(steps, entry.node))
    if (waiting.every(deps => deps.length)) {
      const dependencies = [...new Set(waiting.flat())]
      const skipped = dependencies.find(step => step.status === 'skipped')
      if (skipped) return `前置已跳过：${skipped.name}`
      return `等待${dependencies[0].name}${dependencies.length > 1 ? ` 等 ${dependencies.length} 项` : ''}`
    }
    return describe(pending[waiting.findIndex(deps => !deps.length)])
  }
  if (entries.every(entry => status(entry) === 'success')) return '全部成功'
  const counts = new Map()
  for (const {step} of entries) counts.set(label(step), (counts.get(label(step)) || 0) + 1)
  return [...counts].map(([text, count]) => `${text} ${count}`).join(' · ')
}
