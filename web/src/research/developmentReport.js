import {changeKinds} from './workChangeOverview.js'

export const findingStates={needed:'待补录',review:'待核对',registered:'已登记',excluded:'本次未纳入',withdrawn:'已撤回'}
export const findingKind=kind=>kind==='api'?'接口文档':changeKinds[kind]||kind
export function codeReview(row,c){
 if(c.kind!=='code')return []
 const notes=new Set()
 if(c.branch_issue)notes.add(c.branch_issue+'，请核对需求独立分支')
 else if(!c.source_branch)notes.add('未登记需求独立分支')
 for(const f of row.findings||[]){
  if(f.change_id!==c.id||f.kind!=='code'||!['needed','review'].includes(f.state))continue
  notes.add(f.reason||f.label)
 }
 return [...notes].filter(Boolean)
}
export function developmentSummary(row){
 const report=row.report||{}
 const counts=Object.entries(report.counts||{}).map(([kind,n])=>findingKind(kind)+' '+n)
 return [report.applications?.join('、'),counts.join(' · ')].filter(Boolean).join(' ｜ ')
}
export function sessionHandoff(row,workID){
 const text=['开发会话 '+row.ref+' · 修订 '+row.revision,row.summary,developmentSummary(row)]
 if(workID)text.push('仅当前工作项 #'+workID)
 for(const c of row.changes)text.push(['#'+c.id,c.service,findingKind(c.kind),c.title,
  c.kind==='code'?'登记分支 '+(c.source_branch||'待核对'):'',
  c.kind==='code'&&c.branch_issue?c.branch_issue+'，请核对需求独立分支':'',
  c.work_item_ids.length?'工作项 '+c.work_item_ids.map(id=>'#'+id).join('、'):(c.status==='draft'?'待归属':'')].filter(Boolean).join(' · '))
 if(!row.findings?.length)text.push('当前视图暂无查漏线索')
 for(const f of row.findings||[])text.push([findingStates[f.state],f.service,findingKind(f.kind),f.label,f.change_id?'#'+f.change_id:'',f.reason].filter(Boolean).join(' · '))
 text.push('以上是开发记录。交接前请回读原会话和变更，核对最新差异。')
 return text.filter(Boolean).join('\n')
}
export function matrixSlice(data,workID,scope){
 if(data?.work_item_id!==Number(workID)||!Array.isArray(data.changes))throw Error('交付矩阵与当前工作项不匹配')
 const ids=scope?new Set(scope):null
 const rows=data.changes.filter(c=>!ids||ids.has(c.id))
 const cells=rows[0]?.cells||[]
 if(rows.some(r=>!Array.isArray(r.cells)||r.cells.length!==cells.length||r.cells.some((c,i)=>!c.environment||c.environment!==cells[i].environment)))throw Error('环境列不一致，请重新读取')
 return {rows,columns:cells.map(({environment,label},i)=>({environment,label,
  covered:rows.filter(r=>r.cells[i].status==='covered').length,
  applicable:rows.filter(r=>r.cells[i].status!=='not_applicable').length}))}
}
export const matrixStatus={covered:'已交付',manual_evidence:'含人工确认',steps_succeeded:'节点已完成',partial_steps:'部分完成',step_failed:'执行失败',step_uncertain:'结果待核对',blocked:'已阻塞',snapshot_only:'仅有快照',changed:'内容或状态已变',no_receipt:'无可见回执',not_applicable:'无需执行',skipped:'已跳过'}
