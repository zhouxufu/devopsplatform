<script setup>
import { computed, nextTick, ref, watch } from 'vue'
import { ArrowRight, ChevronDown } from '@lucide/vue'
import { Button, Collapsible, CollapsibleContent, CollapsibleTrigger, Input, Table, TableHeader, TableHead, TableBody, TableRow, TableCell } from '../../shared/shadcn-ui.js'
import DesignLiveSchema from './DesignLiveSchema.vue'
import MarkdownContent from '../../shared/components/MarkdownContent.vue'
import { columnDisplay, tableStructure } from '../designGraph.js'

const props = defineProps({ targets: Array, path: String, revision: Number, check: String, table: Object, items: Array, selected: String })
const emit = defineEmits(['locate'])
const filter = ref('')
const panel = ref(null)
const schema = computed(() => tableStructure(props.items, props.table))
const tag = computed(() => {
  if (!schema.value.complete) return schema.value.ddl ? '解析待核对' : '仅登记字段'
  if (props.check === '建表语句与登记 SQL 一致') return '登记 SQL 一致'
  if (props.check && props.check !== '结构快照 · 未连接实时库') return '结构待核对'
  if (schema.value.source.includes('开发库')) return '开发库快照'
  return schema.value.source.includes('SQL 变更') ? '目标结构' : '结构快照'
})
const rows = computed(() => schema.value.columns.map(column=>({...column,...columnDisplay(column.definition,schema.value.complete)})))
const filtered = computed(() => {
  const term = filter.value.trim().toLowerCase()
  return rows.value.filter(column => [column.name, column.definition, column.description].join(' ').toLowerCase().includes(term))
})
const focus = computed(() => props.items.find(item => item.id === props.selected))
const focusedColumn = computed(() => schema.value.columns.find(column => column.item?.id === props.selected))
watch(focus, async item => {
  if (item?.kind !== 'field' || !filtered.value.some(column=>column.item?.id===item.id)) filter.value = ''
  await nextTick()
  if (!panel.value) return
  panel.value.scrollTop = 0
  const row = panel.value.querySelector('tr[data-state="selected"]')
  if (row && row.getBoundingClientRect().bottom > panel.value.getBoundingClientRect().bottom) {
    row.scrollIntoView({block:'nearest',inline:'nearest'})
  }
}, {immediate:true})
</script>

<template>
  <aside ref="panel" class="table-details" aria-label="表结构">
    <div class="field-search">
      <label for="schema-filter" class="font-semibold">字段搜索</label>
      <Input id="schema-filter" v-model="filter" type="search" placeholder="字段名、类型或说明" class="h-8 min-w-0 flex-1"/>
      <span aria-live="polite">{{ filtered.length }} / {{ rows.length }}</span>
    </div>
    <Collapsible as="header">
      <div class="table-heading">
        <h2>{{ table.title }}</h2>
        <CollapsibleTrigger as-child>
          <Button variant="secondary" size="sm" class="schema-tag" :aria-label="tag + '，查看表用途与来源'">{{tag}}<ChevronDown :size="13"/></Button>
        </CollapsibleTrigger>
        <button v-if="schema.step" class="step" @click="emit('locate',schema.step)">{{ schema.step.title }}</button>
      </div>
      <CollapsibleContent class="space-y-2 pt-2">
        <MarkdownContent v-if="schema.purpose" :content="schema.purpose" label="表用途"/>
        <p v-if="schema.source">{{ schema.source }}</p>
        <p v-if="check">{{check}}</p>
        <p v-if="!schema.complete">{{schema.ddl ? '未能解析此表，请核对建表 SQL。' : '此版本未收录完整表结构。'}}</p>
        <p v-else-if="!schema.purpose && !schema.source && !check">已收录 {{schema.columns.length}} 个字段。</p>
      </CollapsibleContent>
    </Collapsible>
    <div v-if="focus?.kind==='field' || focus?.kind==='edge'" class="focus-note">
      <strong>{{ focus.title }}</strong>
      <code v-if="focusedColumn" class="constraint">{{focusedColumn.definition}}</code>
      <p v-else-if="focus.kind==='field' && schema.complete">结构快照中未找到该字段</p>
      <MarkdownContent v-if="focus.text" :content="focus.text" label="选中项说明"/>
    </div>
    <section>
      <Table v-if="filtered.length" class="table-fixed min-w-[510px] text-[13px]" container-label="字段结构" :container-tabindex="0">
        <TableHeader class="bg-muted">
          <TableRow>
            <TableHead class="w-[25%]">字段名</TableHead>
            <TableHead class="w-[21%]">类型</TableHead>
            <TableHead class="w-12 text-center">可空</TableHead>
            <TableHead class="w-[14%]">默认值</TableHead>
            <TableHead>说明</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow v-for="column in filtered" :key="column.name" :data-state="column.item?.id===selected?'selected':undefined" :class="{'matched':filter.trim()}">
            <TableCell class="font-mono">
              <button v-if="column.item" class="font-semibold" :aria-pressed="column.item.id===selected" @click="emit('locate',column.item)">{{ column.name }}</button>
              <span v-else>{{ column.name }}</span>
            </TableCell>
            <TableCell class="font-mono text-xs" :title="column.definition">{{column.type}}</TableCell>
            <TableCell class="text-center">{{column.nullable}}</TableCell>
            <TableCell class="font-mono text-xs">{{column.defaultValue}}</TableCell>
            <TableCell>{{column.description || '—'}}</TableCell>
          </TableRow>
        </TableBody>
      </Table>
      <p v-if="!filtered.length">{{filter ? '没有匹配的字段' : '此版本尚未登记字段'}}</p>
    </section>
    <DesignLiveSchema v-if="targets?.length" :key="path+':'+revision+':'+table.id" :targets="targets" :path="path" :revision="revision" :table="table"/>
    <Collapsible v-if="schema.links.length" class="statement" :default-open="focus?.kind==='edge'">
      <CollapsibleTrigger class="inline-flex items-center gap-2 font-semibold">数据关联 · {{schema.links.length}} <ChevronDown :size="15"/></CollapsibleTrigger>
      <CollapsibleContent>
      <button v-for="link in schema.links" :key="link.id" class="connection" @click="emit('locate',link.target)">
        <span>{{ link.title }}</span>
        <code>{{ link.from }}</code><ArrowRight :size="13"/><code>{{ link.to }}</code>
      </button>
      </CollapsibleContent>
    </Collapsible>
    <Collapsible v-if="schema.constraints.length" class="statement">
      <CollapsibleTrigger class="inline-flex items-center gap-2 font-semibold">索引与约束 · {{schema.constraints.length}} <ChevronDown :size="15"/></CollapsibleTrigger>
      <CollapsibleContent><code v-for="constraint in schema.constraints" :key="constraint" class="constraint">{{ constraint }}</code></CollapsibleContent>
    </Collapsible>
    <Collapsible v-if="schema.ddl" class="statement">
      <CollapsibleTrigger class="inline-flex items-center gap-2 font-semibold">建表 SQL <ChevronDown :size="15"/></CollapsibleTrigger>
      <CollapsibleContent><pre>{{ schema.ddl }}</pre></CollapsibleContent>
    </Collapsible>
  </aside>
