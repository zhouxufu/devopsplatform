<script setup>
import { computed, ref } from 'vue'
import { ClipboardCheck, ChevronRight } from '@lucide/vue'
import DesignGaps from './DesignGaps.vue'
import { resourceLink } from '../designGraph.js'
import { openWorkspace } from '../api.js'
import OptionPicker from '../../shared/components/OptionPicker.vue'
import { Button, Input, Collapsible, CollapsibleTrigger, CollapsibleContent, Popover, PopoverTrigger, PopoverContent } from '../../shared/shadcn-ui.js'
import { matrixStatus } from '../developmentReport.js'
import { designStatus, designAction, designBindings } from '../designEvidence.js'

const props = defineProps({ progress: {type: Object, required: true}, items: Array, links: Object, review: Object, editable: Boolean, busy: Boolean, issue: String, stale: Boolean })
const emit = defineEmits(['locate','bind','refresh'])
const open = ref(false)
const environment = ref('')
const pendingOnly = ref(false)
const index = computed(() => new Map(props.items.map(item => [item.id,item])))
const editing = ref(false)
const changes = ref(Object.create(null))
const scenarios = ref(Object.create(null))
const missing = computed(() => props.progress.steps.flatMap(step => step.missing_scenarios || []))
const bindings = computed(() => designBindings(props.progress, changes.value, scenarios.value))
function stepOptions(change) {
  return props.progress.steps.map(step => {
    const candidate = change.candidate_steps?.includes(step.id)
    const name = index.value.get(step.id)?.title || step.id
    return {value:step.id, label:candidate ? name + ' · 同应用' : name}
  })
}
const summary = computed(() => props.progress.environments?.find(row => row.environment === environment.value) || props.progress.environments?.[0])
const rows = computed(() => props.progress.steps.filter(step => !pendingOnly.value || !summary.value || summary.value.pending?.includes(step.id)).map(step => ({
  step, cell: step.environments?.find(cell => cell.environment === summary.value?.environment)
})))
function locate(id) {
  const node = index.value.get(id)
  if (!node) return
  open.value = false
  emit('locate', node)
}
</script>

