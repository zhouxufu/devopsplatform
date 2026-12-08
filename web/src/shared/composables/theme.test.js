// Initialize Vue's non-DOM runtime before installing the preference-only browser stub.
import 'vue'
import test from 'node:test'
import assert from 'node:assert/strict'
let instance=0
async function harness({stored={},embedded=false,denied=false}={}){
 const values=new Map(Object.entries(stored)),events=new Map(),systemEvents=new Map(),messages=[],styles={}
 const storage={getItem:key=>{if(denied)throw Error('blocked');return values.get(key)||null},setItem:(key,value)=>{if(denied)throw Error('blocked');values.set(key,value)}}
 const root={dataset:{},style:{setProperty(k,v){styles[k]=v},removeProperty(k){delete styles[k]}},classList:{toggle(name,value){this[name]=value}}},body={dataset:{},style:{setProperty(){}}}
 const system={matches:false,addEventListener:(type,fn)=>systemEvents.set(type,fn)},win={matchMedia:()=>system,addEventListener:(type,fn)=>events.set(type,fn)}
 win.parent=embedded?{}:win
 Object.assign(globalThis,{window:win,document:{documentElement:root,body,querySelectorAll:()=>[{contentWindow:{postMessage:(...args)=>messages.push(args)}}]},location:{origin:'http://fixture.invalid'},localStorage:storage})
 const theme=await import(`./theme.js?test=${++instance}`);theme.initTheme()
 return {theme,root,body,styles,storage,values,events,system,systemEvents,win,messages}
}
test('first-time visitors start on the tightened neutral design',async()=>{
 const {theme,root}=await harness()
 assert.equal(theme.themeDesign.value,'neutral-tight');assert.equal(theme.themeColorway.value,'neutral-tight')
 assert.equal(root.dataset.consoleDesign,'neutral-tight');assert.equal(theme.themeDark.value,false)
})
test('legacy palettes and retired designs resolve to a supported design without changing mode or type',async()=>{
 for(const [legacy,design,colorway] of [['neutral','neutral-tight','neutral-tight'],['blue','signal','signal-blue'],['violet','neutral-tight','neutral-tight']]){
  const {theme,root}=await harness({stored:{'lp-theme-palette':legacy,'lp-theme':'dark','lp-theme-typography':'large'}})
  assert.equal(theme.themeDesign.value,design);assert.equal(theme.themeColorway.value,colorway)
  assert.equal(root.dataset.consoleTypography,'large');assert.equal(theme.themeDark.value,true)
 }
 const retired=await harness({stored:{'lp-theme-appearance':'{"design":"soft","colorway":"sand"}'}})
 assert.equal(retired.theme.themeDesign.value,'neutral-tight');assert.equal(retired.theme.themeColorway.value,'neutral-tight')
})
test('switching designs keeps density, type and mode independent',async()=>{
 const {theme,root,values,styles,messages}=await harness()
 theme.setTheme({design:'signal',density:'compact',typography:'large',mode:'dark'})
 assert.equal(root.dataset.consoleDesign,'signal');assert.equal(root.dataset.consoleColorway,'signal-blue')
 assert.equal(root.dataset.consoleDensity,'compact');assert.equal(root.dataset.consoleTypography,'large');assert.equal(theme.themeDark.value,true)
 assert.equal(styles['--primary'],'#5b8bff')
 theme.setTheme({mode:'light'})
 assert.equal(styles['--primary'],'#2a62f0');assert.equal(styles['--sidebar'],'#141b2d')
 theme.setTheme({design:'neutral-tight'})
 assert.equal(root.dataset.consoleDesign,'neutral-tight');assert.equal(styles['--sidebar'],'#fafafa')
 theme.setTheme({typography:'small'});theme.setTheme({density:'standard'})
 assert.deepEqual(JSON.parse(values.get('lp-theme-appearance')),{design:'neutral-tight',colorway:'neutral-tight'})
 assert.deepEqual(messages.at(-1),[{type:'theme.sync',dark:false,mode:'light',typography:'small',appearance:{design:'neutral-tight',colorway:'neutral-tight'},density:'standard'},'http://fixture.invalid'])
 theme.setTheme({colorway:'signal-blue'});assert.equal(theme.themeColorway.value,'neutral-tight')
 const reload=await harness({stored:Object.fromEntries(values)});assert.equal(reload.theme.themeDesign.value,'neutral-tight')
})
test('light and dark switching works on both designs and persists',async()=>{
 for(const design of ['neutral-tight','signal']){
  const {theme,root,values,styles}=await harness()
  theme.setTheme({design})
  const lightPrimary=styles['--primary']
  theme.toggleTheme()
  assert.equal(theme.themeDark.value,true);assert.equal(root.classList.dark,true);assert.equal(root.style.colorScheme,'dark')
  assert.notEqual(styles['--primary'],lightPrimary)
  theme.toggleTheme()
  assert.equal(theme.themeDark.value,false);assert.equal(styles['--primary'],lightPrimary)
  const reload=await harness({stored:Object.fromEntries(values)})
  assert.equal(reload.theme.themeDesign.value,design);assert.equal(reload.theme.themeDark.value,false)
 }
})
test('new appearance preferences take precedence over legacy and malformed storage falls back safely',async()=>{
 const {theme}=await harness({stored:{'lp-theme-appearance':'{"design":"signal","colorway":"signal-blue"}','lp-theme-palette':'violet'}})
 assert.equal(theme.themeDesign.value,'signal');assert.equal(theme.themeColorway.value,'signal-blue')
 const malformed=await harness({stored:{'lp-theme-appearance':'{bad json','lp-theme-palette':'violet'}})
 assert.equal(malformed.theme.themeDesign.value,'neutral-tight')
})
test('embedded synchronization trusts only the same-origin parent and older payloads retain design',async()=>{
 const {theme,root,events,win}=await harness({embedded:true})
 const send=(source,origin,data)=>events.get('message')({source,origin,data})
 const payload={type:'theme.sync',mode:'dark',appearance:{design:'signal',colorway:'signal-blue'},typography:'small',density:'compact'}
 send({},'http://fixture.invalid',payload);send(win.parent,'https://untrusted.invalid',payload)
 assert.equal(root.dataset.consoleDesign,'neutral-tight');assert.equal(theme.themeDark.value,false)
 send(win.parent,'http://fixture.invalid',payload)
 assert.equal(root.dataset.consoleColorway,'signal-blue');assert.equal(root.dataset.consoleDensity,'compact');assert.equal(theme.themeDark.value,true)
 send(win.parent,'http://fixture.invalid',{type:'theme.sync',dark:false,palette:'violet'})
 assert.equal(root.dataset.consoleColorway,'signal-blue');assert.equal(theme.themeDark.value,false)
 send(win.parent,'http://fixture.invalid',{type:'theme.sync',appearance:{design:'signal',colorway:'../../other.css'}})
 assert.equal(root.dataset.consoleColorway,'signal-blue')
})
test('cross-tab changes are atomic for design and system mode keeps the design',async()=>{
 const {theme,storage,events,system,systemEvents,root}=await harness()
 storage.setItem('lp-theme-appearance','{"design":"signal","colorway":"signal-blue"}')
 events.get('storage')({key:'lp-theme-appearance',storageArea:storage});assert.equal(root.dataset.consoleColorway,'signal-blue')
 theme.setTheme({mode:'system'});system.matches=true;systemEvents.get('change')()
 assert.equal(theme.themeDark.value,true);assert.equal(root.dataset.consoleColorway,'signal-blue')
 storage.setItem('lp-theme-appearance','{"design":"neutral-tight","colorway":"neutral-tight"}')
 events.get('storage')({key:'lp-theme-appearance',storageArea:{}});assert.equal(root.dataset.consoleColorway,'signal-blue')
 events.get('storage')({key:null,storageArea:storage});assert.equal(root.dataset.consoleColorway,'neutral-tight')
})
test('blocked preference storage allows in-memory selection and toggling keeps the design',async()=>{
 const {theme,root}=await harness({denied:true})
 assert.doesNotThrow(()=>theme.setTheme({design:'signal',mode:'dark',density:'compact'}))
 theme.toggleTheme();assert.equal(root.dataset.consoleDesign,'signal');assert.equal(root.dataset.consoleDensity,'compact');assert.equal(theme.themeDark.value,false)
})
