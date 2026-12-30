export const changeKinds = {code:'代码',mysql:'SQL',nacos:'Nacos',redis:'Redis',elasticsearch:'ES Mapping',xxl_job:'定时任务',manual:'人工操作',artifact:'制品','data-sync':'数据同步'}
function executionPeriod(job) {
 const type = job?.config?.scheduleType
 const rule = String(job?.config?.scheduleConf ?? '').trim()
 const retained = ['update','enable','disable'].includes(job?.action)
 if (type === 'NONE') return '仅手动触发'
 if (!type && !rule) return retained ? '沿用原周期' : '未提供调度信息'
 if (type === 'FIX_RATE' && /^[0-9]+$/.test(rule) && Number(rule) > 0) return '每 ' + rule + ' 秒'
 if (type === 'CRON' && rule) return 'Cron ' + rule
 const mode = type === 'FIX_RATE' ? '固定频率' : type === 'CRON' ? 'Cron' : type
 if (!rule) return mode + (retained ? '（沿用原规则）' : '（缺少规则）')
 return (mode || (retained ? '沿用原调度方式' : '调度方式未知')) + ' · ' + rule
}

export function jobDetails(change) {
 const job = change.xxl_job
 const name = job?.config?.jobDesc || job?.target_title
 const handler = job?.config?.executorHandler || job?.target_handler
 const fields = []
 if (name && name !== change.title) fields.push(['任务标题', name])
 if (handler) fields.push(['Job 名称', handler])
 else if (job?.created_by_change_id) fields.push(['关联任务', '由变更 #' + job.created_by_change_id + ' 创建'])
 else fields.push(['Job 名称', '未提供'])
 fields.push(['执行周期', executionPeriod(job)])
 return fields
}

export function changeBlocker(change) {
 if(change.blocked_reason)return change.blocked_reason
 if(change.delivery_ownership?.mode==='draft')return '待确定交付归属'
 if(change.kind==='code'&&change.status==='draft'&&!change.reference?.trim())return '待补代码分支'
 if(change.status==='blocked')return '变更校验受阻'
 return ''
}
export function overviewGroups(changes=[], {application='',kind='',query='',state=''}={}) {
 const groups=new Map(),term=query.trim().toLocaleLowerCase()
 for(const change of changes){
  if(application&&change.service!==application||kind&&change.kind!==kind)continue
  if(state==='blocked'?!changeBlocker(change):state&&change.status!==state)continue
  // Read-only projection: keep every saved identity and the original ordering.
  // Two requirements/apps may share a branch; that does not merge their changes.
  if (term) {
   const content = [change.id, change.title, change.service, change.reference, change.summary,
    change.sql, change.nacos, change.redis, change.owner]
   if(change.elasticsearch) content.push(change.elasticsearch.resource_alias,...change.elasticsearch.fields.map(f=>[f.path,f.type,f.analyzer].join(' ')))
   if (change.kind === 'xxl_job') content.push(...jobDetails(change).map(([,value]) => value))
   if (!JSON.stringify(content).toLocaleLowerCase().includes(term)) continue
  }
  const service=change.service||''
  if(!groups.has(service))groups.set(service,{service,changes:[]})
  groups.get(service).changes.push(change)
 }
 return [...groups.values()]
}
