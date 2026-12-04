<template>
  <div class="ui-alert" :class="`ui-alert--${tone}`" role="status">
    <span class="ui-alert__icon">
      <component :is="resolvedIcon" />
    </span>
    <div class="ui-alert__body">
      <strong v-if="title" class="ui-alert__title">{{ title }}</strong>
      <slot />
    </div>
    <div v-if="$slots.action" class="ui-alert__action">
      <slot name="action" />
    </div>
    <button
      v-if="closable"
      class="ui-input__clear"
      type="button"
      aria-label="关闭"
      @click="emit('close')"
    >
      <CloseOutlined />
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, type Component } from 'vue'
import {
  CheckCircleFilled,
  CloseOutlined,
  ExclamationCircleFilled,
  InfoCircleFilled
} from '@ant-design/icons-vue'

type AlertTone = 'info' | 'ok' | 'warn' | 'danger' | 'neutral'

const props = withDefaults(
  defineProps<{
    tone?: AlertTone
    title?: string
    icon?: Component
    closable?: boolean
  }>(),
  { tone: 'info', title: '', icon: undefined, closable: false }
)

const emit = defineEmits<{ close: [] }>()

const DEFAULT_ICON: Record<AlertTone, Component> = {
  info: InfoCircleFilled,
  neutral: InfoCircleFilled,
  ok: CheckCircleFilled,
  warn: ExclamationCircleFilled,
  danger: ExclamationCircleFilled
}

const resolvedIcon = computed(() => props.icon ?? DEFAULT_ICON[props.tone] ?? InfoCircleFilled)
</script>
