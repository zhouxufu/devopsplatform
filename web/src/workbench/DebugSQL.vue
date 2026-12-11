<script setup>
import {onBeforeUnmount, ref, useId, watch} from 'vue'
import {Badge,Button,Field,FieldLabel,Input,Popover,PopoverContent,PopoverTrigger} from '../shared/shadcn-ui.js'
import SQLCode from '../shared/components/SQLCode.vue'

const props = defineProps({api:Function, target:Object, sql:String, disabled:Boolean})
const open = ref(false)
const limit = ref(100)
const limitInput = useId()
const preview = ref(null)
const receipt = ref(null)
const busy = ref(false)
const error = ref('')
let timer
let disposed = false

const statuses = {running:'执行中',success:'已执行并记录',failed:'执行失败',partial:'部分生效',uncertain:'结果待核对',preview:'未执行'}

function request(path, value) {
  return props.api('api/debug-sql'+path, value === undefined ? undefined : {
    method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify(value)
  })
}

function track(event) {
  receipt.value = event
  clearTimeout(timer)
  if (event.status === 'running' && !disposed) timer = setTimeout(refresh, 1200)
}

async function refresh() {
  clearTimeout(timer)
  error.value = ''
  try {
    const data = await request('/'+receipt.value.operation_id)
    if (!disposed) track(data.event)
  } catch (err) {
    if (!disposed) error.value = err.message
  }
}

async function preflight() {
  busy.value = true
  error.value = ''
  const sql = props.sql
  try {
    const result = await request('/preview', {...props.target,sql,max_affected_rows:Number(limit.value)})
    if (sql === props.sql && !disposed) preview.value = result
  } catch (err) {
    if (!disposed) error.value = err.message
  } finally {
    busy.value = false
  }
}

async function execute() {
  const original = preview.value.event
  busy.value = true
  error.value = ''
  preview.value = null
  receipt.value = {...original,status:'running'}
  try {
    const event = await request('/'+original.operation_id+'/execute',{})
    if (!disposed) track(event)
  } catch {
    if (!disposed) await refresh()
  } finally {
    busy.value = false
  }
}

watch([() => props.sql, limit], () => { preview.value = null })
onBeforeUnmount(() => { disposed = true; clearTimeout(timer) })
</script>

<template>
  <Popover v-model:open="open">
    <PopoverTrigger as-child><Button variant="outline" type="button" :disabled="disabled">调试 SQL</Button></PopoverTrigger>
    <PopoverContent align="end" class="w-[30rem] max-w-[calc(100vw-2rem)] max-h-[75vh] space-y-3 overflow-y-auto">
      <header>
        <h3 class="font-semibold">开发库调试</h3>
        <p class="text-sm text-muted-foreground break-words">{{ target.environment }} · {{ target.service }} / {{ target.resource_alias }}</p>
      </header>
      <div v-if="receipt" class="space-y-2" aria-live="polite">
        <Badge variant="secondary">{{ statuses[receipt.status] }}</Badge>
        <p v-if="receipt.detail" class="text-sm">{{ receipt.detail }}</p>
        <p v-if="receipt.status==='preview'" class="text-sm">该预览仍未执行。可以核对 SQL 后重新预检。</p>
        <div class="flex flex-wrap gap-2">
          <Button v-if="receipt.status==='running'||receipt.status==='uncertain'" size="sm" variant="outline" :disabled="busy" @click="refresh">核对回执</Button>
          <Button v-if="receipt.status!=='running'&&receipt.status!=='uncertain'" size="sm" variant="outline" :disabled="busy" @click="receipt=null">返回调试</Button>
        </div>
      </div>
      <template v-else-if="preview">
        <p class="text-sm">目标库 <strong>{{ preview.event.database }}</strong> · 最多影响 {{ preview.max_affected_rows }} 行</p>
        <SQLCode :content="preview.sql"/>
        <p v-for="line in preview.warnings" :key="line" class="text-sm text-muted-foreground">{{ line }}</p>
        <div class="flex justify-end gap-2">
          <Button variant="ghost" :disabled="busy" @click="preview=null">返回</Button>
          <Button :disabled="busy" @click="execute">执行并记录</Button>
        </div>
      </template>
      <form v-else class="space-y-3" @submit.prevent="preflight">
        <p class="text-sm text-muted-foreground">预检编辑器全文。执行回执会自动保存{{target.work_item_id?'到当前工作项':'，可稍后关联工作项'}}。</p>
        <Field class="max-w-44"><FieldLabel :for="limitInput">最多影响行数</FieldLabel><Input :id="limitInput" v-model="limit" type="number" min="1" max="10000" required :disabled="busy"/></Field>
        <Button type="submit" :disabled="busy||!sql?.trim()">{{ busy?'正在预检…':'预检 SQL' }}</Button>
      </form>
      <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
    </PopoverContent>
  </Popover>
</template>
