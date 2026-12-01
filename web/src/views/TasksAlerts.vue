<template>
  <div class="wm-page">
    <a-tabs v-model:activeKey="tab" @change="syncTab">
      <a-tab-pane key="cron" tab="计划任务">
        <CronView />
      </a-tab-pane>
      <a-tab-pane key="alerts" tab="告警策略">
        <AlertsView />
      </a-tab-pane>
    </a-tabs>
  </div>
</template>

<script setup lang="ts">
import { defineAsyncComponent, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'

// 合并页：计划任务 + 告警策略（懒加载原视图，?tab= 支持直达）
const CronView = defineAsyncComponent(() => import('./Cron.vue'))
const AlertsView = defineAsyncComponent(() => import('./Alerts.vue'))

const route = useRoute()
const router = useRouter()
const tab = ref(route.query.tab === 'alerts' ? 'alerts' : 'cron')

function syncTab(v: unknown) {
  router.replace({ query: v === 'cron' ? {} : { tab: String(v) } })
}

watch(() => route.query.tab, (v) => {
  tab.value = v === 'alerts' ? 'alerts' : 'cron'
})
</script>
