<script setup lang="ts">
import { computed, provide } from 'vue'
import UiCheckbox from './Checkbox.vue'
import { checkboxGroupKey } from './context'

defineOptions({ name: 'UiCheckboxGroup' })

interface RawOption { label: string; value: any; disabled?: boolean }

const props = withDefaults(defineProps<{
  value?: any[]
  options?: Array<string | RawOption>
  disabled?: boolean
}>(), {
  value: () => [],
  disabled: false
})

const emit = defineEmits<{
  'update:value': [value: any[]]
  change: [value: any[]]
}>()

const normalized = computed<RawOption[]>(() =>
  (props.options ?? []).map((o) => (typeof o === 'object' && o !== null ? o : { label: String(o), value: o }))
)

function toggle(item: any) {
  if (props.disabled) return
  const cur = props.value ?? []
  const next = cur.some((v: any) => v === item)
    ? cur.filter((v: any) => v !== item)
    : [...cur, item]
  emit('update:value', next)
  emit('change', next)
}

provide(checkboxGroupKey, {
  value: computed(() => props.value ?? []),
  disabled: computed(() => !!props.disabled),
  toggle
})
</script>

<template>
  <div class="ui-row" role="group">
    <template v-if="options">
      <UiCheckbox
        v-for="(opt, i) in normalized"
        :key="i"
        :value="opt.value"
        :label="opt.label"
        :disabled="disabled || !!opt.disabled"
      />
    </template>
    <slot v-else />
  </div>
</template>
