<script setup lang="ts">
import { computed, provide } from 'vue'
import UiRadio from './Radio.vue'
import UiRadioButton from './RadioButton.vue'
import { radioGroupKey } from './context'

defineOptions({ name: 'UiRadioGroup' })

interface RawOption { label: string; value: any; disabled?: boolean }

const props = withDefaults(defineProps<{
  value?: any
  options?: Array<string | RawOption>
  button?: boolean
  disabled?: boolean
  size?: 'md' | 'sm'
}>(), {
  button: false,
  disabled: false,
  size: 'md'
})

const emit = defineEmits<{
  'update:value': [value: any]
  change: [value: any]
}>()

const normalized = computed<RawOption[]>(() =>
  (props.options ?? []).map((o) => (typeof o === 'object' && o !== null ? o : { label: String(o), value: o }))
)

function select(v: any) {
  if (props.disabled) return
  if (v === props.value) return
  emit('update:value', v)
  emit('change', v)
}

provide(radioGroupKey, {
  value: computed(() => props.value),
  disabled: computed(() => !!props.disabled),
  button: computed(() => !!props.button),
  size: computed(() => props.size),
  select
})
</script>

<template>
  <div class="ui-radio-group" :class="{ 'ui-radio-group--button': button }" role="radiogroup">
    <template v-if="options">
      <template v-if="button">
        <UiRadioButton
          v-for="(opt, i) in normalized"
          :key="i"
          :value="opt.value"
          :size="size"
          :disabled="disabled || !!opt.disabled"
        >
          {{ opt.label }}
        </UiRadioButton>
      </template>
      <template v-else>
        <UiRadio
          v-for="(opt, i) in normalized"
          :key="i"
          :value="opt.value"
          :disabled="disabled || !!opt.disabled"
        >
          {{ opt.label }}
        </UiRadio>
      </template>
    </template>
    <slot v-else />
  </div>
</template>
