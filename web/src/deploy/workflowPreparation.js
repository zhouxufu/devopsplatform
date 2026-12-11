// Compare preparation inputs, not transient artifact pickers, approval tokens
// or object insertion order. Go serializes map keys in sorted order.
export function preparationIdentity(x={}) {
 const sources=Object.fromEntries(Object.entries(x.artifact_sources||{}).sort(([a],[b])=>a.localeCompare(b)))
 return JSON.stringify([x.template_id,x.source_type,x.version_id||0,x.work_item_ids||[],x.source_change_ids||null,x.selected_change_ids||null,x.environment,x.scene||'',sources])
}

export function environmentWorkflow(policy,scene) {
 return (scene==='hotfix' && policy.hotfix_template_id) || policy.workflow_template_id || 0
}

export function rebindDeliveryDraft(request,templateID,locked) {
 if(!templateID || request.strategy_kind==='custom' && request.template_id===templateID)return request
 if(locked || request.preparation_run_id || request.preparation_client_id || request.code_preparation_id){
  let source='当前准备任务'
  if(request.preparation_run_id)source=`准备单 #${request.preparation_run_id}`
  else if(request.code_preparation_id)source=`代码准备任务 ${request.code_preparation_id}`
  throw Error(`环境已改绑流程 #${templateID}。请打开${source}，核对冻结范围与结果后再决定是否重新准备。`)
 }
 if(request.source_type==='fixed')throw Error(`环境已改绑动态范围流程 #${templateID}。请先选择工作项、变更或版本作为交付来源。`)
 const next={...request,template_id:templateID,strategy_kind:'custom',nodes:[],order_confirmed:false,code_confirmed:false}
 delete next.skipped_nodes
 return next
}
