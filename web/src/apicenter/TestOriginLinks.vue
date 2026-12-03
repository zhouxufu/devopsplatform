<script setup>
import {Button} from '../shared/shadcn-ui.js'
import {openWorkspace} from '../research/api.js'
import {originQuery} from './testDocumentOrigin.js'
defineProps({origin:Object})
</script>
<template>
 <div v-if="origin" class="flex flex-wrap items-center gap-1 text-sm" aria-label="测试来源">
  <Button type="button" variant="link" size="sm" @click="openWorkspace('api-center','#/documents?'+originQuery(origin))">来源接口 · 快照 #{{origin.snapshot_id}}</Button>
  <Button v-if="origin.work_item_id" type="button" variant="link" size="sm" @click="openWorkspace('research','#/work/'+origin.work_item_id)">来源工作项 #{{origin.work_item_id}}</Button>
 </div>
</template>
