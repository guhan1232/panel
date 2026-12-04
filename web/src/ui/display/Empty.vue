<template>
  <div
    class="ui-empty"
    :class="[{ 'ui-empty--compact': compact }, tone ? `ui-empty--${tone}` : '']"
  >
    <div class="ui-empty__icon">
      <component :is="resolvedIcon" />
    </div>
    <div class="ui-empty__title">{{ title }}</div>
    <div v-if="$slots.description || description" class="ui-empty__desc">
      <slot name="description">{{ description }}</slot>
    </div>
    <div v-if="$slots.action" class="ui-empty__action">
      <slot name="action" />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, type Component } from 'vue'
import {
  DisconnectOutlined,
  ExclamationCircleFilled,
  InboxOutlined
} from '@ant-design/icons-vue'

type EmptyTone = 'neutral' | 'error' | 'offline'

const props = withDefaults(
  defineProps<{
    title?: string
    description?: string
    icon?: Component
    compact?: boolean
    tone?: EmptyTone
  }>(),
  { title: '暂无数据', description: '', icon: undefined, compact: false, tone: undefined }
)

const resolvedIcon = computed(() => {
  if (props.icon) return props.icon
  if (props.tone === 'error') return ExclamationCircleFilled
  if (props.tone === 'offline') return DisconnectOutlined
  return InboxOutlined
})
</script>
