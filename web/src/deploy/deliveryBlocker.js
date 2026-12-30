export function blockerDestination(message, changes=[]) {
 if(/(未配置|缺少)(审核|审批)人员/.test(message))return {section:'base'}
 if(/(审批|审核)阶段/.test(message))return {section:'approval'}
 if(/(绑定.{0,10}流程|流程.{0,10}绑定|缺少准备阶段)/.test(message))return {section:'workflow'}
 const words=new Set(message.match(/[A-Za-z0-9_.-]+/g)||[])
 const id=message.match(/(?:变更|内容)\s*#(\d+)/)?.[1]
 const relevant=id?changes.filter(c=>String(c.id)===id):changes
 if(/(未绑定|尚未绑定|缺少.*绑定|找不到.*绑定|未配置.*资源)/.test(message)){
  const bindings=new Map()
  for(const change of relevant){
   const alias=(change.sql||change.nacos||change.redis||change.elasticsearch||change.xxl_job)?.resource_alias
   if(!alias||!change.service||(!id&&!words.has(alias)))continue
   bindings.set(JSON.stringify([change.service,alias]),{service:change.service,alias})
  }
  const options=[...bindings.values()],named=options.filter(b=>words.has(b.service))
  if(named.length===1)return named[0]
  if(!named.length&&options.length===1)return options[0]
 }
 return {}
}
