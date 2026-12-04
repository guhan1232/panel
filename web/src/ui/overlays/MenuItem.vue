<script setup lang="ts">
import type { Component } from 'vue'

defineOptions({ name: 'UiMenuItem' })

const props = withDefaults(
  defineProps<{
    danger?: boolean
    disabled?: boolean
    icon?: Component
  }>(),
  {
    danger: false,
    disabled: false
  }
)

const emit = defineEmits<{
  (e: 'click', event: MouseEvent): void
}>()

function onClick(event: MouseEvent): void {
  if (props.disabled) return
  emit('click', event)
}
</script>

<template>
  <button
    type="button"
    class="ui-menu__item"
    :class="{ 'is-danger': danger }"
    :disabled="disabled"
    role="menuitem"
    @click="onClick"
  >
    <component :is="icon" v-if="icon" />
    <slot />
  </button>
</template>
