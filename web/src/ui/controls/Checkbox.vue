<script setup lang="ts">
import { computed, inject } from 'vue'
import { CheckOutlined, MinusOutlined } from '../icons'
import { checkboxGroupKey } from './context'

defineOptions({ name: 'UiCheckbox' })

const props = withDefaults(defineProps<{
  checked?: boolean
  value?: any
  disabled?: boolean
  indeterminate?: boolean
  label?: string
}>(), {
  checked: false,
  disabled: false,
  indeterminate: false
})

const emit = defineEmits<{
  'update:checked': [value: boolean]
  change: [value: boolean]
}>()

const group = inject(checkboxGroupKey, null)

const isChecked = computed(() =>
  group ? group.value.value.some((v: any) => v === props.value) : !!props.checked
)

const isDisabled = computed(() => props.disabled || !!group?.disabled.value)

function toggle() {
  if (isDisabled.value) return
  if (group) {
    group.toggle(props.value)
    return
  }
  const next = !isChecked.value
  emit('update:checked', next)
  emit('change', next)
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === ' ' || e.key === 'Enter') {
    e.preventDefault()
    toggle()
  }
}
</script>

<template>
  <label
    class="ui-check"
    :class="{ 'is-checked': isChecked, 'is-disabled': isDisabled }"
    role="checkbox"
    :aria-checked="indeterminate ? 'mixed' : isChecked"
    :aria-disabled="isDisabled"
    :tabindex="isDisabled ? -1 : 0"
    @click.prevent="toggle"
    @keydown="onKeydown"
  >
    <span class="ui-check__box" :class="{ 'is-indeterminate': indeterminate }">
      <MinusOutlined v-if="indeterminate" />
      <CheckOutlined v-else />
    </span>
    <span v-if="label || $slots.default" class="ui-check__label">
      <slot>{{ label }}</slot>
    </span>
  </label>
</template>
