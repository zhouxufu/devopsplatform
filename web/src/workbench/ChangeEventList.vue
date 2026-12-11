<script setup>
import {computed,ref,useId} from 'vue'
import {Accordion,AccordionContent,AccordionItem,AccordionTrigger,Badge,Button,Checkbox,Field,FieldLabel,Input} from '../shared/shadcn-ui.js'
import {formatUnixTime} from '../shared/datePresentation.js'
import SQLCode from '../shared/components/SQLCode.vue'

const props = defineProps({request:Function,workItemId:[Number,String]})
const emit = defineEmits(['promoted'])
const events = ref([])
const selected = ref([])
const scripts = ref({})
const open = ref('')
const busy = ref(false)
const complete = ref(false)
const error = ref('')
const notice = ref('')
const destination = ref('')
const intent = ref('')
const verify = ref('')
const reviewed = ref(false)
const destinationInput = useId()
const intentInput = useId()
const verifyInput = useId()
const statuses = {running:'执行中',success:'调试成功',failed:'执行失败',partial:'部分生效',uncertain:'待核对'}
const groups = computed(() => {
  const grouped = new Map()
  for (const event of events.value) {
    const fallback = [event.service,formatUnixTime(event.started_at).split(' ')[0]]
    const key = JSON.stringify([event.actor,event.session_ref||fallback])
    if (!grouped.has(key)) grouped.set(key, {key,actor:event.actor,name:event.session_ref?'会话 '+event.session_ref.slice(-8):fallback.join(' · '),started:event.started_at,ended:event.started_at,rows:[]})
    const group = grouped.get(key)
    const rows = group.rows
    group.started = Math.min(group.started,event.started_at)
    group.ended = Math.max(group.ended,event.started_at)
    const existing = event.status==='success' && rows.find(row => row.event.digest===event.digest && row.event.status===event.status && row.event.promoted_change_id===event.promoted_change_id)
    if (existing) existing.ids.push(event.operation_id)
    else rows.push({event,ids:[event.operation_id]})
  }
  return [...grouped.values()]
})
const selectedRows = computed(() => groups.value.flatMap(group => group.rows).filter(row => row.ids.some(id => selected.value.includes(id))))
const overlaps = computed(() => selectedRows.value.some(({event},index,rows) => rows.slice(0,index).some(row =>
  row.event.digest!==event.digest && row.event.database===event.database && row.event.environment===event.environment &&
  event.tables?.some(table=>row.event.tables?.includes(table)))))

function toggle(ids,checked) {
  selected.value = checked ? [...new Set([...selected.value,...ids])] : selected.value.filter(id=>!ids.includes(id))
  reviewed.value = false
}

function eligible(row) {
  return !row.event.promoted_change_id && (!props.workItemId || row.event.status==='success')
}

function groupIds(group) {
  return group.rows.filter(eligible).flatMap(row=>row.ids)
}

async function run(action) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try { await action() }
  catch (err) { error.value = err.message }
  finally { busy.value = false }
}

async function fetchEvents(append=false) {
  const query = new URLSearchParams(props.workItemId ? {work_item_id:props.workItemId} : {unassigned_only:'true'})
  if (append) query.set('offset',events.value.length)
  const data = await props.request('?'+query)
  events.value = append ? [...events.value,...data.events.filter(event=>!events.value.some(old=>old.operation_id===event.operation_id))] : data.events
  complete.value = !data.has_more
  if (!append) { selected.value=[]; reviewed.value=false }
}

function expand(event) {
  if (scripts.value[event.operation_id] !== undefined) {
    delete scripts.value[event.operation_id]
    return
  }
  return run(async () => { scripts.value[event.operation_id] = (await props.request('/'+event.operation_id)).sql })
}

function apply() {
  return run(async () => {
    const changes = await props.request(props.workItemId?'/promote':'/attach', {
      operation_ids:selected.value,
      work_item_id:Number(props.workItemId||destination.value),
      ...(props.workItemId ? {intent:intent.value,verify:verify.value} : {})
    })
    const ids = [...new Set(changes.events.map(event=>event.promoted_change_id).filter(Boolean))]
    notice.value = props.workItemId ? '已定稿 '+ids.map(id=>'#'+id).join('、') : '已关联 '+changes.events.length+' 条记录'
    if (props.workItemId) emit('promoted')
    await fetchEvents()
  })
}
</script>