</template>

<style scoped>
.table-details {min-width:0;min-height:0;overflow:auto;overscroll-behavior:contain;padding:0 20px 20px;border-left:1px solid var(--border);font-size:14px;overflow-wrap:anywhere}
header {padding:10px 0}
.table-heading {display:flex;align-items:center;gap:6px 10px;flex-wrap:wrap}
h2 {font:600 17px/1.5 var(--font-mono,monospace);min-width:0}
p,.step {font-size:13px;color:var(--muted-foreground)}
.step {margin-left:auto}
.schema-tag {height:24px;gap:4px;padding:0 8px;font-size:12px;color:var(--secondary-foreground)}
.schema-tag[data-state=open] svg {transform:rotate(180deg)}
.table-details > section {padding-bottom:10px}
.statement {padding:9px 0;border-top:1px solid var(--border)}
.statement {font-size:13px}
button {cursor:pointer;text-align:left;color:var(--accent-ink)}
.statement button[data-state=open] svg{transform:rotate(180deg)}
button:hover {text-decoration:underline}
.connection {display:flex;align-items:center;flex-wrap:wrap;gap:4px 8px;width:100%;margin-top:9px;font-size:12px}
.connection span {color:var(--foreground)}
.connection svg {flex:none}
.constraint,pre {display:block;font:12px/1.65 var(--font-mono,monospace);white-space:pre-wrap;margin-top:6px}
.focus-note,pre {background:var(--muted);border-radius:6px;padding:10px}
.focus-note {margin-bottom:12px}
.field-search {position:sticky;top:0;z-index:2;display:flex;align-items:center;gap:10px;padding:12px 0;background:var(--card);border-bottom:1px solid var(--border)}
.field-search span {font-size:12px;color:var(--muted-foreground);font-variant-numeric:tabular-nums}
.matched :deep([data-slot=table-cell]:first-child){background:var(--muted)}
:deep([data-slot=table-container]){border:1px solid var(--border);border-radius:var(--radius);max-height:60dvh}
:deep([data-slot=table-head]){position:sticky;top:0;background:var(--muted);height:34px}
:deep([data-slot=table-row][data-state=selected] [data-slot=table-cell]){background:color-mix(in srgb,var(--accent-ink) 12%,var(--card))}
:deep([data-slot=table-row][data-state=selected] [data-slot=table-cell]:first-child){box-shadow:inset 3px 0 var(--accent-ink)}
:deep([data-slot=table-cell]){line-height:1.55}
:deep([data-slot=table-cell] button){overflow-wrap:anywhere}
@media(max-width:930px){.table-details{border-left:0;border-top:1px solid var(--border);padding:0 14px 14px;min-height:290px}}
</style>
