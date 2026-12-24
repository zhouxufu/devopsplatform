import test from 'node:test'
import assert from 'node:assert/strict'
import {handoffEntry,handoffLink} from '../shared/handoffEntry.js'
import {operationKey,handoffPayload} from './handoffModel.js'
import {documentDestination} from './reportModel.js'
test('对接分享链接只打开对应的清单，不携带文档、备注和筛选',()=>{
 const url=new URL(handoffLink('https://sample.invalid',22))
 assert.equal(handoffEntry(url.hash),'#/handoffs/22')
 for(const value of ['0','-1','22?x=3','22/7','22#foo'])assert.equal(handoffEntry('#/api-center/handoffs/'+value),'')
})
test('对接按原快照定位，同路径跨应用、环境互不覆盖',()=>{
 const row={snapshot_id:3,id:'get /orders',environment:'test',protocol:'http',service:'orders',note:'支付前'}
 const other={...row,snapshot_id:4,environment:'dev'}
 assert.notEqual(operationKey(row),operationKey(other))
 const payload=handoffPayload({title:'  确认页 ',items:[{...row,tags:['不可提交']},other]})
 assert.deepEqual(payload,{id:0,revision:0,work_item_id:0,title:'确认页',items:[row,other]})
 assert.equal(documentDestination(row,{operation:row.id}),'#/documents?service=orders&environment=test&protocol=http&snapshot=3&operation=get+%2Forders')
})
