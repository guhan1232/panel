<script setup lang="ts">
defineOptions({ name: 'UiSwitch' })

const props = withDefaults(defineProps<{
  checked?: boolean
  disabled?: boolean
  size?: 'md' | 'sm'
  ariaLabel?: string
}>(), {
  checked: false,
  disabled: false,
  size: 'md'
})

const emit = defineEmits<{
  'update:checked': [value: boolean]
  change: [value: boolean]
}>()

function toggle() {
  if (props.disabled) return
  const next = !props.checked
  emit('update:checked', next)
  emit('change', next)
}
</script>

<template>
  <button
    type="button"
    class="ui-switch"
    :class="{ 'is-on': checked, 'is-disabled': disabled, 'ui-switch--sm': size === 'sm' }"
    role="switch"
    :aria-checked="!!checked"
    :aria-label="ariaLabel"
    :disabled="disabled"
    @click="toggle"
  />
</template>
