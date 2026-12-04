<template>
  <div
    class="ui-stat"
    :class="[tone ? `ui-stat--${tone}` : '', { 'ui-stat--dense': dense }]"
  >
    <div class="ui-stat__top">
      <span class="ui-stat__label">{{ label }}</span>
      <span v-if="$slots.icon || icon" class="ui-stat__icon">
        <slot name="icon"><component :is="icon" v-if="icon" /></slot>
      </span>
    </div>

    <template v-if="loading">
      <div class="ui-stat__skeleton" style="width: 62%; height: 26px" />
      <div class="ui-stat__skeleton" style="width: 86%; height: 12px" />
    </template>

    <template v-else>
      <div class="ui-stat__value" :class="{ 'ui-stat__value--text': text }">
        <slot name="value">
          {{ value }}<span v-if="unit" class="ui-stat__unit">{{ unit }}</span>
        </slot>
      </div>
      <div v-if="sub || $slots.sub" class="ui-stat__sub">
        <slot name="sub">{{ sub }}</slot>
      </div>
      <div
        v-if="progress != null"
        class="ui-stat__bar"
        role="progressbar"
        :aria-valuenow="pct"
        aria-valuemin="0"
        aria-valuemax="100"
      >
        <i :style="{ width: `${pct}%` }" />
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, type Component } from 'vue'

const props = withDefaults(
  defineProps<{
    label: string
    value?: string | number
    unit?: string
    sub?: string
    tone?: 'primary' | 'ok' | 'warn' | 'danger' | 'neutral'
    progress?: number | null
    text?: boolean
    loading?: boolean
    icon?: Component
    dense?: boolean
  }>(),
  {
    value: '',
    unit: '',
    sub: '',
    tone: undefined,
    progress: null,
    text: false,
    loading: false,
    icon: undefined,
    dense: false
  }
)

const pct = computed(() => {
  const n = Number(props.progress)
  if (!Number.isFinite(n)) return 0
  return Math.round(Math.min(100, Math.max(0, n)))
})
</script>
