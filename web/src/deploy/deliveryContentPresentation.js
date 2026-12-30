const groupNames = {nacos:'Nacos 配置',mysql:'MySQL 变更',redis:'Redis 命令',elasticsearch:'ES Mapping',xxl_job:'定时任务',manual:'人工处理'}

export function resourceContentGroups(changes = []) {
  const groups = new Map()
  for (const change of changes) {
    if (['code','artifact'].includes(change.kind)) continue
    if (!groups.has(change.kind)) groups.set(change.kind, {kind:change.kind,label:groupNames[change.kind] || change.kind || '其他变更',changes:[]})
    groups.get(change.kind).changes.push(change)
  }
  return [...groups.values()]
}

export function sqlContentSelection(change, environment) {
  const sql = change.sql
  if (!sql) return {label:'缺少 SQL 内容',content:'',missing:true}
  const override = sql.environment_overrides?.find(item => item.environment === environment)
  if (override) return {label:override.skip?'本环境无需执行':'本环境专用 SQL',content:override.skip?'':override.content || '',skip:!!override.skip,reason:override.reason || ''}
  return {label:sql.data_sync?'数据同步 SQL':'默认 SQL',content:sql.content || ''}
}

export function resourceContentSummary(change, environment) {
  if (change.kind === 'nacos') return change.nacos?.restore?'恢复历史配置快照':`${change.nacos?.entries?.length || 0} 个配置项`
  if (change.kind === 'mysql') return sqlContentSelection(change,environment).label
  if (change.kind === 'redis') return `${String(change.redis?.commands || '').split(/\r?\n/).filter(line => line.trim()).length} 行命令`
  if (change.kind === 'elasticsearch') return (change.elasticsearch?.fields?.length||0)+' 个字段'
  if (change.kind === 'xxl_job') {
    const job=change.xxl_job
    const action={create:'创建（初始停用）',update:'修改配置',enable:'启用',disable:'停用'}[job?.action]
    return [action,job?.target_title||job?.config?.jobDesc||(job?.created_by_change_id?`等待变更 #${job.created_by_change_id} 创建`:'')].filter(Boolean).join(' · ') || '缺少任务配置'
  }
  return change.summary || change.reference || '展开查看处理说明'
}

export function nodeContentTargets(node, changes = [], applications = []) {
  if (node.kind === 'deploy') return {applications:node.service?applications.filter(name => name === node.service):applications,changeIds:[]}
  const ids = node.change_ids || []
  return {applications:[],changeIds:changes.filter(change =>
    change.kind === node.kind && (!node.service || node.service === change.service) &&
    (ids.length ? ids.includes(change.id) : ['mysql','nacos','redis'].includes(node.kind))
  ).map(change => change.id)}
}

// Keep the reviewed target/diff for this change only; never mix another node's changes into a card.
export function resourceChangePreview(preview, change) {
  const id = change.id
  if (change.kind === 'elasticsearch') return (preview?.elasticsearch_plans||[]).filter(p=>p.change_id===id)
  if (change.kind === 'nacos') return (preview?.nacos_plans || []).map(plan => ({...plan,configs:(plan.configs || []).filter(item => item.change_id === id)})).filter(plan => plan.configs.length)
  if (change.kind === 'redis') return (preview?.redis_plans || []).map(plan => ({...plan,changes:(plan.changes || []).filter(item => item.change_id === id)})).filter(plan => plan.changes.length)
  if (change.kind === 'mysql') return (preview?.sql_plans || []).map(plan => ({...plan,
    statements:(plan.statements || []).filter(item => item.change_id === id),
    script_selections:(plan.script_selections || []).filter(item => item.change_id === id),
    applied:(plan.applied || []).filter(item => item.change_id === id)
  })).filter(plan => plan.statements.length || plan.script_selections.length || plan.applied.length)
  return []
}
