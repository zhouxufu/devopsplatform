import {needsReceipt,scheduledStep} from './deliverySchedule.js'

const labels={
 draft:'草稿',blocked:'需要处理',pending_approval:'待审批',waiting_confirmation:'待人工确认',
 approved:'待执行',running:'执行中',success:'执行完成',failed:'执行失败',canceled:'已终止',rejected:'已拒绝',
 uncertain:'结果待核对',timed_out:'超时待核对',waiting_next_batch:'待批次确认',waiting_manual:'待手动发布',
 interrupted:'已中断待核对',needs_review:'结果待核对',paused:'已暂停',completed_with_exceptions:'含人工处置',
 manual_done:'人工完成',preparation_finished:'准备完成',prepared:'准备完成 · 尚未发布'
}
const guidance={
 rejected:'查看驳回意见，修改后重新预检和提交。',canceled:'本次交付已终止，请核对已执行的节点。',
 failed:'查看失败节点和原始回执，核对实际结果后再恢复。',paused:'核对暂停原因和已完成的节点。',blocked:'在下方处理当前阻塞，保留已完成的结果。',
 uncertain:'先核对原执行回执，结果未明确前不要重试。',interrupted:'核对中断节点的执行回执后再恢复。',
 completed_with_exceptions:'查看跳过或人工完成的节点及处置依据。',pending_approval:'等待当前审批人处理。',approved:'审批已通过，等待启动执行。',
 preparation_finished:'查看本次准备记录。',success:'本次执行已完成，当前运行健康以实际检测为准。'
}
function displayStatus(run){
 const status=run.record?.status||run.status
 if(needsReceipt(run)&&['running','failed'].includes(status))return 'uncertain'
 if(!run.record?.execution_id&&status==='success'&&(run.preparation||run.plan?.preparation_request||run.stage?.includes('前置')))return 'prepared'
 return status
}
export function deliveryStateLabel(run={}){
 const status=displayStatus(run)
 if(status==='success'&&(run.record?.manual_evidence||run.steps?.some(step=>step.manual_recovery)))return '含人工确认'
 if(status==='blocked'&&(run.current_kind?.startsWith('code-')||run.kind?.startsWith('code-')||run.steps?.some(s=>s.kind?.startsWith('code-')&&s.status==='blocked')))return '代码准备待处理'
 return labels[status]||'状态待核对'
}
export function deliveryFlow(run,phase=1){
 const stages=['选择交付内容','确认交付范围','准备代码与制品','发布预检与审批','执行与验证']
 if(!run)return {stages,index:phase>=3?3:0,label:'交付准备',next:'在当前页面选择范围和环境，预览确认后继续。'}
 const prep=!run.record?.execution_id&&!!(run.preparation||run.plan?.preparation_request)
 const step=scheduledStep(run),status=displayStatus(run)
 let index=['pending_approval','approved','rejected'].includes(status)?3:4
 if(prep){
  if(run.status==='success'||status==='prepared')index=status==='preparation_finished'?2:3
  else index=step?.kind?.startsWith('code-')||step?.kind==='verify'?2:1
 }
 const next=run.record?.next_action||run.next_action||guidance[status]||
  (status==='prepared'?'准备已完成，在本页继续预检并提交发布审批。':'请核对下方当前节点的执行记录。')
 return {stages,index,label:deliveryStateLabel(run),next,complete:!prep&&status==='success',attention:['failed','blocked','rejected','interrupted','uncertain','timed_out','needs_review'].includes(status)}
}
export const deliveryHash=record=>record.record?.id?'#/orchestration?run='+record.record.id:record.preparation?'#/orchestration?preparation='+(record.run_id||record.id):'#/orchestration?run='+(record.run_id||record.id)
