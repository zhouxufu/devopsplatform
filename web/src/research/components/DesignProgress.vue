<script setup>
import { computed, ref } from 'vue'
import { ClipboardCheck } from '@lucide/vue'
import { Button, Popover, PopoverTrigger, PopoverContent } from '../../shared/shadcn-ui.js'
import { matrixStatus } from '../developmentReport.js'
import { designStatus, designAction } from '../designEvidence.js'

const props = defineProps({ progress: {type: Object, required: true}, items: Array })
const emit = defineEmits(['locate'])
const open = ref(false)
const environment = ref('')
const pendingOnly = ref(false)
const index = computed(() => new Map(props.items.map(item => [item.id,item])))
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
      <p v-if="progress.unmapped_changes?.length" class="break-words text-muted-foreground">待关联步骤的变更 {{progress.unmapped_changes.join('、')}}</p>
      <p v-if="progress.unassigned?.length" class="text-muted-foreground">{{progress.unassigned.length}} 项未分配步骤，单独核对</p>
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
