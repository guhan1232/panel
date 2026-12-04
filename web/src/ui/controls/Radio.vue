<script setup lang="ts">
import { computed, inject } from 'vue'
import { radioGroupKey } from './context'

defineOptions({ name: 'UiRadio' })

const props = withDefaults(defineProps<{
  value?: any
  disabled?: boolean
}>(), {
  disabled: false
})

const emit = defineEmits<{
  change: [value: any]
}>()

const group = inject(radioGroupKey, null)

const isChecked = computed(() => (group ? group.value.value === props.value : false))
const isDisabled = computed(() => props.disabled || !!group?.disabled.value)

function select() {
  if (isDisabled.value) return
  if (group) group.select(props.value)
  emit('change', props.value)
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === ' ' || e.key === 'Enter') {
    e.preventDefault()
    select()
  }
}
</script>

<template>
  <label
    class="ui-radio"
    :class="{ 'is-checked': isChecked, 'is-disabled': isDisabled }"
    role="radio"
    :aria-checked="isChecked"
    :aria-disabled="isDisabled"
    :tabindex="isDisabled ? -1 : 0"
    @click.prevent="select"
    @keydown="onKeydown"
  >
    <span class="ui-radio__dot" />
    <span v-if="$slots.default" class="ui-radio__label"><slot /></span>
  </label>
</template>
