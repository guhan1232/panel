<template>
  <a-config-provider :theme="antTheme" :locale="zhCN">
    <router-view />
  </a-config-provider>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { theme } from 'ant-design-vue'
import zhCN from 'ant-design-vue/es/locale/zh_CN'
import { useTheme } from './stores/theme'

const store = useTheme()

const antTheme = computed(() => ({
  algorithm: store.dark ? theme.darkAlgorithm : theme.defaultAlgorithm,
  token: {
    colorPrimary: '#6fbf5a',
    colorInfo: '#3a97b5',
    colorSuccess: '#4f9440',
    colorWarning: '#d1802a',
    colorError: '#d16878',
    colorLink: '#3a97b5',
    borderRadius: 14,
    borderRadiusLG: 20,
    borderRadiusSM: 10,
    controlHeight: 36,
    fontSize: 14,
    fontFamily:
      '"M PLUS Rounded 1c", "Nunito", -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans CJK SC", sans-serif'
  }
}))
</script>
