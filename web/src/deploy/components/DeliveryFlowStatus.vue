<script setup>
import {computed} from 'vue'
import {deliveryFlow} from '../deliveryFlow.js'
import {Badge} from '../../shared/shadcn-ui.js'
const props=defineProps({run:Object,phase:Number,error:String,compact:Boolean})
const flow=computed(()=>deliveryFlow(props.run,props.phase||1))
</script>
<template>
<section class="mb-4 min-w-0 space-y-2 border-b pb-3" aria-label="交付工作台进度">
 <div class="flex flex-wrap items-center gap-2 text-sm" role="status">
  <h3 class="font-semibold">交付进度</h3>
  <Badge :variant="flow.attention?'destructive':'secondary'">{{flow.label}}</Badge>
  <span class="min-w-0 break-words text-muted-foreground">{{flow.next}}</span>
 </div>
 <ol v-if="!compact" class="flex items-center gap-3 text-sm">
  <li v-for="(stage,i) in flow.stages" :key="stage" :aria-current="i===flow.index?'step':undefined"
      class="flex min-w-0 items-center gap-2 lg:flex-1"
      :class="i===flow.index?'font-semibold':'max-lg:sr-only text-muted-foreground'">
   <span class="grid size-6 shrink-0 place-items-center rounded-full text-xs tabular-nums"
         :class="i===flow.index?'bg-foreground text-background':'bg-muted'">{{i+1}}</span>
   <span>{{stage}}</span>
   <span v-if="i===flow.index" class="text-xs font-normal text-muted-foreground lg:hidden">第 {{i+1}} / {{flow.stages.length}} 阶段</span>
   <span v-if="i<flow.stages.length-1" aria-hidden="true" class="hidden flex-1 border-t lg:block"></span>
  </li>
 </ol>
 <p v-if="error" role="alert" class="break-words text-sm text-destructive">{{error}}</p>
 <p v-if="run?.blocked_reason && run.blocked_reason!==flow.next" class="break-words text-sm text-destructive">{{run.blocked_reason}}</p>
</section>
</template>
