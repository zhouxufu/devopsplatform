<script setup>
import { computed, ref, watch, onMounted, onBeforeUnmount } from 'vue'
import ConsoleIcon from './ConsoleIcon.vue'
import { Tabs, TabsList, TabsTrigger, Button, ContextMenu, ContextMenuTrigger, ContextMenuContent, ContextMenuItem } from '@/shared/shadcn-ui.js'
import { SearchIcon } from '@lucide/vue'
import ContextMenuButton from '../shared/components/ContextMenuButton.vue'

const props = defineProps({
  breadcrumbs: {
    type: Array,
    default: () => []
  },
  tabs: {
    type: Array,
    default: () => []
  },
  canClose: {
    type: Function,
    required: true
  },
  activeTab: {
    type: [String, Number],
    default: '0'
  },
  appMenuGroups: {
    type: Array,
    default: () => []
  },
  envMenuGroups: {
    type: Array,
    default: () => []
  },
  currentApp: {
    type: String,
    default: ''
  },
  currentEnv: {
    type: String,
    default: ''
  }
})

defineEmits(['tab-change', 'tab-duplicate', 'app-select', 'env-select', 'search-open', 'tab-close'])

const appLabel = computed(() => props.currentApp || '应用')
const envLabel = computed(() => props.currentEnv || '环境')

const header = ref(null)
let tabObserver
function revealTab() {
  const tab = header.value?.querySelector('[role="tab"][aria-selected="true"]')
  tab?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
}
onMounted(() => {
  tabObserver = new ResizeObserver(revealTab)
  tabObserver.observe(header.value)
})
onBeforeUnmount(() => tabObserver?.disconnect())
watch(() => [props.activeTab, props.tabs], revealTab, { flush: 'post' })

const closeActions = [
  { value: 'current', label: '关闭当前标签页' },
  { value: 'other', label: '关闭其他标签页' },
  { value: 'left', label: '关闭左侧标签页' },
  { value: 'right', label: '关闭右侧标签页' }
]
</script>

<template>
  <header ref="header" data-slot="shell-header-merged" class="flex h-14 shrink-0 items-center gap-2 border-b px-4">
    <slot name="leading" />
    <span class="sr-only">{{ breadcrumbs.join(' / ') }}</span>

    <!-- 内联 Tabs -->
    <Tabs
      v-if="tabs.length"
      :model-value="String(activeTab)"
      activation-mode="manual"
      class="h-full min-h-0 min-w-0 flex-1 overflow-x-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
      @update:model-value="value => $emit('tab-change', value)"
    >
      <TabsList variant="line" class="h-full! w-max min-w-full shrink-0 justify-start rounded-none bg-transparent p-0">
        <ContextMenu v-for="tab in tabs" :key="tab.value">
          <ContextMenuTrigger class="inline-flex h-full shrink-0">
            <TabsTrigger
              :value="String(tab.value)"
              :title="tab.label"
              class="h-full! max-w-64 flex-none gap-2 rounded-none px-3 text-[13px] data-[state=active]:font-semibold"
              @dblclick.left.prevent.stop="canClose('current', tab.value) && $emit('tab-close', 'current', tab.value)"
              @mousedown.middle.prevent
              @auxclick.middle.prevent.stop="canClose('current', tab.value) && $emit('tab-close', 'current', tab.value)"
            >
              <ConsoleIcon :name="tab.icon" :size="14"/>
              <span class="truncate">{{ tab.label }}</span>
            </TabsTrigger>
          </ContextMenuTrigger>
          <ContextMenuContent :aria-label="`${tab.label}的标签页操作`">
            <ContextMenuItem v-if="String(tab.value)!=='0'" @select="$emit('tab-duplicate',tab.value)">在新标签打开</ContextMenuItem>
            <ContextMenuItem
              v-for="action in closeActions"
              :key="action.value"
              :disabled="!canClose(action.value, tab.value)"
              @select="$emit('tab-close', action.value, tab.value)"
            >
              {{ action.label }}
            </ContextMenuItem>
          </ContextMenuContent>
        </ContextMenu>
      </TabsList>
    </Tabs>

    <div class="ml-auto flex items-center gap-1.5">
      <!-- 应用/环境下拉菜单 -->
      <ContextMenuButton
        v-if="appMenuGroups.length"
        :label="appLabel" icon="app"
        :groups="appMenuGroups"
        @select="$emit('app-select', $event)"
      />
      <ContextMenuButton
        v-if="envMenuGroups.length"
        :label="envLabel" icon="environment"
        :groups="envMenuGroups"
        @select="$emit('env-select', $event)"
      />

      <!-- 全局搜索按钮 -->
      <Button
        variant="ghost"
        size="sm"
        class="gap-2 text-muted-foreground xl:w-52 xl:justify-start xl:border xl:bg-muted/40"
        aria-label="搜索应用、环境"
        title="搜索应用、环境 (Ctrl+K / ⌘K)"
        @click="$emit('search-open')"
      >
        <SearchIcon class="size-4" />
        <span class="hidden xl:inline">搜索应用、环境</span>
        <kbd class="ml-auto hidden rounded border bg-background px-1 text-xs xl:inline">Ctrl+K</kbd>
      </Button>

      <!-- 其他操作槽位 -->
      <slot name="actions" />
    </div>
  </header>
</template>

<style scoped>
::-webkit-scrollbar {
  display: none;
}
</style>
