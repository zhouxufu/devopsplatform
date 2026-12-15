import {test} from 'node:test'
import assert from 'node:assert/strict'
import {associationResult,defaultSelection,sessionRequest} from './sessionAssociation.js'

function sample(){
 return {ref:'work-1',revision:2,changes:[
  {id:1,fingerprint:'a',status:'draft',work_item_ids:[]},
  {id:2,fingerprint:'b',status:'draft',work_item_ids:[],changed:true},
  {id:3,fingerprint:'c',status:'draft',work_item_ids:[17]},
  {id:4,status:'ready',work_item_ids:[]}
 ]}
}

test('select only unmodified independent drafts by default and bind exact reviewed contents',()=>{
 const row=sample()
 assert.deepEqual(defaultSelection(row),[1])
 assert.deepEqual(sessionRequest(row,[2],17).checks,[{id:2,fingerprint:'b'}])
 for(const invalid of [[3],[4],[1,1],[6],[]])assert.throws(()=>sessionRequest(row,invalid,17))
})
test('association accounts for every requested ID once when another window advances the session',()=>{
 const request=sessionRequest(sample(),[1,2],17)
 const receipt={revision:6,work_item_id:17,change_ids:[2],skipped:[{id:1,reason:'已变化'}]}
 const outcome=associationResult(request,receipt)
 assert.equal(outcome.target,17)
 assert.deepEqual(outcome.saved,[2])
 assert.deepEqual(outcome.skipped,receipt.skipped)
 for(const invalid of [{revision:2},{revision:undefined},{work_item_id:16},{skipped:[]},{change_ids:[1]},{change_ids:[3]},{skipped:[{id:1}]}]){
  assert.throws(()=>associationResult(request,{...receipt,...invalid}))
 }
})
test('an all-skipped response may keep the same revision and never reports success',()=>{
 const request=sessionRequest(sample(),[1],17)
 const result=associationResult(request,{revision:2,work_item_id:17,change_ids:[],skipped:[{id:1,reason:'已变化'}]})
 assert.deepEqual(result.saved,[])
})
