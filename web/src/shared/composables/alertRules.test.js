import test from 'node:test'
import assert from 'node:assert/strict'
import {ref} from 'vue'
import {useRuleFilter} from './alertRules.js'

test('规则状态筛选排除停用规则上一次触发的告警，并跟随后续刷新',()=>{
 const rules=ref([{id:1,enabled:true},{id:2,enabled:false}])
 const status=ref({1:{firing:true},2:{firing:true}})
 const {scope,visibleRules,firing}=useRuleFilter(rules,status)
 scope.value='firing'
 assert.equal(firing.value,1)
 assert.deepEqual(visibleRules.value.map(rule=>rule.id),[1])
 status.value={}
 assert.equal(firing.value,0)
 assert.deepEqual(visibleRules.value,[])
 scope.value='disabled'
 assert.deepEqual(visibleRules.value.map(rule=>rule.id),[2])
})

test('日志订阅和监控规则按字段与状态组合搜索，清空后恢复原列表',()=>{
 const rules=ref([{id:1,enabled:true,keyword:'Timeout',service:'orders',environment:'test'},{id:2,enabled:false,metric:'timeout',name:'网关耗时'}])
 const {keyword,scope,visibleRules}=useRuleFilter(rules,ref({}))
 keyword.value=' TIMEOUT '
 assert.equal(visibleRules.value.length,2)
 scope.value='enabled'
 assert.deepEqual(visibleRules.value.map(rule=>rule.id),[1])
 keyword.value='网关'
 assert.equal(visibleRules.value.length,0)
 scope.value=''
 keyword.value=''
 assert.deepEqual(visibleRules.value,rules.value)
})