<template>
  <Accordion v-model="open" type="single" collapsible class="min-w-0 rounded-lg border px-3" @update:model-value="value=>{ if(value) run(()=>fetchEvents()) }">
    <AccordionItem value="events">
      <AccordionTrigger>{{ workItemId?'SQL 调试候选':'待归属的调试记录' }}</AccordionTrigger>
      <AccordionContent><div class="max-h-[28rem] space-y-3 overflow-y-auto">
      <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
      <p v-if="notice" role="status" class="text-sm">{{ notice }}</p>
      <p v-if="busy" role="status" class="text-sm text-muted-foreground">正在处理…</p>
      <p v-else-if="!events.length&&!error" class="text-sm text-muted-foreground">{{ workItemId?'该工作项暂无调试记录。':'暂无待关联记录。' }}</p>
      <section v-for="group in groups" :key="group.key" class="space-y-2 border-t pt-2">
        <div class="flex flex-wrap items-center gap-2 text-sm">
          <Button v-if="groupIds(group).length" size="sm" variant="ghost" :disabled="busy" @click="toggle(groupIds(group),!groupIds(group).every(id=>selected.includes(id)))">{{ groupIds(group).every(id=>selected.includes(id))?'取消整组选中':'选中整组' }}</Button>
          <strong>{{ group.name }}</strong><span>{{ group.actor }} · {{ group.rows.length }} 项</span>
          <span class="text-muted-foreground">{{ formatUnixTime(group.started) }}<template v-if="group.started!==group.ended"> 至 {{ formatUnixTime(group.ended) }}</template></span>
        </div>
        <div v-for="row in group.rows" :key="row.event.operation_id" class="space-y-2 py-1">
          <div class="flex flex-wrap items-center gap-2 text-sm">
            <Checkbox v-if="eligible(row)" :aria-label="'选中 '+row.event.service+' '+row.event.operation_id" :disabled="busy" :model-value="row.ids.every(id=>selected.includes(id))" @update:model-value="toggle(row.ids,$event===true)"/>
            <span class="break-all">{{ row.event.service }} · {{ row.event.environment }} / {{ row.event.database }} · {{ row.event.tables?.join('、') }}</span>
            <Badge variant="secondary">{{ row.event.promoted_change_id?'已定稿 #'+row.event.promoted_change_id:statuses[row.event.status] }}</Badge>
            <span v-if="row.ids.length>1" class="text-muted-foreground">{{ row.ids.length }} 次执行</span>
            <Button size="sm" variant="ghost" :disabled="busy" @click="expand(row.event)">{{ scripts[row.event.operation_id]===undefined?'查看 SQL':'收起 SQL' }}</Button>
          </div>
          <SQLCode v-if="scripts[row.event.operation_id]!==undefined" :content="scripts[row.event.operation_id]"/>
        </div>
      </section>
      <Button v-if="!complete&&events.length" size="sm" variant="outline" :disabled="busy" @click="run(()=>fetchEvents(true))">加载更多</Button>
      <form v-if="selected.length" class="space-y-3 border-t pt-3" @submit.prevent="workItemId&&!reviewed?reviewed=true:apply()">
        <p class="text-sm">已选 {{ selectedRows.length }} 项 · {{ selected.length }} 条执行记录</p>
        <template v-if="workItemId">
          <div class="grid gap-3 sm:grid-cols-2">
            <Field><FieldLabel :for="intentInput">变更意图</FieldLabel><Input :id="intentInput" v-model="intent" :disabled="busy" maxlength="600" required @update:model-value="reviewed=false"/></Field>
            <Field><FieldLabel :for="verifyInput">验证方法</FieldLabel><Input :id="verifyInput" v-model="verify" :disabled="busy" maxlength="600" required @update:model-value="reviewed=false"/></Field>
          </div>
          <p v-if="overlaps" class="text-sm">选中项涉及同一数据库的同一张表。请在交付时核对执行顺序。</p>
          <p v-if="reviewed" class="text-sm">将选中 SQL 保存为就绪变更。执行请通过发布入口。</p>
        </template>
        <Field v-else class="max-w-48"><FieldLabel :for="destinationInput">平台工作项编号</FieldLabel><Input :id="destinationInput" v-model="destination" type="number" min="1" required :disabled="busy"/></Field>
        <Button size="sm" type="submit" :disabled="busy||selected.length>100">{{ workItemId?(reviewed?'确认定稿':'预览定稿'):'批量关联' }}</Button>
      </form>
      </div></AccordionContent>
    </AccordionItem>
  </Accordion>
</template>
