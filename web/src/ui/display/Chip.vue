<template>
  <span
    class="ui-chip"
    :class="[`ui-chip--${tone}`, { 'ui-chip--mono': mono }]"
  >
    <slot />
    <button
      v-if="closable"
      class="ui-input__clear"
      type="button"
      aria-label="关闭"
      @click.stop="emit('close')"
    >
      <CloseOutlined />
    </button>
  </span>
</template>

<script setup lang="ts">
import { CloseOutlined } from '@ant-design/icons-vue'

withDefaults(
  defineProps<{
    tone?: 'default' | 'primary' | 'ok' | 'warn' | 'danger'
    mono?: boolean
    closable?: boolean
  }>(),
  { tone: 'default', mono: false, closable: false }
)

const emit = defineEmits<{ close: [] }>()
</script>
