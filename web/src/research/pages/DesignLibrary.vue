<script setup>
import {computed,ref,watch} from 'vue'
import {useRoute} from 'vue-router'
import {Plus} from '@lucide/vue'
import {Button,Dialog,DialogHeader,DialogTitle,DialogDescription,DialogContent} from '../../shared/shadcn-ui.js'
import DesignList from '../components/DesignList.vue'

const route=useRoute()
const creating=ref(false)
const filters=computed(()=>{
 const {q,kind,page}=route.query
 return {
  q:typeof q==='string'?q.slice(0,120):'',
  kind:['bug','requirement'].includes(kind)?kind:'',
  page:/^[1-9]\d{0,5}$/.test(page)?Number(page):1,
 }
})
watch(()=>route.fullPath,()=>{creating.value=false})
</script>

<template>
<div class="space-y-5">
 <header class="flex items-center justify-between gap-3">
  <h1 class="text-xl font-semibold">设计文档</h1>
  <Button @click="creating=true"><Plus/>新建设计</Button>
 </header>
 <DesignList :filters="filters"/>
 <Dialog v-model:open="creating">
  <DialogContent class="sm:max-w-xl max-h-[90dvh] overflow-auto">
   <DialogHeader>
    <DialogTitle>选择需求或 Bug</DialogTitle>
    <DialogDescription>只显示你可以编辑且还没有设计文档的工作项。</DialogDescription>
   </DialogHeader>
   <DesignList picker :filters="filters"/>
  </DialogContent>
 </Dialog>
</div>
</template>
