<script setup>
import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from '../../shared/shadcn-ui.js'
defineProps({plans: Array})
const actions = {create:'创建索引',add_fields:'补充字段',verify:'已一致，仅核验'}
</script>

<template>
  <section v-for="plan in plans" :key="plan.change_id || plan.resource_alias" class="min-w-0 space-y-2 py-2 text-sm">
    <strong class="break-all">{{ actions[plan.action] || 'ES Mapping' }} · {{ plan.index || plan.resource_alias }}</strong>
    <div v-if="plan.index_alias" class="break-all">别名 {{ plan.index_alias }}</div>
    <Accordion type="single" collapsible :default-value="plan.missing?.length ? 'fields' : undefined">
      <AccordionItem value="fields">
      <AccordionTrigger>{{ plan.fields?.length }} 个字段<span v-if="plan.missing"> · 新增 {{ plan.missing.length }} 个</span></AccordionTrigger>
      <AccordionContent>
      <dl class="mt-2 divide-y">
        <div v-for="field in plan.fields" :key="field.path" class="flex flex-wrap justify-between gap-2 py-1">
          <dt class="break-all font-mono">{{ field.path }}</dt>
          <dd>{{ field.type }} {{ field.analyzer }} <strong v-if="plan.missing?.some(f=>f.path===field.path)">新增</strong></dd>
        </div>
      </dl>
    </AccordionContent>
      </AccordionItem>
    </Accordion>
  </section>
</template>
