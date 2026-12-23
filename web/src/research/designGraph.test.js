import {test} from 'node:test'
import assert from 'node:assert/strict'
import {resourceLink,changesBetween,contextStep,layout,locate,peers,viewKeys} from './designGraph.js'
const step={id:'s',kind:'step',title:'绑定'}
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
