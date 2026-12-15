<script setup>
import {computed, nextTick, ref, watch} from 'vue'
import {useMediaQuery} from '@vueuse/core'
import {ChevronDown} from '@lucide/vue'
import {Button, Card, CardHeader, CardTitle, CardContent, Input} from '../../shared/shadcn-ui.js'
import {executionEntries, executionIssue, groupSummary} from '../executionGroups.js'

const props = defineProps({steps:Array, index:Number, plan:Object, services:Array, label:Function, statusOf:Function, duration:Function})
const emit = defineEmits(['select'])
const query = ref(''), failures = ref(false), mobileOpen = ref(false), view = ref('apps')
const nav = ref(null), expanded = ref(new Set())
const mobile = useMediaQuery('(max-width: 767px)')
const long = computed(() => props.steps.length > 8)
const entries = computed(() => executionEntries(props.steps, props.plan, props.services || []))
const groups = computed(() => {
  const byService = new Map()
  for (const entry of entries.value) {
    if (!byService.has(entry.service)) byService.set(entry.service, {key:entry.service, title:entry.title, entries:[]})
    byService.get(entry.service).entries.push(entry)
  }
  return [...byService.values()]
})
const grouped = computed(() => groups.value.length > 1 && view.value === 'apps')
const current = computed(() => entries.value[props.index])
const visible = computed(() => entries.value.filter(({step,title,service}) =>
  (!failures.value || executionIssue(props.statusOf(step))) &&
  [title, service, step.name, step.node_id].join(' ').toLowerCase().includes(query.value.trim().toLowerCase())))
const sections = computed(() => {
  if (!grouped.value) return [{key:'', entries:visible.value}]
  const matches = new Set(visible.value)
  return groups.value.map(group => ({...group, summary:groupSummary(group.entries, props.steps, props.statusOf, props.label),
    total:group.entries.length, issue:group.entries.some(({step}) => executionIssue(props.statusOf(step))),
    entries:group.entries.filter(entry => matches.has(entry))})).filter(group => group.entries.length)
})
const filtering = computed(() => Boolean(query.value.trim() || failures.value))
const isOpen = key => filtering.value || expanded.value.has(key)
const inlineDetail = computed(() => mobile.value && props.steps.length > 1 && visible.value.includes(current.value) &&
  (grouped.value ? isOpen(current.value.service) : !long.value))
watch(() => current.value?.service, key => { if (key !== undefined) expanded.value.add(key) }, {immediate:true})
watch(() => props.index, async index => {
  // A dependency link in the detail can jump outside the current filters or collapsed group.
  if (!visible.value.includes(current.value)) { query.value = ''; failures.value = false }
  if (current.value) expanded.value.add(current.value.service)
  await nextTick()
  const target = nav.value?.querySelector(`[data-step-index="${index}"]`)
  if (target && target.getClientRects().length) target.scrollIntoView({block:'nearest'})
})
function setView(mode) {
  view.value = mode
  if (mode === 'order' && mobile.value) mobileOpen.value = true
}
function select(index) { emit('select', index); if (!grouped.value) mobileOpen.value = false }
function toggle(key) { if (expanded.value.has(key)) expanded.value.delete(key); else expanded.value.add(key) }
</script>
<template>
  <Card v-if="steps.length > 1" class="min-w-0 self-start gap-3">
    <CardHeader class="flex flex-row items-center justify-between"><CardTitle>执行步骤 <span class="text-muted-foreground">{{steps.length}}</span></CardTitle><Button v-if="long && !grouped" type="button" size="sm" variant="ghost" class="md:hidden" :aria-expanded="mobileOpen" @click="mobileOpen=!mobileOpen">{{mobileOpen?'收起':'选择步骤'}}</Button></CardHeader>
    <CardContent class="min-w-0 space-y-2">
      <div v-if="groups.length > 1" role="group" aria-label="步骤视图" class="flex flex-wrap gap-1">
        <Button v-for="option in [{key:'apps',name:'按应用'},{key:'order',name:'按执行顺序'}]" :key="option.key" size="sm" :variant="view===option.key?'secondary':'ghost'" :aria-pressed="view===option.key" @click="setView(option.key)">{{option.name}}</Button>
      </div>
      <div ref="nav" :class="['space-y-2',long && !grouped && !mobileOpen && 'hidden md:block']">
        <div v-if="long" class="flex flex-wrap items-center gap-2"><Input v-model="query" aria-label="搜索应用或步骤" placeholder="搜索应用或步骤"/><Button size="sm" variant="outline" :aria-pressed="failures" @click="failures=!failures">{{failures?'显示全部':'只看异常'}}</Button></div>
        <div :class="long && 'md:max-h-[52dvh] md:overflow-y-auto md:overscroll-contain'">
          <section v-for="group in sections" :key="group.key" :class="grouped && 'border-b border-border py-1 last:border-0'">
            <Button v-if="grouped" variant="ghost" class="h-auto min-h-11 w-full justify-start whitespace-normal px-2 text-left" :aria-expanded="isOpen(group.key)" :aria-disabled="filtering" @click="!filtering && toggle(group.key)">
              <ChevronDown aria-hidden="true" :class="['size-4 shrink-0', !isOpen(group.key) && '-rotate-90']"/>
              <span class="grid min-w-0 flex-1 gap-0.5 break-words"><span class="font-medium">{{group.title}}</span><span :class="['text-xs font-normal', group.issue?'text-destructive':'text-muted-foreground']">{{group.summary}}</span></span><small class="shrink-0 text-muted-foreground">{{group.total}} 步</small>
            </Button>
            <ol v-if="!grouped || isOpen(group.key)" :aria-label="grouped ? group.title+'的执行步骤' : '选择执行步骤'" class="space-y-1" :class="grouped && 'ps-3'">
              <li v-for="{step,index:i} in group.entries" :key="step.node_id+':'+(step.service||'')">
                <Button type="button" :variant="index===i?'secondary':'ghost'" :data-step-index="i" class="h-auto min-h-10 w-full justify-start gap-2 whitespace-normal px-2 py-2 text-left" :aria-current="index===i?'step':undefined" @click="select(i)">
                  <span class="shrink-0 text-xs tabular-nums text-muted-foreground">{{String(i+1).padStart(2,'0')}}</span>
                  <span class="min-w-0 flex-1 break-words">{{step.name}}</span>
                  <span class="max-w-[42%] text-right text-xs font-normal" :class="executionIssue(statusOf(step))?'text-destructive':'text-muted-foreground'">{{label(step)}}<span v-if="duration(step)" class="block tabular-nums">{{duration(step)}}</span></span>
                </Button>
                <slot v-if="inlineDetail && index===i"/>
              </li>
            </ol>
          </section>
        </div>
        <p v-if="!visible.length" role="status">没有匹配的步骤</p>
      </div>
    </CardContent>
  </Card>
  <slot v-if="!inlineDetail"/>
</template>
