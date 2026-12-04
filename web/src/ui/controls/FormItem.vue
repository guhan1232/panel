<script setup lang="ts">
import { computed, inject } from 'vue'
import { formKey } from './context'

defineOptions({ name: 'UiFormItem' })

const props = defineProps<{
  label?: string
  required?: boolean
  help?: string
  error?: string
  extra?: string
  labelWidth?: string
}>()

const form = inject(formKey, null)

const layout = computed<'vertical' | 'inline' | 'horizontal'>(() => form?.layout.value ?? 'vertical')
const width = computed(() => props.labelWidth ?? form?.labelWidth.value)
const labelStyle = computed<any>(() => {
  const s: Record<string, string> = {}
  if (width.value) s.width = width.value
  return s
})
const subStyle = computed<any>(() => (layout.value === 'horizontal' ? { gridColumn: '2' } : undefined))
</script>

<template>
  <div class="ui-field">
    <label
      v-if="label || $slots.label || layout === 'horizontal'"
      class="ui-field__label"
      :class="{ 'is-required': required }"
      :style="labelStyle"
    >
      <slot name="label">{{ label }}</slot>
    </label>
    <div class="ui-field__control">
      <slot />
    </div>
    <div v-if="help || extra" class="ui-field__help" :style="subStyle">{{ help || extra }}</div>
    <div v-if="error" class="ui-field__error" :style="subStyle">{{ error }}</div>
  </div>
</template>
