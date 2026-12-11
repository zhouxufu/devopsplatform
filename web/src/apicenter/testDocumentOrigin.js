export function testDocumentOrigin(document, operation, workItem) {
 const snapshot=document?.snapshot
 if(!snapshot?.service||!snapshot.id||!operation?.id)return null
 const origin={service:snapshot.service,environment:snapshot.environment||'',protocol:snapshot.protocol||'http',snapshot_id:snapshot.id,operation_id:operation.id}
 const id=Number(workItem)
 if(Number.isSafeInteger(id)&&id>0)origin.work_item_id=id
 return origin
}

export function originQuery(origin) {
 return new URLSearchParams({service:origin.service,environment:origin.environment,protocol:origin.protocol,snapshot:String(origin.snapshot_id),operation:origin.operation_id,...(origin.work_item_id?{work_item:String(origin.work_item_id)}:{})})
}
