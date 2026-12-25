import {test} from 'node:test'
import assert from 'node:assert/strict'
import {activePath,designDetails,columnDisplay,decisionFor,fieldDictionary,tableStructure} from './designGraph.js'
import {resourceLink,changesBetween,contextStep,layout,locate,peers,viewKeys} from './designGraph.js'
const step={id:'s',kind:'step',title:'绑定'}
test('a chapter presents only explicit business branches with unambiguous outcomes',()=>{
 const chapter={id:'section',kind:'section',related:['s','reward']}
 const ruleNodes=['fee','reward','return'].map(id=>({id,kind:'rule',step:'s'}))
 const edges=[['s','fee'],['s','reward'],['reward','return']].map(([from,to])=>({id:'to_'+to,from,to,kind:'edge',views:['flow']}))
 const items=[chapter,step,...ruleNodes,...edges]
 const decision=decisionFor(items,chapter)
 assert.deepEqual(decision.paths.map(path=>path.end?.id),[undefined,'return'])
 assert.equal(decisionFor(items,{related:['reward']}),null)
 assert.equal(decisionFor(items,{related:['s']}),null)
 assert.equal(locate(items,'flow',ruleNodes[1],'s').id,'reward')
})
const rows=[step,{id:'a',kind:'app',title:'应用'},{id:'b',kind:'api',title:'绑定接口'},...['x','y'].flatMap(id=>[{id,kind:'table',title:id},{id:id+'1',kind:'field',table:id,title:'id'}]),
 {id:'l',kind:'edge',from:'a',to:'b',title:'调用',views:['arch','seq','code','impact','flow'],step:'s'},
 {id:'r',kind:'edge',from:'x1',to:'y1',title:'匹配',views:['er'],step:'s'}]
test('only render supplied diagrams, share a stable step and link both field endpoints',()=>{
 assert.deepEqual(viewKeys([step]),['doc'])
 assert.equal(viewKeys(rows).length,7)
 for(const v of viewKeys(rows).slice(1)){
  const a=layout(rows,v)
  assert.equal(a.cards.length,2);assert.equal(a.lines.length,1);assert(!/NaN|undefined/.test(a.lines[0].path))
  assert.equal(locate(rows,v,step,'s').step,'s')
 }
 assert(peers(rows,'x1').nodes.has('y1'))
 assert.equal(layout(rows,'er').cards[0].fields.length,1)
 assert.equal(changesBetween(rows,rows.slice(1)).length,1)
})
test('ER keeps full column labels even for long identifiers and wide characters',()=>{
 for(const title of ['long_'.repeat(12)+'name','字段'.repeat(25)]){
  const items=rows.map(item=>item.id==='x1'?{...item,title,ref:'x.'+title}:item)
  const card=layout(items,'er').cards.find(item=>item.id==='x')
  assert(card.w >= title.length*(title.startsWith('long')?8:13)+24)
 }
})
test('structure separates nullability and defaults without guessing unknown SQL syntax',()=>{
 assert.deepEqual(columnDisplay('decimal(10,2) NOT NULL DEFAULT 0',true),{type:'DECIMAL(10,2)',nullable:'否',defaultValue:'0'})
 assert.deepEqual(columnDisplay('varchar(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci DEFAULT NULL',true),{type:'VARCHAR(64)',nullable:'是',defaultValue:'NULL'})
 assert.equal(columnDisplay('timestamp NULL DEFAULT CURRENT_TIMESTAMP(3)',true).defaultValue,'CURRENT_TIMESTAMP(3)')
 assert.equal(columnDisplay('bigint',false).nullable,'—')
 assert.equal(columnDisplay('int GENERATED ALWAYS AS (amount+1)',true).type,'int GENERATED ALWAYS AS (amount+1)')
})
test('ER keeps field navigation and direction without a structure snapshot',()=>{
 const left=rows.find(item=>item.id==='x'),right=rows.find(item=>item.id==='y')
 const schema=tableStructure(rows,left)
 assert.equal(schema.complete,false)
 assert.equal(schema.columns[0].item.id,'x1')
 assert.equal(schema.links[0].target.id,'y1')
 assert(peers(rows,'x').links.has('r'))
 assert(peers(rows,'x').nodes.has('y1'))
 assert.equal(tableStructure(rows,right).links[0].target.id,'x1')
 assert.equal(locate(rows,'er',null,'').id,'x')
})
test('ER snapshots preserve decimal precision, quoted commas, composite keys and checks',()=>{
 const table={id:'orders',kind:'table',ref:'orders',title:'订单',step:'s'}
 const field={id:'amount',kind:'field',title:'amount',table:'orders'}
 const ddl="CREATE TABLE `orders` (`amount` decimal(10,2) NOT NULL DEFAULT 0 COMMENT '金额, 含税 (元)''', parent BIGINT DEFAULT NULL, PRIMARY KEY (parent,amount), CONSTRAINT positive CHECK (\n amount >= 0)) ENGINE=InnoDB"
 const snapshot={kind:'config',ref:'schema:orders',text:'开发库\n\n```sql\n'+ddl+'\n```'}
 const edge={kind:'edge',from:'orders',to:'orders',views:['er']}
 const schema=tableStructure([step,table,field,snapshot,edge],table)
 assert.equal(schema.step,step)
 assert.equal(schema.links[0].target,table)
 assert.equal(schema.ddl,ddl)
 assert.equal(schema.source,'开发库')
 assert.deepEqual(schema.columns.map(column=>column.definition),['decimal(10,2) NOT NULL DEFAULT 0','BIGINT DEFAULT NULL'])
 assert.equal(schema.columns[0].description,"金额, 含税 (元)'")
 assert.equal(schema.columns[0].item,field)
 const dictionary = fieldDictionary(schema)
 assert.match(dictionary,/字段说明 · 2/)
 assert.equal(dictionary,fieldDictionary({...schema,columns:[...schema.columns].reverse()}))
 assert.match(dictionary,/PRIMARY KEY \(parent, amount\)/)
 const annotated = {...table,text:'原始付款记录\n\n'+dictionary}
 assert.equal(tableStructure([annotated,snapshot,field],annotated).purpose,'原始付款记录')
 const tabular = {...table,text:'原始付款记录\n\n'+fieldDictionary(schema,true)}
 assert.match(tabular.text,/\| 字段与类型 \| 说明 \|/)
 assert.equal(columnDisplay("int DEFAULT '0'",true).nullable,'是')
 assert.equal(tableStructure([tabular,snapshot,field],tabular).purpose,'原始付款记录')
 assert.equal(tableStructure([annotated,field],annotated).purpose,annotated.text)
 const edited = {...annotated,text:annotated.text+'\n\n补充说明'}
 assert.equal(tableStructure([edited,snapshot,field],edited).purpose,edited.text)
 assert.deepEqual(schema.constraints,['PRIMARY KEY (parent,amount)','CONSTRAINT positive CHECK (\n amount >= 0)'])
 for(const sql of ['CREATE TABLE other (wrong bigint)','CREATE TABLE orders (wrong bigint']){
  const fallback=tableStructure([table,field,{...snapshot,text:snapshot.text.replace(ddl,sql)}],table)
  assert.equal(fallback.complete,false)
  assert.equal(fallback.columns[0].item,field)
 }
})
test('parallel messages, self calls and special node names',()=>{
 const items=['constructor','__proto__'].map(id=>({id,title:id,kind:'app'}))
 for(let i=0;i<3;i++)items.push({id:'E'+i,kind:'edge',title:'调用',from:items[0].id,to:items[i?1:0].id,views:['seq','arch']})
 for(const view of ['seq','arch'])assert.equal(new Set(layout(items,view).lines.map(x=>x.path)).size,3)
})

