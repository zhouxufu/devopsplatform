<script setup>
import OptionPicker from '../shared/components/OptionPicker.vue'
import { Button, Field, FieldLabel, Input } from '../shared/shadcn-ui.js'
import { esFieldTypes } from '../deploy/deliveryValidation.js'

defineProps({ model: { type: Object, required: true }, disabled: Boolean })
const options = esFieldTypes.map(value => ({value, label:value}))
function changeType(field, type) {
  field.type = type
  if (type !== 'text') delete field.analyzer
}
</script>

<template>
  <Field class="span md:col-span-2" data-field="elasticsearch">
    <FieldLabel as="div">Mapping 字段 · {{ model.fields.length }}</FieldLabel>
    <p class="text-xs text-muted-foreground">索引缺失时创建，已有索引只补字段。嵌套字段请同时声明父路径，例如 demands 选择 nested，再添加 demands.id。</p>
    <div v-for="(field,i) in model.fields" :key="i" class="flex flex-wrap items-center gap-2">
      <Input v-model="field.path" class="min-w-32 flex-1" :aria-label="'字段路径 '+(i+1)" placeholder="字段路径" :disabled="disabled"/>
      <div class="w-36"><OptionPicker :model-value="field.type" :options="options" :disabled="disabled" :aria-label="'字段类型 '+(i+1)" @update:model-value="changeType(field,$event)"/></div>
      <Input v-if="field.type==='text'" v-model="field.analyzer" class="w-32" placeholder="分词器（可选）" :aria-label="'分词器 '+(i+1)" :disabled="disabled"/>
      <Button type="button" variant="ghost" size="sm" :disabled="disabled||model.fields.length===1" @click="model.fields.splice(i,1)">移除</Button>
    </div>
    <Button type="button" variant="outline" class="self-start" :disabled="disabled||model.fields.length>=256" @click="model.fields.push({path:'',type:'keyword'})">添加字段</Button>
  </Field>
</template>