<template>
  <Popover v-model:open="open">
    <PopoverTrigger as-child>
      <Button variant="outline" size="sm" class="shrink-0"><ClipboardCheck/>交付核对</Button>
    </PopoverTrigger>
    <PopoverContent align="start" class="w-[min(38rem,92vw)] max-h-[75vh] overflow-auto space-y-3 text-sm" aria-label="设计交付核对">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <strong>设计 v{{progress.revision}} · {{progress.item_count}} 项 · {{progress.steps.length}} 个步骤</strong>
        <Button v-if="summary" size="sm" variant="ghost" :aria-pressed="pendingOnly" @click="pendingOnly = !pendingOnly">{{pendingOnly?'显示全部':'只看待核对'}}</Button>
      </div>
      <div v-if="summary" class="flex flex-wrap gap-2 items-center">
        <Button v-for="env in progress.environments" :key="env.environment" size="sm" :variant="env===summary?'secondary':'ghost'" :aria-pressed="env===summary" @click="environment=env.environment">{{env.environment}}</Button>
        <span>已交付 {{summary.delivered}} · 已验证 {{summary.verified}} · 待核对 {{summary.pending?.length || 0}}</span>
      </div>
      <p v-else class="text-muted-foreground">暂无可核对的环境记录</p>
      <p v-if="review?.unavailable">本人研发记录暂时无法核对</p>
      <p v-else-if="review">本人关联会话 · 待登记 {{review.missing || 0}} · 待复核 {{review.review || 0}}</p>
      <p v-if="progress.unmapped_changes?.length" class="break-words text-muted-foreground">待关联步骤的变更 {{progress.unmapped_changes.length}} 项</p>
      <p v-if="progress.unassigned?.length" class="text-muted-foreground">{{progress.unassigned.length}} 项未分配步骤，单独核对</p>
      <template v-if="editable && (missing.length || progress.change_options?.length)">
        <Button variant="outline" size="sm" :aria-expanded="editing" @click="editing = !editing">
          {{editing ? '收起关联' : '补充关联'}} · 变更 {{progress.change_options?.length || 0}} · 场景 {{missing.length}}
        </Button>
        <div v-if="editing" class="space-y-3 border-t pt-3">
          <div v-for="change in progress.change_options" :key="change.ref" class="grid items-center gap-2 sm:grid-cols-2">
            <span class="break-words">{{change.ref}} · {{change.title}}<span class="block text-xs text-muted-foreground">{{change.service}}</span></span>
            <OptionPicker v-model="changes[change.ref]" :aria-label="change.ref+' 对应步骤'" :options="stepOptions(change)" all-label="选择业务步骤" :disabled="busy || stale"/>
          </div>
          <label v-for="item in missing" :key="item" class="grid items-center gap-2 sm:grid-cols-2">
            {{index.get(item)?.title || item}}
            <Input v-model="scenarios[item]" inputmode="numeric" placeholder="已有场景编号" :disabled="busy || stale"/>
          </label>
          <p v-if="!bindings" class="text-destructive" role="alert">请输入有效的场景编号</p>
          <p v-if="issue" class="text-destructive" role="alert">{{issue}}</p>
          <Button v-if="stale" size="sm" :disabled="busy" @click="emit('refresh')">重新读取设计</Button>
          <Button v-else size="sm" :disabled="busy || !bindings?.length" @click="emit('bind',bindings)">保存关联 · {{bindings?.length || 0}} 项</Button>
        </div>
      </template>
      <Collapsible v-if="links?.auto?.length || links?.gaps?.length || links?.handoffs?.length" class="border-t pt-2">
        <CollapsibleTrigger class="flex items-center gap-1 font-medium">变更与接口对接清单<ChevronRight :size="15"/></CollapsibleTrigger>
        <CollapsibleContent class="space-y-2 py-2">
          <p v-if="links.changes">已登记 {{Object.keys(links.changes).length}} 项变更 · {{Object.keys(links.operations || {}).length}} 条接口修订</p>
          <p v-for="entry in links.handoffs" :key="entry.id">对接清单 #{{entry.id}} · 修订 {{entry.revision}}</p>
          <p v-if="links.more_handoffs">还有更多对接清单</p>
          <Button v-for="entry in links.auto" :key="entry.ref" variant="link" class="h-auto w-full justify-start whitespace-normal text-left" @click="openWorkspace(...resourceLink({kind:'change',ref:entry.ref}))">#{{entry.ref.slice(7)}} · {{entry.title}}</Button>
          <DesignGaps :gaps="links.gaps"/>
        </CollapsibleContent>
      </Collapsible>
      <p v-if="!rows.length">{{progress.steps.length ? '该环境下的步骤均已验证' : '暂无业务步骤'}}</p>
      <section v-for="{step,cell} in rows" :key="step.id" class="space-y-1 border-t pt-2">
        <div class="flex flex-wrap justify-between gap-2 items-baseline">
          <Button size="sm" variant="link" class="h-auto p-0 text-left whitespace-normal" @click="locate(step.id)">{{index.get(step.id)?.title || step.id}}</Button>
          <span v-if="cell" class="font-medium">{{designAction(cell.decision)}}</span>
        </div>
        <div class="flex flex-wrap gap-x-4 gap-y-1 text-muted-foreground">
          <span>研发 · {{designStatus(step.development)}}</span>
          <template v-if="cell"><span>发布 · {{matrixStatus[cell.delivery] || designStatus(cell.delivery)}}</span><span>测试 · {{designStatus(cell.verification)}}</span></template>
        </div>
        <Button v-for="id in step.tests" :key="id" variant="link" size="sm" class="h-auto pl-0" @click="locate(id)">{{index.get(id)?.title || id}}</Button>
        <p v-if="cell?.decision?.evidence_refs?.length" class="break-all text-xs text-muted-foreground">{{cell.decision.evidence_refs.join(' · ')}}</p>
      </section>
    </PopoverContent>
  </Popover>
</template>
