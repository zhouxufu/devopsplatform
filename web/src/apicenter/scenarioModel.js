export function scenarioParameterValue(values,service,name){
 const value=values?.[service]?.[name]
 return typeof value==='string'?value:''
}
export function scenarioTargets(context,selection,values={}){
 return Object.fromEntries((context.applications||[]).map(app=>{
  const target=app.targets?.find(item=>item.key===selection[app.service])
  const parameters=Object.fromEntries((target?.run_parameters||[]).map(field=>[field.name,scenarioParameterValue(values,app.service,field.name)]).filter(([,value])=>value.trim()))
  return [app.service,{key:target?.key||'',fingerprint:target?.fingerprint||'',variables_digest:app.variables_digest,...(Object.keys(parameters).length?{parameters}:{})}]
 }))
}
export function scenarioBlocker({loading,error,context,environment,caseID,selection,admin,values={}}){
 if(loading)return '正在读取场景及所有应用目标'
 if(error)return error
 if(!caseID)return '请选择已保存的业务场景'
 if(!environment)return '所有调用应用需绑定同一环境，请先配置应用环境'
 if(context.protected&&!admin)return '受保护环境需要管理员确认'
 if(!context.applications?.length)return '请刷新场景目标'
 let bindings=0,parameters=0
 for(const app of context.applications){
  const label=app.display_name||app.service
  if(!app.enabled)return label+' 的接口测试已停用'
  const target=app.targets?.find(t=>t.key===selection[app.service])
  if(!target)return '请选择 '+label+' 的执行入口'
  bindings+=target.missing_bindings?.length||0
  const validTarget=target.input_status?['ready','needs_parameters','needs_bindings'].includes(target.input_status):target.credential_references_valid===true
  if(!validTarget&&!target.missing_bindings?.length)return label+' 的入口或认证变量不可用，请检查应用配置'
  parameters+=(target.run_parameters||[]).filter(field=>!field.configured&&!scenarioParameterValue(values,app.service,field.name).trim()).length
 }
 if(bindings||parameters)return '待补齐'+[bindings&&`${bindings} 项环境绑定`,parameters&&`${parameters} 项本次参数`].filter(Boolean).join('、')
 const c=context.case
 if(c&&Math.max(1,c.data_rows?.length||0)*(c.steps?.length||0)>100)return '单次场景最多 100 步，请拆分数据组'
 return ''
}
