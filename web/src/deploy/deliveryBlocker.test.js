import test from 'node:test'
import assert from 'node:assert/strict'
import {blockerDestination} from './deliveryBlocker.js'

test('configuration links select the correct environment tab or an exact resource identity',()=>{
 const changes=[{id:72,service:'house',sql:{resource_alias:'orders'}},{id:73,service:'house-admin',sql:{resource_alias:'orders'}}]
 assert.deepEqual(blockerDestination('环境 test 未配置审核人员'),{section:'base'})
 assert.deepEqual(blockerDestination('环境绑定的交付流程无效'),{section:'workflow'})
 assert.deepEqual(blockerDestination('应用 house-admin 的资源 orders 未绑定 test 环境',changes),{service:'house-admin',alias:'orders'})
 assert.deepEqual(blockerDestination('变更 #72 的资源尚未绑定',changes),{service:'house',alias:'orders'})
 assert.deepEqual(blockerDestination('资源 orders 未绑定 test 环境',changes),{})
})
