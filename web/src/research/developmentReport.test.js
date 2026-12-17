import {test} from 'node:test'
import assert from 'node:assert/strict'
import {matrixSlice,sessionHandoff,developmentSummary,codeReview} from './developmentReport.js'

test('公共分支与待核对依据按原编号展示，不混入其他应用或重复的文件提示',()=>{
 const c={id:92,kind:'code',source_branch:'dev-common',branch_issue:'公共分支',work_item_ids:[]}
 const f={change_id:92,kind:'code',state:'review',reason:'独立分支缺少远端提交'}
 const row={changes:[c],findings:[f,{...f},{...f,change_id:93,reason:'其他应用'}]}
 assert.deepEqual(codeReview(row,c),['公共分支，请核对需求独立分支',f.reason])
 assert.match(sessionHandoff(row),/登记分支 dev-common · 公共分支/)
 assert.deepEqual(codeReview(row,{...c,kind:'mysql'}),[])
 assert.deepEqual(codeReview({}, {...c,branch_issue:'',source_branch:'feature/metro'}),[])
})

test('交付矩阵只汇总所选变更，旧成功不覆盖新失败',()=>{
 const item=(id,status)=>({id,cells:[{environment:'test',label:'测试',status,covered_by:1},{environment:'prod',label:'生产',status:'no_receipt'}]})
 const data={work_item_id:7,changes:[item(1,'covered'),item(2,'step_failed'),item(3,'not_applicable'),item(4,'changed'),item(5,'steps_succeeded')]}
 const view=matrixSlice(data,'7',[1,2,3])
 assert.equal(view.rows.length,3)
 assert.deepEqual(view.columns.map(c=>[c.covered,c.applicable]),[[1,2],[0,3]])
 assert.equal(matrixSlice(data,7).columns[0].covered,1)
 assert.deepEqual(matrixSlice(data,7,[]).rows,[])
 assert.throws(()=>matrixSlice(data,8))
 data.changes[1].cells.reverse()
 assert.throws(()=>matrixSlice(data,7))
})

test('交接显示各应用原登记分支，不把 SQL 引用当成代码来源',()=>{
 const common={service:'gis',work_item_ids:[],status:'draft'}
 const text=sessionHandoff({ref:'issue',changes:[
  {...common,id:1,kind:'code',source_branch:'feature/metro'},
  {...common,id:2,kind:'mysql',source_branch:'not-code'},
  {...common,id:3,kind:'code',service:'ai'}
 ]})
 assert.match(text,/登记分支 feature\/metro/)
 assert.match(text,/登记分支 待核对/)
 assert.doesNotMatch(text,/not-code/)
})

test('交接只包含摘要与证据编号，不携带原始变更或授权',()=>{
 const row={summary:'备注字段',ref:'demo',revision:3,report:{applications:['orders'],counts:{mysql:1}},changes:[{id:17,title:'备注迁移',service:'orders',kind:'mysql',work_item_ids:[8],sql:'hidden',fingerprint:'hidden'}],findings:[{state:'needed',kind:'nacos',label:'备注长度',reason:'核对默认值',key:'hidden'}]}
 const text=sessionHandoff(row,8)
 assert.match(text,/待补录.*备注长度/)
 assert.match(text,/备注迁移.*工作项 #8/)
 assert.doesNotMatch(text,/hidden/)
 assert.match(developmentSummary(row),/orders.*SQL 1/)
})
