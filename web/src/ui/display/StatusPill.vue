<template>
  <span
    class="ui-pill"
    :class="[
      `ui-pill--${resolvedTone}`,
      { 'ui-pill--pulse': pulse, 'ui-pill--mono': mono }
    ]"
  >
    <i v-if="dot" class="ui-pill__dot" aria-hidden="true" />
    {{ label }}<slot />
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'

type Tone = 'ok' | 'warn' | 'danger' | 'info' | 'neutral'

const props = withDefaults(
  defineProps<{
    label: string
    tone?: '' | Tone
    dot?: boolean
    pulse?: boolean
    mono?: boolean
  }>(),
  { tone: '', dot: true, pulse: false, mono: false }
)

// Status vocabulary used across the panel. Unknown values fall back to a
// neutral pill rather than guessing a semantic color.
const MAP: Record<string, Tone> = {
  online: 'ok', 在线: 'ok', active: 'ok', 正常: 'ok', enabled: 'ok',
  已启用: 'ok', 已连接: 'ok', 已安装: 'ok', 就绪: 'ok', https: 'ok',
  success: 'ok', 成功: 'ok',
  运行中: 'info', running: 'info', 进行中: 'info', 已重载: 'info',
  info: 'info', primary: 'info', operator: 'info',
  offline: 'neutral', 离线: 'neutral', 未连接: 'neutral', 未安装: 'neutral',
  已停止: 'neutral', stopped: 'neutral', skipped: 'neutral', 跳过: 'neutral',
  viewer: 'neutral',
  failed: 'danger', 失败: 'danger', 已禁用: 'danger', 错误: 'danger',
  admin: 'danger',
  timeout: 'warn', 超时: 'warn', warning: 'warn', 告警: 'warn',
  即将到期: 'warn', 待处理: 'warn'
}

const resolvedTone = computed<Tone>(() => {
  if (props.tone) return props.tone
  const raw = String(props.label ?? '').trim()
  return MAP[raw.toLowerCase()] ?? MAP[raw] ?? 'neutral'
})
</script>
