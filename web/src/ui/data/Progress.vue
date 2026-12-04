<template>
  <div
    class="ui-progress"
    :class="`ui-progress--${tone}`"
    role="progressbar"
    :aria-valuenow="value"
    aria-valuemin="0"
    aria-valuemax="100"
  >
    <div class="ui-progress__track">
      <div class="ui-progress__bar" :style="{ width: `${value}%` }" />
    </div>
    <span v-if="showText" class="ui-progress__text">{{ value }}%</span>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(
  defineProps<{
    percent: number
    tone?: 'primary' | 'ok' | 'warn' | 'danger'
    showText?: boolean
  }>(),
  { tone: 'primary', showText: true }
)

const value = computed(() => {
  const n = Number(props.percent)
  if (!Number.isFinite(n)) return 0
  return Math.round(Math.min(100, Math.max(0, n)))
})
</script>
