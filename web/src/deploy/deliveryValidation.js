// UI validation identifies an editor row, not a flattened database record.
// Server validation remains authoritative (SQL grammar, permissions, conflicts).
export const esFieldTypes=['keyword','text','byte','short','integer','long','float','double','boolean','date','object','nested','geo_point','ip']
const esName=/^[a-zA-Z][a-zA-Z0-9_-]{0,127}$/
const text = value => String(value ?? '').trim()
const resourceName = /^[A-Za-z0-9_.-]+$/
const nacosKey = /^[A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]+)*$/
export function validateDeliveryChange(change, rowKey, requireBranch=true) {
  const fail = (field, message, entry) => ({rowKey, field, message, entry})
  if(change.kind==='manual'){
    if(!text(change.reference)&&!text(change.summary))return fail('reference','请填写自定义处理记录')
    if(new TextEncoder().encode(String(change.reference??'')).length>65536)return fail('reference','处理记录不能超过 64 KiB')
  }
  if(change.kind==='code'){
    if(!text(change.service))return fail('services','请选择至少一个影响应用')
    if(requireBranch&&!text(change.reference))return fail('reference','请补齐关联分支后再就绪')
  }
  if(['mysql','nacos','redis','elasticsearch','xxl_job'].includes(change.kind)){
    if(!text(change.service))return fail('service','请选择应用')
    const payload=change.sql||change.nacos||change.redis||change.elasticsearch||change.xxl_job
    if(!resourceName.test(text(payload?.resource_alias)))return fail('resource','请选择逻辑资源')
  }
  if(change.kind==='elasticsearch'){
    const fields=change.elasticsearch.fields
    const invalid=message=>fail('elasticsearch',message)
    if(!Array.isArray(fields)||!fields.length||fields.length>256)return invalid('请填写 1–256 个字段')
    const types=new Map(fields.map(f=>[f.path,f.type]))
    if(types.size!==fields.length)return invalid('字段路径不能重复')
    for(const {path,type,analyzer} of fields){
      const parts=String(path||'').split('.')
      if(parts.length>12||!parts.every(p=>esName.test(p))||!esFieldTypes.includes(type))return invalid('请核对字段路径和类型')
      if(analyzer&&(type!=='text'||!esName.test(analyzer)))return invalid('仅 text 字段支持合法分词器')
      if(parts.length>1&&!['object','nested'].includes(types.get(parts.slice(0,-1).join('.'))))return invalid('请声明父字段为 object 或 nested')
    }
  }
  if(change.kind==='xxl_job'){
    const job=change.xxl_job,config=job.config||{}
    if(job.action==='create'){
      for(const [key,label] of [['jobDesc','任务标题'],['executorHandler','Handler'],['author','负责人'],['scheduleType','调度方式']]){
        if(!text(config[key]))return fail(key,`请填写${label}`)
      }
      if(config.scheduleType!=='NONE'&&!text(config.scheduleConf))return fail('scheduleConf','请填写调度规则')
    }else if(job.created_by_change_id){
      if(!change.prerequisites?.some(d=>Number(d.change_id)===Number(job.created_by_change_id)))return fail('xxl_job','请把创建变更加到前置变更')
    }else if(!text(job.target_title)||!text(job.target_handler))return fail('xxl_job','请填写现有任务标题和 Handler')
    if(job.action==='update'&&!Object.keys(config).length)return fail('xxl_job','请填写要更新的任务配置')
  }
  if(change.sql){
    if(!text(change.sql.content))return fail('sql','请填写 SQL 脚本')
    const exceptions=change.sql.environment_overrides||[],seen=new Set()
    if(exceptions.length>20)return fail('sql_environment_overrides','SQL 环境例外最多 20 项')
    for(const [index,e] of exceptions.entries()){
      const prefix=`第 ${index+1} 个 SQL 环境例外：`
      if(!text(e.environment)||seen.has(e.environment))return fail('sql_environment_overrides',prefix+'请选择不重复的目标环境')
      if(!e.skip&&!text(e.content))return fail('sql_environment_overrides',prefix+'请填写专用 SQL')
      seen.add(e.environment)
    }

    if(!Number.isInteger(Number(change.sql.max_affected_rows))||Number(change.sql.max_affected_rows)<1||Number(change.sql.max_affected_rows)>10000)return fail('max_affected_rows','允许影响行数须为 1–10000 的整数')
  }
  if(change.redis&&!text(change.redis.commands))return fail('commands','请填写 Redis 命令')
  if(change.nacos){
    const n=change.nacos
    if(!text(n.group))return fail('group','请填写默认 Group')
    for(const [field,label] of [['data_id','Data ID'],['group','Group']])if(new TextEncoder().encode(text(n[field])).length>255||/[\r\n\0]/.test(text(n[field])))return fail(field,`${label} 不能超过 255 个字符或包含换行`)
    if(!['yaml','properties','json'].includes(n.format))return fail('format','请选择 YAML、properties 或 JSON 格式')
    if(!n.entries?.length||n.entries.length>200)return fail('entries','请添加 1–200 个配置项')
    const seen=new Map()
    for(const [entry,e] of n.entries.entries()){
      const key=text(e.key),prefix=`第 ${entry+1} 个配置项：`
      if(!key)return fail('key',prefix+'请填写配置项名称',entry)
      if(!nacosKey.test(key))return fail('key',prefix+'名称使用字母、数字、短横线、下划线和点',entry)
      if(seen.has(key))return fail('key',prefix+`与第 ${seen.get(key)+1} 项重复`,entry)
      if([...seen.keys()].some(k=>k.startsWith(key+'.')||key.startsWith(k+'.')))return fail('key',prefix+'不能同时修改父路径和子路径',entry)
      if(!['set','delete'].includes(e.action))return fail('action',prefix+'请选择设置值或删除项',entry)
      if(new TextEncoder().encode(String(e.value??'')).length>65536)return fail('value',prefix+'值不能超过 64 KiB',entry)
      seen.set(key,entry)
    }
  }
  return null
}

export function locateDeliveryServerError(message, changes, origins) {
  const match=String(message).match(/^第\s*(\d+)\s*项[：:]/)
  if(!match)return null // Network, permission and optimistic-lock errors have no field location.
  const index=Number(match[1])-1,c=changes[index],rowKey=origins[index]
  if(!c||!rowKey)return null
  let field=({code:'reference',mysql:'sql',nacos:'entries',redis:'commands',elasticsearch:'elasticsearch',xxl_job:'xxl_job'})[c.kind]||'reference'
  if(/应用不存在/.test(message))field=c.kind==='code'?'services':'service'
  else if(/未声明.*资源|资源别名|请选择.*资源/.test(message))field='resource'
  else if(/SQL 环境|环境专用脚本/.test(message))field='sql_environment_overrides'
  else if(/影响行数/.test(message))field='max_affected_rows'
  else if(/Data ID/.test(message))field='data_id'
  else if(/Group/.test(message))field='group'
  const entryMatch=String(message).match(/第\s*(\d+)\s*个配置项/)
  return {rowKey,field:entryMatch?(/期望值/.test(message)?'value':/设置值或删除项/.test(message)?'action':'key'):field,entry:entryMatch?Number(entryMatch[1])-1:undefined,message:String(message)}
}
