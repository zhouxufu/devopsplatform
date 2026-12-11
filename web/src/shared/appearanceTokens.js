import {normalizeAppearance} from './palette.js'
// Coordinated light/dark surfaces, navigation and accents. All entries are trusted constants.
const statusSemantics={
 signal:{
  '--console-ok':{light:'#12a150',dark:'#3ecf7d'},'--console-ok-soft':{light:'#e7f6ee',dark:'#12301f'},
  '--console-warn':{light:'#c77700',dark:'#f0b354'},'--console-warn-soft':{light:'#fdf3e0',dark:'#33260f'},
  '--console-info':{light:'#2a62f0',dark:'#6b95ff'},'--console-info-soft':{light:'#eaf1ff',dark:'#15254a'},
 },
 'neutral-tight':{
  '--console-ok':{light:'#52525b',dark:'#a1a1aa'},'--console-ok-soft':{light:'#f0f0f1',dark:'#27272b'},
  '--console-warn':{light:'#8a6d00',dark:'#d4b95e'},'--console-warn-soft':{light:'#f6f3e6',dark:'#2c2712'},
  '--console-info':{light:'#18181b',dark:'#f4f4f5'},'--console-info-soft':{light:'#f0f0f1',dark:'#27272b'},
 },
}
const schemes={
 // 深色侧栏 + 蓝色主色：导航与内容对比最强，主要操作统一用蓝色。
 'signal-blue':{
  light:['#f4f6fb','#1a2233','#ffffff','#eef2f8','#5b687d','#e3e8f0','#2a62f0','#ffffff','#eaf1ff','#1f4fd0','#141b2d','#a9b4c8','#1f2a44','#ffffff','#232d45',['#93b4ff','#6b95ff','#2a62f0','#1f4fd0','#173a9c']],
  dark:['#0c1118','#e6ebf4','#151c28','#1e2736','#9aa8be','#263247','#5b8bff','#0b1220','#1b2740','#cfe0ff','#0e141f','#8fa0b9','#1a2438','#f2f6ff','#1d2739',['#b9cfff','#93b4ff','#6b95ff','#4a78e6','#3460c9']],
 },
 // 黑白灰：浅色侧栏，保留原有配色，只收紧层级与密度；状态用灰阶区分轻重。
 'neutral-tight':{
  light:['#f7f7f8','#18181b','#ffffff','#f2f2f3','#5f5f66','#e4e4e7','#18181b','#ffffff','#f0f0f1','#18181b','#fafafa','#52525b','#f0f0f1','#18181b','#e4e4e7',['#d4d4d8','#a1a1aa','#71717a','#52525b','#3f3f46']],
  dark:['#0c0c0e','#f4f4f5','#18181b','#222226','#a1a1aa','#2e2e33','#f4f4f5','#18181b','#27272b','#f4f4f5','#101012','#a1a1aa','#1f1f23','#fafafa','#27272b',['#e4e4e7','#a1a1aa','#71717a','#52525b','#3f3f46']],
 },
}
export function appearanceTokens(value,dark=false){
 const {design,colorway}=normalizeAppearance(value)
 const [canvas,foreground,card,muted,dim,border,primary,primaryInk,accent,accentInk,sidebar,sidebarInk,sidebarAccent,sidebarAccentInk,sidebarBorder,charts]=schemes[colorway][dark?'dark':'light']
 const tokens={
  '--console-canvas':canvas,'--background':card,'--foreground':foreground,'--card':card,'--card-foreground':foreground,
  '--popover':card,'--popover-foreground':foreground,'--muted':muted,'--muted-foreground':dim,'--secondary':muted,'--secondary-foreground':foreground,
  '--border':border,'--input':border,'--primary':primary,'--primary-foreground':primaryInk,'--accent':accent,'--accent-foreground':accentInk,'--ring':primary,
  '--sidebar':sidebar,'--sidebar-foreground':sidebarInk,'--sidebar-primary':primary,'--sidebar-primary-foreground':primaryInk,
  '--sidebar-accent':sidebarAccent,'--sidebar-accent-foreground':sidebarAccentInk,'--sidebar-border':sidebarBorder,'--sidebar-ring':primary,
  '--destructive':dark?'#ff8b86':'#dc2626','--radius':'.625rem',
 }
 // Status semantics follow the design: blue carries actions and progress, while the
 // tightened neutral design keeps every status in one gray family except real failures.
 // Short aliases keep business styles readable; business.css mirrors them for the raw CSS theme.
 const status=statusSemantics[design]
 for(const [key,tone] of Object.entries(status)){
  const value=dark?tone.dark:tone.light
  tokens[key]=value
  tokens[key.replace('--console-','--')]=value
 }
 charts.forEach((color,i)=>tokens['--chart-'+(i+1)]=color)
 return tokens
}

// Every supported design resolves to a token set; nothing falls back to the raw CSS theme.
export const appearanceTokenKeys=Object.keys(appearanceTokens({design:'neutral-tight',colorway:'neutral-tight'}))
