<script setup lang="ts">
import { computed, inject } from 'vue'
import { radioGroupKey } from './context'

defineOptions({ name: 'UiRadioButton' })

const props = withDefaults(defineProps<{
  value?: any
  disabled?: boolean
  size?: 'md' | 'sm'
}>(), {
  disabled: false
})

const emit = defineEmits<{
  change: [value: any]
}>()

const group = inject(radioGroupKey, null)

const isChecked = computed(() => (group ? group.value.value === props.value : false))
const isDisabled = computed(() => props.disabled || !!group?.disabled.value)
const size = computed<'md' | 'sm'>(() => props.size ?? group?.size.value ?? 'md')

function select() {
  if (isDisabled.value) return
  if (group) group.select(props.value)
  emit('change', props.value)
}
</script>

<template>
  <button
    type="button"
    class="ui-radio-btn"
    :class="{ 'is-checked': isChecked, 'is-disabled': isDisabled }"
    :style="size === 'sm' ? 'height: var(--ui-control-h-sm); font-size: var(--ui-fs-12); padding: 0 9px;' : undefined"
    role="radio"
    :aria-checked="isChecked"
    :disabled="isDisabled"
    @click="select"
  >
    <slot />
  </button>
</template>
