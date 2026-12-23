import {watch} from 'vue'

// A design may be hosted in a workspace iframe or opened directly.
export function followDesignSidebar(temporaryOpen, plugin, path) {
  return watch(
    () => plugin() === 'research' && /^#?\/work\/\d+\/design\/?(?:[?#]|$)/.test(path() || ''),
    active => { temporaryOpen.value = active ? false : undefined },
    {immediate:true},
  )
}
