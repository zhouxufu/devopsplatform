<script setup>
import {useRoute} from 'vue-router'
import {defineAsyncComponent} from 'vue'
import Documents from './App.vue'
import ReportRecords from './ReportRecords.vue'
import Testing from './TestConsole.vue'
import TestCases from './TestCases.vue'
const Handoffs=defineAsyncComponent(()=>import('./ApiHandoffs.vue'))
const route=useRoute()
</script>
<template><Handoffs v-if="route.path==='/handoffs'||route.path.startsWith('/handoffs/')"/><ReportRecords v-else-if="route.path==='/reports'"/><TestCases v-else-if="route.path==='/test-cases'"/><Testing v-else-if="['/testing','/test-execution'].includes(route.path)"/><Documents v-else/></template>
