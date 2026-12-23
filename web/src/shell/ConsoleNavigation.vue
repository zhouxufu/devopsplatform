<script setup>
import {computed,ref,watch} from 'vue'
import {Sidebar,SidebarHeader,SidebarContent,SidebarFooter,SidebarGroup,SidebarGroupLabel,SidebarMenu,SidebarMenuItem,SidebarMenuButton,SidebarMenuSub,SidebarMenuSubItem,SidebarMenuSubButton,useSidebar} from '@/components/ui/sidebar'
import {Collapsible,CollapsibleContent,CollapsibleTrigger} from '@/components/ui/collapsible'
import {ChevronRightIcon,BoxIcon} from '@lucide/vue'
import {Badge,Button,DropdownMenu,DropdownMenuContent,DropdownMenuItem,DropdownMenuLabel,DropdownMenuTrigger} from '../shared/shadcn-ui.js'
import {followDesignSidebar} from '../shared/designSidebar.js'
import ConsoleIcon from './ConsoleIcon.vue'
import {createReusableTemplate} from '@vueuse/core'
import {managementMenu,selectedNavigation,navigationLeaves,navigationOpenKeys,sidebarSections,sidebarRows} from './navigation.js'

const props=defineProps({counts:{type:Object,default:()=>({})},plugins:{type:Array,default:()=>[]},workspace:Object,home:Boolean,admin:Boolean})
const emit=defineEmits(['open','home','platform'])
const {setOpenMobile,state,isMobile,temporaryOpen}=useSidebar()
followDesignSidebar(temporaryOpen,()=>props.home?'':props.workspace?.plugin?.name,()=>props.workspace?.hash)
const sections=computed(()=>sidebarSections(props.plugins))
const selected=computed(()=>props.home?'home':selectedNavigation(props.workspace?.plugin?.name,props.workspace?.hash))
const compact=computed(()=>state.value==='collapsed'&&!isMobile.value)
const [DefineMenuEntry,MenuEntry]=createReusableTemplate()
const [DefineLeaf,MenuLeaf]=createReusableTemplate()
const management=computed(()=>managementMenu(props.plugins,props.admin))
const expanded=ref('')
const folded=ref(new Set())
const openKeys=computed(()=>navigationOpenKeys(selected.value,[...sections.value.flatMap(section=>section.items),management.value]))
const activeGroup=entry=>entry.items&&navigationLeaves(entry.items).some(item=>item.id===selected.value)
const currentHeading=item=>item.landing.id===selected.value&&item.items[0].id!==selected.value
watch([selected,()=>openKeys.value[0],()=>openKeys.value[1]],()=>{
 const [parent,subgroup]=openKeys.value
 expanded.value=parent||''
 if(subgroup)folded.value.delete(subgroup)
},{immediate:true})
function select(entry){
 setOpenMobile(false)
 if(entry.id==='home')emit('home')
 else if(entry.plugin)emit('open',entry)
 else emit('platform',entry.id)
}
function revealMenu({currentTarget:button}){
 // The bottom groups can open entirely below the sidebar viewport.
 requestAnimationFrame(()=>{
  if(!button.isConnected||button.getAttribute('aria-expanded')!=='true')return
  const panel=button.closest('[data-sidebar="content"]')
  const group=button.closest('li')
  if(!panel||!group)return
  const bounds=group.getBoundingClientRect(),viewport=panel.getBoundingClientRect()
  const distance=Math.min(bounds.bottom-viewport.bottom,bounds.top-viewport.top)
  if(distance>0)panel.scrollTop+=distance
 })
}
</script>
<template>
 <DefineLeaf v-slot="{child}">
  <SidebarMenuSubItem>
   <SidebarMenuSubButton as="button" class="w-full" :is-active="selected===child.id" :aria-current="selected===child.id?'page':undefined" @click="select(child)">{{child.label}}</SidebarMenuSubButton>
  </SidebarMenuSubItem>
 </DefineLeaf>
 <DefineMenuEntry v-slot="{entry}">
      <SidebarMenuButton v-if="!entry.items" :is-active="selected===entry.id" :tooltip="entry.label" :aria-label="entry.label" @click="select(entry)">
       <ConsoleIcon :name="entry.icon"/><span>{{entry.label}}</span>
       <Badge v-if="!compact&&counts[entry.id]>0" variant="secondary" :data-tone="entry.id==='ai-tasks'?'info':'mute'" class="ml-auto tabular-nums">{{counts[entry.id]}}</Badge>
      </SidebarMenuButton>
      <DropdownMenu v-else-if="compact">
       <DropdownMenuTrigger as-child><SidebarMenuButton :is-active="activeGroup(entry)" :tooltip="entry.label" :aria-label="entry.label"><ConsoleIcon :name="entry.icon"/></SidebarMenuButton></DropdownMenuTrigger>
       <DropdownMenuContent side="right" :align="entry.id==='management'?'end':'start'" class="min-w-48">
        <DropdownMenuLabel>{{entry.label}}</DropdownMenuLabel>
        <DropdownMenuItem v-for="child in navigationLeaves(entry.items)" :key="child.id" :class="{'bg-accent font-medium':selected===child.id}" @select="select(child)">{{child.label}}</DropdownMenuItem>
       </DropdownMenuContent>
      </DropdownMenu>
      <Collapsible v-else :open="expanded===entry.id" class="group/collapsible" @update:open="expanded=$event?entry.id:''">
       <CollapsibleTrigger as-child><SidebarMenuButton :aria-label="entry.label" :is-active="activeGroup(entry)&&expanded!==entry.id" @click="revealMenu">
        <ConsoleIcon :name="entry.icon"/><span>{{entry.label}}</span><ChevronRightIcon class="ml-auto transition-transform group-data-[state=open]/collapsible:rotate-90"/>
       </SidebarMenuButton></CollapsibleTrigger>
       <CollapsibleContent><SidebarMenuSub>
        <template v-for="item in sidebarRows(entry.items)" :key="item.id">
         <Collapsible v-if="item.items" as="li" :open="!folded.has(item.id)" @update:open="$event?folded.delete(item.id):folded.add(item.id)">
          <div class="flex items-center gap-0.5">
           <SidebarMenuSubButton as="button" type="button" class="flex-1 cursor-pointer font-medium" :title="item.landing.label" :is-active="currentHeading(item)||(folded.has(item.id)&&activeGroup(item))" :aria-current="currentHeading(item)?'page':undefined" @click="select(item.landing)">
            {{item.label}}
           </SidebarMenuSubButton>
           <CollapsibleTrigger as-child @click="revealMenu">
            <Button variant="ghost" size="icon" type="button" class="group/subgroup cursor-pointer text-sidebar-foreground hover:text-sidebar-accent-foreground hover:bg-sidebar-accent aria-expanded:text-sidebar-foreground aria-expanded:bg-transparent aria-expanded:hover:bg-sidebar-accent" :aria-label="(folded.has(item.id)?'展开':'收起')+item.label+'子菜单'">
             <ChevronRightIcon aria-hidden="true" class="size-3.5 motion-safe:transition-transform group-data-[state=open]/subgroup:rotate-90"/>
            </Button>
           </CollapsibleTrigger>
          </div>
          <CollapsibleContent as="ul" class="mt-1 flex flex-col gap-1 pl-3">
           <MenuLeaf v-for="child in item.items" :key="child.id" :child="child"/>
          </CollapsibleContent>
         </Collapsible>
         <MenuLeaf v-else :child="item"/>
        </template>
       </SidebarMenuSub></CollapsibleContent>
      </Collapsible>
 </DefineMenuEntry>
 <Sidebar collapsible="icon" aria-label="主导航" class="console-navigation">
  <SidebarHeader><SidebarMenu><SidebarMenuItem>
   <SidebarMenuButton size="lg" tooltip="个人工作台" aria-label="返回个人工作台" @click="select({id:'home'})">
    <div class="grid size-8 shrink-0 place-items-center rounded-lg bg-primary text-primary-foreground"><BoxIcon/></div>
    <span class="truncate group-data-[collapsible=icon]:hidden">DevOps 控制台</span>
   </SidebarMenuButton>
  </SidebarMenuItem></SidebarMenu></SidebarHeader>
  <SidebarContent class="group-data-[collapsible=icon]:overflow-y-auto!">
   <SidebarGroup v-for="section in sections" :key="section.id" class="py-0">
    <SidebarGroupLabel v-if="!compact">{{section.label}}</SidebarGroupLabel>
    <SidebarMenu>
     <SidebarMenuItem v-for="entry in section.items" :key="entry.id">
      <MenuEntry :entry="entry"/>
     </SidebarMenuItem>
    </SidebarMenu>
   </SidebarGroup>
  </SidebarContent>
  <SidebarFooter class="max-h-[60dvh] shrink-0 overflow-y-auto"><SidebarMenu>
   <SidebarMenuItem v-if="plugins.some(plugin=>plugin.name==='devtools')">
    <SidebarMenuButton :is-active="selected==='mcp'" tooltip="MCP 与集成" aria-label="MCP 与集成" @click="select({id:'mcp'})"><ConsoleIcon name="devtools"/><span>MCP 与集成</span></SidebarMenuButton>
   </SidebarMenuItem>
   <SidebarMenuItem><MenuEntry :entry="management"/></SidebarMenuItem>
  </SidebarMenu></SidebarFooter>
 </Sidebar>
</template>
