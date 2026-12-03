import test from 'node:test'
import assert from 'node:assert/strict'
import {testDocumentOrigin,originQuery} from './testDocumentOrigin.js'
import {caseDraft,casePayload} from './caseModel.js'

test('case revision retains the original work item, protocol and document environment after navigating',()=>{
 const document={snapshot:{id:48,service:'orders',environment:'dev',protocol:'dubbo'}}
 const origin=testDocumentOrigin(document,{id:'Order/find(String)'},24)
 const draft=caseDraft({name:'来源导航',document_origin:origin,request:{path:'/orders/7'}})
 assert.deepEqual(casePayload(draft).document_origin,origin)
 assert.deepEqual(Object.fromEntries(originQuery(origin)),{service:'orders',environment:'dev',protocol:'dubbo',snapshot:'48',operation:'Order/find(String)',work_item:'24'})
 assert.equal(testDocumentOrigin(null,{id:'wrong'},24),null)
 assert.equal(testDocumentOrigin(document,{id:'x'},undefined).work_item_id,undefined)
})
