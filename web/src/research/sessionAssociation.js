// Already reviewed drafts are selected separately. A refresh must never
// substitute a new revision for a selection the user has already made.
export const pendingDraft=c=>c.status==='draft'&&!c.work_item_ids.length
export function defaultSelection(row){
 return row.changes.filter(c=>pendingDraft(c)&&!c.changed&&c.fingerprint).slice(0,100).map(c=>c.id)
}
export function sessionRequest(row,ids,target){
 const checks=row.changes.filter(c=>pendingDraft(c)&&ids.includes(c.id)).map(({id,fingerprint})=>({id,fingerprint}))
 if(!ids.length||ids.length>100||checks.length!==ids.length||checks.some(c=>!c.fingerprint))throw Error('请刷新后核对所选变更')
 return {ref:row.ref,revision:row.revision,work_item_id:target,change_ids:[...ids],checks}
}
export function associationResult(request,result){
 const {work_item_id,revision,change_ids}=request
 const {change_ids:saved,skipped}=result||{}
 const invalid=()=>{throw Error('关联回执不完整')}
 if(!Array.isArray(saved)||!Array.isArray(skipped)||result.work_item_id!==work_item_id||
    !Number.isSafeInteger(result.revision)||result.revision<revision+(saved.length?1:0))invalid()
 const remaining=new Set(change_ids)
 for(const id of saved)if(!remaining.delete(id))invalid()
 for(const item of skipped)if(!item?.reason||!remaining.delete(item.id))invalid()
 if(remaining.size)invalid()
 return {target:work_item_id,saved,skipped}
}
