import { installPlatformAuthGuard } from '../shared/platformAuth.js'
import {designRoute} from '../shared/designEntry.js'
import {createApp} from '../shared/app.js'
import { createRouter, createWebHashHistory } from 'vue-router'
import App from './App.vue'
import Inbox from './pages/Inbox.vue'
import WorkItems from './pages/WorkItems.vue'
import WorkDetail from './pages/WorkDetail.vue'
import Settings from './pages/Settings.vue'
import Versions from '../deploy/pages/ChangesView.vue'

import { initTheme } from '../shared/composables/theme.js'
initTheme()
installPlatformAuthGuard()
const router=createRouter({history:createWebHashHistory(),routes:[{path:'/ai-tasks',component:()=>import('./pages/AITasks.vue')},{path:'/',component:Inbox},{path:'/work',component:WorkItems},{path:'/designs',component:()=>import('./pages/DesignLibrary.vue')},{path:'/work/delivery',component:Versions,props:{scope:'delivery'}},{path:'/work/:id/design',component:()=>import('./pages/WorkDesign.vue')},{path:'/work/:id',component:WorkDetail},{path:'/versions',component:Versions,props:{scope:'versions'}},{path:'/settings',component:Settings}]})
if(window.parent===window && /^\/api\/plugins\/research\/ui\/?$/.test(location.pathname)){
 router.beforeEach(to=>{
  const hash=designRoute('#'+to.fullPath)
  if(!hash)return
  location.replace('/#/research'+hash.slice(1))
  return false
 })
}
createApp(App).use(router).mount('#app')
