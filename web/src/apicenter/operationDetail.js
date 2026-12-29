import {formatValue} from './documentEditModel.js'

// Only a complete immutable snapshot may seed an editor. This also supports
// older servers which return the full document for every detail request.
export async function editorSource(data,read) {
 if(!data.partial){
  if(!data.document)throw Error('未取得完整文档')
  return formatValue(data.document)
 }
 const {service,environment}=data.snapshot
 const q=new URLSearchParams({service,environment,view:'source'})
 const full=await read('api/api-documents/'+encodeURIComponent(data.id)+'?'+q)
 if(full.partial||full.id!==data.id||!data.digest||full.digest!==data.digest||
    full.service!==service||full.environment!==environment||!full.document_text)
  throw Error('未取得对应快照的完整文档，请刷新后重试')
 return full.document_text
}

const key=f=>JSON.stringify([f.in,f.status,f.media,f.field_path])
export function operationFields(data,operation){
 const added=(data?.field_additions||[]).filter(f=>f.operation===operation)
 const origins=Object.values(data?.lineage?.origins||{}).filter(v=>v.entity_kind==='field'&&v.operation===operation)
 if(!origins.length)return added.map(f=>({...f,is_added:true}))
 const keys=new Set(added.map(key))
 return origins.map(v=>({...v.field,work_item:v.introduced_by,first_snapshot:v.first_snapshot,is_added:keys.has(key(v.field))}))
}