test('field and endpoint inherit only an unambiguous or already selected step',()=>{
 const column=rows.find(x=>x.id==='x1')
 assert.equal(contextStep(rows,column,''),'s')
 const mixed=[...rows,{id:'more',kind:'step',title:'撤销'},{...rows.at(-1),id:'other',step:'more'}]
 assert.equal(contextStep(mixed,column,'more'),'more')
 assert.equal(contextStep(mixed,column,''),'')
})
test('resource links are typed, internal, encoded and do not initiate actions',()=>{
 assert.equal(resourceLink({kind:'app',ref:'../other'}),null)
 assert.equal(resourceLink({kind:'test',ref:'scenario:20&action=execute'}),null)
 assert.equal(resourceLink({kind:'change',ref:'change:102'})[1],'#/changes?tab=changes&item=102')
 assert.deepEqual(resourceLink({kind:'api',ref:'api:foo:dev:43:GET /x?a=1&action=write'}),['api-center','#/documents?service=foo&environment=dev&snapshot=43&operation=GET+%2Fx%3Fa%3D1%26action%3Dwrite'])
 assert.equal(resourceLink({kind:'test',ref:'scenario:20'})[1],'#/test-cases?scope=scenario&case=20')
 assert.equal(resourceLink({kind:'app',ref:'zfb-house'})[1],'#/svc/zfb-house')
})

test('切换分支只显示当前路径和共用规则，排除无关变更与结构快照', () => {
 const chapter = {id:'chapter',kind:'section',related:['s','fee','reward','clock','draft','snapshot']}
 const items = [chapter,step,{id:'fee',kind:'rule',related:['feeApi']},
  {id:'reward',kind:'rule',related:['rewardApi']},{id:'clock',kind:'rule'},
  {id:'feeApi',kind:'api'},{id:'rewardApi',kind:'api'},
  {id:'draft',kind:'change'},{id:'snapshot',kind:'config',ref:'schema:t'},
  ...['fee','reward'].map(to=>({kind:'edge',id:'to_'+to,from:'s',to,views:['flow']}))]
 const decision = decisionFor(items, chapter)
 assert.equal(activePath(decision, 'missing').result.id, 'fee')
 const ids = key => designDetails(items,chapter,decision,key).map(item=>item.id)
 assert.deepEqual(ids(''), ['clock','feeApi'])
 assert.deepEqual(ids('to_reward'), ['clock','rewardApi'])
})
