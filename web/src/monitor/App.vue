<script setup>
import PageSurface from '../shared/components/PageSurface.vue'
import {useRoute as useMenuRoute,useRouter as useMenuRouter} from 'vue-router'

import {ref, provide, watch, onMounted, onBeforeUnmount} from 'vue'

import PlatformNav from '../shared/components/PlatformNav.vue'
import WorkspaceSidebar from '../shared/components/WorkspaceSidebar.vue'
import PlatformPanel from '../shared/components/PlatformPanel.vue'
import UiIcon from '../shared/components/UiIcon.vue'

const embedded = window.parent !== window
const platformPanel = ref('')
// 全局服务（嵌入模式由壳广播；独立模式顶栏选择）
const curSvc = ref('')
const curEnvironment = ref('')
const services = ref([])
const environments = ref([])
const workspaceApplications = ref([])
const workspaceEnvironments = ref([])
function selectScope(key, value) {
  if (key === 'service') curSvc.value = value
  else curEnvironment.value = value
  if (embedded) window.parent.postMessage({type:'context.update',[key]:value}, location.origin)
}
const contextRange = ref([Date.now() - 15 * 60000, Date.now()])
provide('curSvc', curSvc)
provide('curEnvironment', curEnvironment)
provide('environments', environments)
provide('contextRange', contextRange)
provide('embedded', embedded)
function onContext(e) {
  if (e.source !== window.parent || e.origin !== location.origin) return
  const d = e.data
  if (d?.type === 'context.sync' && typeof d.service === 'string') {
    if (Array.isArray(d.applications)) workspaceApplications.value = d.applications
    if (Array.isArray(d.environments)) workspaceEnvironments.value = d.environments
    curSvc.value = d.service
    curEnvironment.value = typeof d.environment === 'string' ? d.environment : ''
    if (Number(d.rangeStart) && Number(d.rangeEnd) > Number(d.rangeStart)) {
      contextRange.value = [Number(d.rangeStart), Number(d.rangeEnd)]
    }
  }
}
window.addEventListener('message', onContext)
try { if (embedded) window.parent.postMessage({ type: 'context.request' }, location.origin) } catch {}
async function loadEnvironments() {
  const [observed, configured] = await Promise.all([
    fetch('api/environments?' + new URLSearchParams({ service: curSvc.value || '' })).then(r => r.json()).catch(() => []),
    fetch('/api/plugins/deploy/api/environments').then(r => r.json()).catch(() => []),
  ])
  environments.value = [...new Set([...(configured || []).map(e => e.name), ...(observed || [])].filter(Boolean))]
  if (!embedded && curEnvironment.value && !environments.value.includes(curEnvironment.value)) curEnvironment.value = ''
  if (!embedded && !curEnvironment.value && environments.value.length) {
    curEnvironment.value = environments.value.includes('test') ? 'test' : environments.value[0]
  }
}
onMounted(async () => {
  const [derived, otlp] = await Promise.all([
    fetch('api/services').then(r => r.json()).catch(() => []),
    fetch('api/otlp/services').then(r => r.json()).catch(() => []),
  ])
  services.value = [...new Set([...(derived || []), ...(otlp || [])])].sort()
  if (!embedded && !curSvc.value) curSvc.value = services.value[0] || ''
  loadEnvironments()
})
watch(curSvc, loadEnvironments)
onBeforeUnmount(() => window.removeEventListener('message', onContext))
const NAV = [
  ['/', 'monitor', '总览'], ['/alerts', 'bell', '报警'], ['/machines', 'resources', '机器'],
  ['/api', 'devtools', '接口'], ['/jvm', 'java', 'JVM'], ['/arthas', 'arthas', 'Arthas 诊断'], ['/trace', 'orchestration', 'Trace'], ['/rules', 'plugins', '规则'],
]
const menuRoute=useMenuRoute(),menuRouter=useMenuRouter()

import OptionPicker from '../shared/components/OptionPicker.vue'



