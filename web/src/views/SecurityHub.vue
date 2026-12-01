<template>
  <div class="wm-page">
    <a-tabs v-model:activeKey="tab" @change="syncTab">
      <a-tab-pane key="firewall" tab="防火墙">
        <FirewallView />
      </a-tab-pane>
      <a-tab-pane key="scan" tab="安全盘点">
        <SecurityView />
      </a-tab-pane>
    </a-tabs>
  </div>
</template>

<script setup lang="ts">
import { defineAsyncComponent, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'

// 合并页：防火墙 + 安全盘点（懒加载原视图，?tab= 支持直达）
const FirewallView = defineAsyncComponent(() => import('./Firewall.vue'))
const SecurityView = defineAsyncComponent(() => import('./Security.vue'))

const route = useRoute()
const router = useRouter()
const tab = ref(route.query.tab === 'scan' ? 'scan' : 'firewall')

function syncTab(v: unknown) {
  router.replace({ query: v === 'firewall' ? {} : { tab: String(v) } })
}

watch(() => route.query.tab, (v) => {
  tab.value = v === 'scan' ? 'scan' : 'firewall'
})
</script>
