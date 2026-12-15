import {normalizeAppearance} from './palette.js'
// Coordinated light/dark surfaces, navigation and accents. All entries are trusted constants.
const statusSemantics={
 ok:['#117a55','#e9f7ef','#7bdfb3','#19382e'],
 warn:['#97540b','#fff3df','#f0bc75','#3d2b1b'],
 info:['#5154c9','#efefff','#b3b3ff','#2c2b4f'],
 danger:['#ba3342','#ffebed','#ff9ba1','#402329'],
}
const schemes={
 // 深色侧栏 + 蓝色主色：导航与内容对比最强，主要操作统一用蓝色。
 'signal-blue':{
  light:['#f4f6fb','#1a2233','#ffffff','#eef2f8','#5b687d','#e3e8f0','#2a62f0','#ffffff','#eaf1ff','#1f4fd0','#141b2d','#a9b4c8','#1f2a44','#ffffff','#232d45',['#93b4ff','#6b95ff','#2a62f0','#1f4fd0','#173a9c']],
  dark:['#0c1118','#e6ebf4','#151c28','#1e2736','#9aa8be','#263247','#5b8bff','#0b1220','#1b2740','#cfe0ff','#0e141f','#8fa0b9','#1a2438','#f2f6ff','#1d2739',['#b9cfff','#93b4ff','#6b95ff','#4a78e6','#3460c9']],
 },
 'neutral-tight':{
  light:['#f6f7f9','#191a20','#ffffff','#f4f5f8','#626570','#e3e4e9','#191a20','#ffffff','#eaecef','#191a20','#fcfcfd','#626570','#eaecef','#191a20','#e3e4e9',['#5154c9','#117a55','#a96517','#c33b48','#5385ab']],
  dark:['#101115','#eeeef1','#191a20','#24252d','#a6a8b5','#34353c','#eeeef1','#191a20','#31323d','#eeeef1','#15161b','#a6a8b5','#31323d','#eeeef1','#34353c',['#b3b3ff','#7bdfb3','#f0bc75','#ff9ba1','#81bbf9']],
 },
}
export function appearanceTokens(value,dark=false){
 const {colorway}=normalizeAppearance(value)
 const [canvas,foreground,card,muted,dim,border,primary,primaryInk,accent,accentInk,sidebar,sidebarInk,sidebarAccent,sidebarAccentInk,sidebarBorder,charts]=schemes[colorway][dark?'dark':'light']
 const tokens={
  '--console-canvas':canvas,'--background':card,'--foreground':foreground,'--card':card,'--card-foreground':foreground,
  '--popover':card,'--popover-foreground':foreground,'--muted':muted,'--muted-foreground':dim,'--secondary':muted,'--secondary-foreground':foreground,
  '--border':border,'--input':border,'--primary':primary,'--primary-foreground':primaryInk,'--accent':accent,'--accent-foreground':accentInk,'--ring':primary,
  '--sidebar':sidebar,'--sidebar-foreground':sidebarInk,'--sidebar-primary':primary,'--sidebar-primary-foreground':primaryInk,
  '--sidebar-accent':sidebarAccent,'--sidebar-accent-foreground':sidebarAccentInk,'--sidebar-border':sidebarBorder,'--sidebar-ring':primary,
  '--radius':'.625rem',
 }
 for(const [tone,pair] of Object.entries(statusSemantics)){
  const offset=dark?2:0
  tokens['--console-'+tone]=tokens['--'+tone]=pair[offset]
  tokens['--console-'+tone+'-soft']=tokens['--'+tone+'-soft']=pair[offset+1]
 }
 tokens['--destructive']=tokens['--danger']
 charts.forEach((color,i)=>tokens['--chart-'+(i+1)]=color)
 return tokens
}

// Every supported design resolves to a token set; nothing falls back to the raw CSS theme.
export const appearanceTokenKeys=Object.keys(appearanceTokens({design:'neutral-tight',colorway:'neutral-tight'}))
