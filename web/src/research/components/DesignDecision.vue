<script setup>
import { computed } from 'vue'
import { ArrowRight, GitBranch, MoveRight, Workflow } from '@lucide/vue'
import MarkdownContent from '../../shared/components/MarkdownContent.vue'

const props = defineProps({ decision: Object })
defineEmits(['inspect', 'openFlow'])
const chosen = defineModel({ type: String, default: '' })
const active = computed(() => props.decision.paths.find(path => path.edge.id === chosen.value) || props.decision.paths[0])
</script>

<template>
  <figure class="decision">
    <figcaption>
      <GitBranch :size="17" />{{ decision.source.title }}
      <button @click="$emit('openFlow', active.result)"><Workflow :size="15" />完整流程</button>
    </figcaption>
    <div class="branches">
      <button v-for="branch in decision.paths" :key="branch.edge.id" class="branch"
              :aria-pressed="branch === active" @click="chosen = branch.edge.id">
        <span>{{ branch.edge.title }}</span>
        <strong>{{ branch.result.title }}</strong>
        <template v-if="branch.follow">
          <span class="follow">{{ branch.follow.title }}<MoveRight :size="19" /></span>
          <b>{{ branch.end.title }}</b>
        </template>
      </button>
    </div>
    <div class="reason" aria-live="polite">
      <MarkdownContent v-if="active.result.text" :content="active.result.text" label="分支说明" />
      <button @click="$emit('inspect',active.result)">查看依据<ArrowRight :size="15" /></button>
    </div>
  </figure>
</template>

<style scoped>
.decision {
  container-type:inline-size;
  margin:22px 0 26px;
  padding:18px 22px 14px;
  background:color-mix(in srgb,var(--accent-ink) 4%,var(--card));
  border:1px solid color-mix(in srgb,var(--accent-ink) 18%,var(--border));
  border-radius:12px;
}
figcaption,.reason,button,.follow {display:flex;align-items:center;gap:8px}
figcaption {font-size:15px;font-weight:650}
figcaption svg {color:var(--accent-ink)}
button {cursor:pointer;font-size:13px;font-weight:500;color:var(--accent-ink)}
figcaption button,.reason button {margin-left:auto;flex:none}
button:hover {text-decoration:underline}
.branches {margin:14px 0 12px;display:grid;gap:6px}
.branch {
  width:100%;display:grid;grid-template-columns: 1.5fr 1fr 1fr 1fr;
  padding:11px 16px;text-align:left;border-radius:8px;border:1px solid var(--border);
  font-size:14px;color:var(--foreground);background:var(--card);
}
.branch:hover,.branch[aria-pressed=true] {border-color:var(--accent-ink);text-decoration:none}
.branch[aria-pressed=true] {background:var(--accent-ink);color:var(--background)}
.branch strong {font-weight:650}
.branch b {font-weight:500}
.follow {font-size:13px;opacity:.82}
.reason {min-height:44px;gap:20px}
@container (max-width:560px) {
  .branch {grid-template-columns:1.5fr 1fr;font-size:13px;padding:10px;gap:5px}
  .reason {flex-wrap:wrap;gap:6px}
}
@media (max-width:650px){.decision{padding:12px}}
</style>
