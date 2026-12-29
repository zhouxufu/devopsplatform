import test from 'node:test'
import assert from 'node:assert/strict'
import {editorSource,operationFields} from './operationDetail.js'
import {parseDocumentText} from './documentEditModel.js'

const source={id:2,digest:'original',service:'orders',environment:'test',document_text:'{"example":9223372036854775807,"paths":{"/one":{},"/other":{}}}'}
const partial={partial:true,id:2,digest:'original',snapshot:{service:'orders',environment:'test'},document:{paths:{'/one':{}}}}
test('partial detail always reads its exact full source before editing',async()=>{
 const text=await editorSource(partial,async path=>{
  assert.equal(path,'api/api-documents/2?service=orders&environment=test&view=source')
  return source
 })
 assert.equal(text,source.document_text)
 for(const change of [{id:3},{environment:'prod'},{service:'other'},{digest:'wrong'},{partial:true},{document_text:''}]){
  await assert.rejects(editorSource(partial,async()=>({...source,...change})),/完整文档/)
 }
})
test('unprojected snapshots keep exact numeric examples and need no second fetch',async()=>{
 const text=await editorSource({document:parseDocumentText(source.document_text,false)},()=>assert.fail())
 assert.match(text,/9223372036854775807/)
})
test('field attribution keeps source distinct from additions in other media, statuses and operations',()=>{
 const first={operation:'get /x',in:'response',status:'200',media:'application/json',field_path:'/id'}
 const fields=[first,{...first,status:'400'},{...first,media:'text/plain'},{...first,operation:'post /x'}]
 const origins=fields.map(field=>({field,operation:field.operation,entity_kind:'field',introduced_by:{id:1},first_snapshot:2}))
 const result=operationFields({lineage:{origins},field_additions:[first]},first.operation)
 assert.deepEqual(result.map(f=>f.is_added),[true,false,false])
 assert.equal(result[0].work_item.id,1)
 assert.equal(result[0].first_snapshot,2)
 assert.deepEqual(operationFields({field_additions:fields},'post /x'),[{...fields[3],is_added:true}])
})
