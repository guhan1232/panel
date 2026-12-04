<script setup lang="ts">
import { computed, type Component } from 'vue'

defineOptions({ name: 'UiButton' })

const props = withDefaults(defineProps<{
  type?: 'default' | 'primary' | 'danger' | 'danger-ghost' | 'ghost' | 'text'
  size?: 'md' | 'sm'
  loading?: boolean
  disabled?: boolean
  block?: boolean
  icon?: Component
  htmlType?: 'button' | 'submit' | 'reset'
  title?: string
  ariaLabel?: string
}>(), {
  type: 'default',
  size: 'md',
  loading: false,
  disabled: false,
  block: false,
  htmlType: 'button'
})

const emit = defineEmits<{ click: [event: MouseEvent] }>()

const isDisabled = computed(() => props.disabled || props.loading)

function onClick(event: MouseEvent) {
  if (isDisabled.value) return
  emit('click', event)
}
</script>

<template>
  <button
    class="ui-btn"
    :class="[
      'ui-btn--' + type,
      {
        'ui-btn--sm': size === 'sm',
        'ui-btn--block': block,
        'ui-btn--icon': icon && !$slots.default,
        'is-loading': loading,
        'is-disabled': disabled
      }
    ]"
    :type="htmlType"
    :disabled="isDisabled"
    :title="title"
    :aria-label="ariaLabel"
    @click="onClick"
  >
    <span v-if="loading" class="ui-btn__spin" />
    <slot v-else name="icon">
      <component :is="icon" v-if="icon" />
    </slot>
    <slot />
  </button>
</template>
