export function operationKey(row){return row.snapshot_id+':'+row.id}
export function handoffPayload(draft){
 const {id=0,revision=0,title,work_item_id,items}=draft
 return {id,revision,title:title.trim(),work_item_id:Number(work_item_id||0),items:items.map(({snapshot_id,id,service,environment,protocol,note})=>({snapshot_id,id,service,environment,protocol,note:note||''}))}
}
