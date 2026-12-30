export function canDispose(node, nodes = []) {
  return !!node && !['approval','elasticsearch','xxl_job'].includes(node.kind) && !node.xxl_job_verification &&
    !nodes.some(item => item.xxl_job_verification && item.depends_on?.includes(node.id)) &&
    !node.approvers?.length && !node.monitor && !(node.kind === 'verify' && node.verification?.mode === 'manual')
}
export function dependentNodes(nodes, id) {
  const affected = new Set([id])
  return nodes.filter(node => {
    if (!node.depends_on?.some(dep => affected.has(dep))) return false
    affected.add(node.id)
    return true
  })
}
const settled = step => ['success','manual_done','skipped'].includes(step?.status)
const unresolved = ['uncertain','timed_out','needs_review']
export const needsReceipt = run => !!run?.record?.review_receipt || !!run?.steps?.some(step => unresolved.includes(step.status))

// An explicit -1 from the graph scheduler means that nothing is runnable.
export function scheduledStep(run) {
  const steps = run?.steps || []
  if (run?.status === 'pending_approval') {
    const review = steps.find(step => step.kind === 'approval' && !settled(step))
    if (review) return review
  }
  if (run?.next_step_index == null) return steps.find(step => !settled(step))
  const next = steps[run.next_step_index]
  return settled(next) ? undefined : next
}

export function reviewProgress(run) {
  const step = scheduledStep(run)
  if (run?.status !== 'pending_approval' || step?.kind !== 'approval') return ''
  const node = run.plan?.nodes?.find(node => node.id === step.node_id)
  if (!node?.approvers?.length) return ''
  const signed = new Set((step.reviews || []).filter(v => v.approved).map(v => v.actor))
  const remaining = node.approvers.filter(actor => actor !== run.owner && !signed.has(actor))
  const mode = node.approval_mode === 'all' ? '会签 ' + signed.size + '/' + node.approvers.length : '任一人通过'
  return [step.name, mode, remaining.length ? '待审核 · ' + remaining.join('、') : '核对审批状态'].join(' · ')
}

// Inspection can focus an exception even when the scheduler has no next step.
export function focusStep(steps, statusOf = step => step.status, nextIndex) {
  for (const states of [unresolved, ['failed','interrupted','blocked','rejected'], ['executing','running','waiting','queued','waiting_next_batch'], ['pending_target','pending','reviewing']]) {
    const matches = step => !settled(step) && (states.includes(step.status) || states.includes(statusOf(step)))
    if (steps[nextIndex] && matches(steps[nextIndex])) return nextIndex
    const index = steps.findIndex(matches)
    if (index >= 0) return index
  }
  const pending = steps.findIndex(step => !settled(step))
  return pending < 0 ? Math.max(0,steps.length - 1) : pending
}
export function waitingSteps(steps, node) {
  return steps.filter(step => node?.depends_on?.includes(step.node_id) && !['success','manual_done'].includes(step.status))
}

// Build a fresh draft only. Never infer that a skipped dependency was satisfied
// or carry an approval decision into a different execution snapshot.
export function recoveryScope(run, newID) {
  const steps = run.steps || []
  if (needsReceipt(run) || steps.some(step => ['executing','interrupted','running','waiting','waiting_next_batch','queued'].includes(step.status))) {
    throw Error('请先核对原执行单中尚未明确的回执，再生成接续草稿')
  }
  const replacements = new Map()
  const nodes = []
  const apps = new Set()
  for (const node of run.plan.nodes || []) {
    const original = steps.filter(step => step.node_id === node.id)
    const remaining = original.filter(step => !settled(step))
    const start = nodes.length
    if (node.kind === 'approval') {
      nodes.push({...node})
    } else if (node.kind === 'deploy') {
      for (const step of remaining) {
        if (!step.service || !(step.status === 'failed' || (step.status === 'pending' && !step.started_at && !step.release_id))) {
          throw Error('请先核对「' + node.name + '」的执行记录')
        }
        nodes.push({...node,id:newID(),service:step.service})
        apps.add(step.service)
      }
    } else if (remaining.length && remaining.length === original.length && remaining.every(step => step.status === 'pending' && !step.started_at)) {
      nodes.push({...node})
    }
    const added = nodes.slice(start).map(n => n.id)
    if (original.some(step => step.status === 'skipped') || (!added.length && (remaining.length || !original.length))) continue
    replacements.set(node.id,added)
  }
  if (!nodes.some(node => node.kind !== 'approval')) throw Error('没有可安全复制的剩余节点，请核对原执行单')
  for (const node of nodes) {
    node.depends_on = (node.depends_on || []).flatMap(id => {
      if (!replacements.has(id)) throw Error('「' + node.name + '」的前置节点尚未完成，请先核对原执行单')
      return replacements.get(id)
    })
  }
  const artifacts = {}
  for (const app of apps) {
    const id = run.plan.services?.find(s => s.service === app)?.artifact?.id
    if (!id) throw Error(app + ' 缺少原制品回执，请先核对')
    artifacts[app] = id
  }
  return {nodes,apps:[...apps],artifacts}
}
