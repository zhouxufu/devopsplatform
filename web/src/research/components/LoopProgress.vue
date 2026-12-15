<script setup>
import {computed} from 'vue'
import {loopStages,loopStageIndex,loopTone} from '../workLoop.js'
const props=defineProps({stage:String,state:String,compact:Boolean})
const current=computed(()=>loopStageIndex(props.stage))
</script>
<template>
 <ol class="loop-progress" :class="{compact}" :data-tone="loopTone(state)" aria-label="跟进阶段">
  <li v-for="([key,label],index) in loopStages" :key="key" :aria-current="index===current?'step':undefined" :class="{prior:index<current}">
   <span aria-hidden="true">{{index+1}}</span><span :class="{'sr-only':compact}">{{label}}</span>
  </li>
 </ol>
</template>
<style scoped>
.loop-progress{--phase:var(--info);display:grid;grid-template-columns:repeat(6,minmax(0,1fr));gap:.25rem;color:var(--muted-foreground);font-size:.75rem}
.loop-progress[data-tone=ok]{--phase:var(--ok)}
.loop-progress[data-tone=danger]{--phase:var(--danger)}
.loop-progress[data-tone=warn]{--phase:var(--warn)}
.loop-progress[data-tone=mute]{--phase:var(--muted-foreground)}
.loop-progress li{position:relative;display:grid;justify-items:center;gap:.5rem;text-align:center}
.loop-progress li span:first-child{display:grid;place-items:center;width:1.75rem;height:1.75rem;border-radius:50%;background:var(--muted);font-variant-numeric:tabular-nums}
.loop-progress:not(.compact) li:not(:last-child)::after{content:"";position:absolute;top:.875rem;left:calc(50% + 1.125rem);width:calc(100% - 2rem);height:2px;background:var(--border)}
.loop-progress li.prior span:first-child,.loop-progress:not(.compact) li.prior::after{background:var(--info-soft);color:var(--info)}
.loop-progress li[aria-current]{font-weight:600;color:var(--phase)}
.loop-progress li[aria-current] span:first-child{background:var(--phase);color:var(--card);box-shadow:0 0 0 4px color-mix(in srgb,var(--phase) 12%,transparent)}
.compact li span:first-child{width:100%;height:.3125rem;border-radius:2px;font-size:0;background:var(--border);box-shadow:none!important}
.compact li.prior span:first-child{background:color-mix(in srgb,var(--info) 55%,var(--card))}
@media(max-width:650px){.loop-progress:not(.compact){grid-template-columns:repeat(3,minmax(0,1fr));row-gap:.875rem}.loop-progress li:nth-child(3)::after{display:none}}
</style>
