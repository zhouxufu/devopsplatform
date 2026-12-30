<script setup>
import {computed} from 'vue'
import {Accordion, AccordionItem, AccordionTrigger, AccordionContent} from '../../shared/shadcn-ui.js'
import SQLPlanPreview from './SQLPlanPreview.vue'
import NacosPlanPreview from './NacosPlanPreview.vue'
import ESPlanPreview from '../components/ESPlanPreview.vue'
import RedisPlanPreview from './RedisPlanPreview.vue'

const props = defineProps({step:Object, run:Object, redisExecutions:Array, nacosExecutions:Array})
const fields = {mysql:'sql_plans', nacos:'nacos_plans', elasticsearch:'elasticsearch_plans',redis:'redis_plans'}
const plans = computed(() => (props.run.plan[fields[props.step.kind]] || []).filter(plan => plan.node_id === props.step.node_id))
const targets = computed(() => plans.value.flatMap(plan => {
  if (props.step.kind === 'mysql') return [{name:[plan.connection, plan.database].filter(Boolean).join(' / '), info:plan.statements?.length ? `${plan.statements.length} 条 SQL` : ''}]
  if (props.step.kind === 'elasticsearch') return [{name:plan.index,info:plan.missing.length+' 个新增字段'}]
  if (props.step.kind === 'redis') return (plan.changes || []).map(change => ({name:[change.connection, change.db != null && `DB ${change.db}`].filter(Boolean).join(' / '), info:change.commands?.length ? `${change.commands.length} 条命令` : ''}))
  return (plan.configs || []).map(config => ({name:config.data_id, info:[config.group, ...(config.diff || []).slice(0,2).map(diff => diff.key), (config.diff?.length > 2) && `共 ${config.diff.length} 项`].filter(Boolean).join(' · ')}))
}))
const titles = {mysql:'SQL 执行计划', nacos:'配置变更计划', elasticsearch:'ES Mapping 计划',redis:'Redis 命令计划'}
</script>
<template>
  <section v-if="plans.length" class="my-4 min-w-0 border-y py-3 text-sm" aria-label="当前节点审核计划">
    <h4 class="mb-2 font-medium">{{ titles[step.kind] }}</h4>
    <div v-for="(target,i) in targets.slice(0,3)" :key="i" class="flex min-w-0 flex-wrap items-baseline gap-x-3 break-all py-0.5">
      <code v-if="target.name" class="font-mono text-sm">{{ target.name }}</code><span v-if="target.info" class="text-muted-foreground">{{ target.info }}</span>
    </div>
    <small v-if="targets.length > 3">另有 {{ targets.length - 3 }} 个目标</small>
    <Accordion type="single" collapsible>
      <AccordionItem value="plan" class="border-0"><AccordionTrigger class="w-fit gap-2 py-2">{{step.kind==='nacos'?'查看配置差异':'查看计划明细'}}</AccordionTrigger>
        <AccordionContent>
          <SQLPlanPreview v-if="step.kind==='mysql'" :plans="plans" :baselines="run.sql_stage_baselines || []"/>
          <NacosPlanPreview v-else-if="step.kind==='nacos'" :plans="plans" :executions="nacosExecutions.filter(e=>!e.node_id || e.node_id===step.node_id)"/>
          <ESPlanPreview v-else-if="step.kind==='elasticsearch'" :plans="plans"/>
          <RedisPlanPreview v-else :plans="plans" :executions="redisExecutions"/>
        </AccordionContent>
      </AccordionItem>
    </Accordion>
  </section>
</template>