import {Field,FieldLabel,SidebarMenu,SidebarMenuButton,SidebarMenuItem} from '../shared/shadcn-ui.js'
</script>
<template><div :class="{ embedded }" class="layout"><WorkspaceSidebar v-slot="{collapsed}"><span class="logo"><UiIcon name="monitor"/></span><SidebarMenu class="platform-navigation"><SidebarMenuItem v-for="n in NAV" :aria-label="n[2]"><SidebarMenuButton class="h-10 text-sm" :is-active="([menuRoute.path]).includes(n[0])" @click="(key=>menuRouter.push(key))(n[0])"><UiIcon :name="n[1]"/><span><span>{{n[2]}}</span></span></SidebarMenuButton></SidebarMenuItem></SidebarMenu><PlatformNav @open="platformPanel=$event"/></WorkspaceSidebar><main><PageSurface class="monitor-surface">
 <div v-if="!embedded && menuRoute.path!=='/machines'" class="standalone-context"><Field><FieldLabel as="div">应用</FieldLabel><OptionPicker v-model="curSvc" :options="services" placeholder="选择服务" :style="{width:'180px',maxWidth:'100%'}"/></Field><Field><FieldLabel as="div">环境</FieldLabel><OptionPicker v-model="curEnvironment" :options="environments" all-label="全部环境（聚合）" :style="{width:'180px',maxWidth:'100%'}"/></Field></div>
 <RouterView v-slot="{Component}">
  <component :is="Component">
   <template v-if="embedded" #chooseApplication>
    <OptionPicker class="w-64 max-w-full" aria-label="选择监控应用" :model-value="curSvc" :options="workspaceApplications" placeholder="选择应用" @change="selectScope('service',$event)"/>
   </template>
   <template v-if="menuRoute.path==='/machines'" #scope>
    <Field class="w-full sm:w-48"><FieldLabel for="machine-service">应用</FieldLabel><OptionPicker id="machine-service" aria-label="应用" :model-value="curSvc" :options="embedded?workspaceApplications:services" all-label="全部应用" @change="selectScope('service',$event)"/></Field>
    <Field class="w-full sm:w-40"><FieldLabel for="machine-environment">环境</FieldLabel><OptionPicker id="machine-environment" aria-label="环境" :model-value="curEnvironment" :options="embedded?workspaceEnvironments:environments" all-label="全部环境" @change="selectScope('environment',$event)"/></Field>
   </template>
  </component>
 </RouterView>
</PageSurface></main><PlatformPanel :view="platformPanel" plugin="monitor" @switch="platformPanel=$event" @close="platformPanel=''"/></div></template>




<style scoped>main{flex:1;min-width:0;min-height:0;overflow:auto}.logo{display:flex;align-items:center;gap:.5rem;padding:.75rem;font-weight:600}.standalone-context{display:flex;flex-wrap:wrap;align-items:end;gap:1rem;margin-bottom:1rem}.standalone-context>[data-slot=field]{width:180px;flex:0 0 180px}</style>

<style>
.monitor-surface :is(.metric-grid,.machine-grid,.summary-grid){gap:.875rem;margin-bottom:1rem}
.monitor-surface :is(.metric-grid,.machine-grid) .card .t{display:flex;align-items:center;gap:.625rem;color:var(--muted-foreground);font-size:.8125rem;font-weight:500}
.monitor-surface .status-icon{width:1.75rem;height:1.75rem;border-radius:.5rem}
.monitor-surface :is(.metric-grid,.machine-grid) .card .v{font:600 1.5rem/1.4 var(--font-sans);margin-top:.5rem;letter-spacing:-.025em;font-variant-numeric:tabular-nums;overflow-wrap:anywhere}
.monitor-surface .card .s{margin-top:.25rem;overflow-wrap:anywhere}
.monitor-surface .card h4{display:flex;align-items:center;flex-wrap:wrap;gap:.625rem;font-size:.9375rem;font-weight:600;margin-bottom:.625rem}
.monitor-surface .card h4 small{font-size:.75rem;font-weight:400;color:var(--muted-foreground)}
.monitor-surface .card[role=link]{cursor:pointer}
.monitor-surface .card[role=link]:hover{background:color-mix(in srgb,var(--info-soft) 32%,var(--card))}
.monitor-surface .card[role=link]:focus-visible{outline:2px solid var(--ring);outline-offset:2px}
.monitor-surface .empty{display:grid;place-items:center;padding:1.25rem;color:var(--muted-foreground);font-size:.875rem;text-align:center}
.monitor-surface .chart-pair{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:1rem}
@media(max-width:850px){.monitor-surface .chart-pair{grid-template-columns:minmax(0,1fr)}.monitor-surface :is(.metric-grid,.machine-grid) .card .v{font-size:1.25rem}}
</style>
