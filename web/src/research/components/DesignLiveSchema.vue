<script setup>
import {ref} from 'vue'
import {Button} from '../../shared/shadcn-ui.js'
import {api,stamp} from '../api.js'
const props=defineProps({targets:Array,path:String,revision:Number,table:Object})
const loading=ref(false),message=ref(''),differences=ref([])
const labels={table_missing:'表不存在或不可见',column_missing:'缺少字段',column_extra:'现库多出字段',column_nullable:'可空性不同',column_default_null:'默认值是否为空不同',column_default:'默认值不同',column_type:'字段类型不同',index_missing:'缺少索引',index_extra:'现库多出索引',index_columns:'索引列或顺序不同',index_unique:'唯一性不同'}
function describe(value){const [kind,name]=value.split(':');return [labels[kind]||kind,name].filter(Boolean).join(' · ')}
async function inspect(target){
 if(loading.value)return
 loading.value=true;message.value='正在读取结构…';differences.value=[]
 try{
  const query=new URLSearchParams({item:props.table.id,compact:'true',changes:'true',schema_env:target.environment,schema_service:target.service,schema_alias:target.alias})
  const result=await api(props.path+'?'+query,{cache:'no-store'})
  if(result.revision!==props.revision)throw new Error('设计已更新，请先刷新')
  const live=result.links?.live,name=props.table.ref||props.table.title
  const diff=live?.differences?.[name],warning=live?.unverified?.[name]
  differences.value=(diff||[]).map(describe)
  message.value=[target.environment,target.alias,live?.checked_at&&stamp(live.checked_at),!diff?'未核实':diff.length?diff.length+' 项差异':'已核对项一致',warning].filter(Boolean).join(' · ')
 }catch(error){message.value=error.message}finally{loading.value=false}
}
</script>
<template>
 <section aria-label="现库结构对照" class="space-y-2 border-t pt-3 text-sm">
  <div class="font-medium">对比现库 · 字段与索引</div>
  <div class="flex flex-wrap gap-2"><Button v-for="target in targets" :key="JSON.stringify(target)" size="sm" variant="outline" class="h-auto whitespace-normal break-all text-left" :disabled="loading" @click="inspect(target)">{{target.environment}} · {{target.service}} / {{target.alias}}</Button></div>
  <div role="status" class="text-muted-foreground">{{message}}</div>
  <ul v-if="differences.length" class="max-h-44 overflow-auto"><li v-for="value in differences" :key="value" class="py-1 font-mono text-xs">{{value}}</li></ul>
 </section>
</template>
