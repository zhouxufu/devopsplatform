<script setup>
import {computed,ref} from 'vue'
import {useMediaQuery} from '@vueuse/core'
import {ResizablePanelGroup,ResizablePanel,ResizableHandle} from '@/components/ui/resizable'

const props=defineProps({view:String})
const stacked=useMediaQuery('(max-width: 930px)')
const direction=computed(()=>stacked.value?'vertical':'horizontal')
const preset=computed(()=>stacked.value?'stacked':props.view==='er'?'schema':'graph')
const sizes={stacked:54,schema:56,graph:72}
const canvas=ref(null)
const remembered={}
function saveLayout(layout){
 if(layout.length===2)remembered[preset.value]=layout[0]
}
</script>

<template>
 <div v-if="view==='doc'" class="panes"><slot/><slot name="inspector"/></div>
 <ResizablePanelGroup v-else :key="preset" class="design-split" :direction="direction" :keyboard-resize-by="3" @layout="saveLayout">
  <ResizablePanel ref="canvas" :order="0" :default-size="remembered[preset]??sizes[preset]" :min-size="32" class="min-h-0 min-w-0"><slot/></ResizablePanel>
  <ResizableHandle with-handle class="split-handle" aria-label="调整画布与详情区域大小" title="拖动调整大小，双击恢复默认比例" @dblclick="canvas?.resize(sizes[preset])"/>
  <ResizablePanel :order="1" :min-size="stacked?26:20" class="min-h-0 min-w-0"><slot name="inspector"/></ResizablePanel>
 </ResizablePanelGroup>
</template>

<style scoped>
.design-split{flex:1;min-width:0;min-height:420px;overflow:hidden;border:1px solid var(--border);border-radius:12px;background:var(--card)}
.split-handle{width:9px;flex:none;background:var(--muted);touch-action:none}
.split-handle:after{width:13px}
.split-handle :deep(>div){height:36px;background:var(--muted-foreground)}
.split-handle:is(:hover,:focus-visible,[data-state=drag]) :deep(>div){background:var(--accent-ink)}
@media(max-width:930px){
 .design-split{min-height:520px}
 .split-handle{width:100%;height:9px}
 .split-handle:after{width:100%;height:13px}
}
</style>
