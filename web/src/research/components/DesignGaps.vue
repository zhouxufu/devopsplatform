<script setup>
defineProps({ gaps: Array })
const labels = { draft: '草稿', excluded: '本次未选', not_linked: '未关联本需求', unbound: '缺少变更编号', outside_design: '设计未引用', unknown: '暂无法对照' }
</script>
<template>
 <section v-if="gaps?.length" class="my-2 space-y-1 text-sm" aria-label="设计范围对照">
  <h3 class="font-medium">设计范围对照 · {{gaps.length}}</h3>
  <div v-for="(gap,index) in gaps" :key="index" class="text-muted-foreground break-words"><span v-if="gap.work_item_id">#{{gap.work_item_id}} · </span>{{gap.ref?.replace(/^change:/,'变更 #') || gap.item}} {{labels[gap.state] || gap.state}}</div>
 </section>
</template>
