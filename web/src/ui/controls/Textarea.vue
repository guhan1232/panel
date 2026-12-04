<script setup lang="ts">
import { computed, nextTick, onMounted, ref, useAttrs, watch } from 'vue'

defineOptions({ name: 'UiTextarea', inheritAttrs: false })

const props = withDefaults(defineProps<{
  modelValue?: string | number
  rows?: number
  placeholder?: string
  disabled?: boolean
  error?: boolean
  maxlength?: number
  autofocus?: boolean
  name?: string
}>(), {
  rows: 3,
  disabled: false,
  error: false,
  autofocus: false
})

const emit = defineEmits<{
  'update:modelValue': [value: string]
  focus: [event: FocusEvent]
  blur: [event: FocusEvent]
  change: [value: string]
}>()

const attrs = useAttrs()
const rootClass = computed<any>(() => attrs.class)
const rootStyleBind = computed<Record<string, unknown>>(() =>
  attrs.style ? { style: attrs.style } : {}
)
const inputAttrs = computed(() => {
  const rest: Record<string, unknown> = {}
  for (const key of Object.keys(attrs)) {
    if (key === 'class' || key === 'style') continue
    rest[key] = attrs[key]
  }
  return rest
})

const elRef = ref<HTMLTextAreaElement | null>(null)
const focused = ref(false)
const inner = ref(props.modelValue == null ? '' : String(props.modelValue))

watch(() => props.modelValue, (v) => {
  const next = v == null ? '' : String(v)
  if (next !== inner.value) inner.value = next
})

function onInput(e: Event) {
  const value = (e.target as HTMLTextAreaElement).value
  inner.value = value
  emit('update:modelValue', value)
}

function onChange(e: Event) {
  emit('change', (e.target as HTMLTextAreaElement).value)
}

function onFocus(e: FocusEvent) {
  focused.value = true
  emit('focus', e)
}

function onBlur(e: FocusEvent) {
  focused.value = false
  emit('blur', e)
}

onMounted(() => {
  if (props.autofocus) nextTick(() => elRef.value?.focus())
})

defineExpose({
  focus: () => elRef.value?.focus(),
  blur: () => elRef.value?.blur(),
  el: elRef
})
</script>

<template>
  <div
    class="ui-input-wrap ui-input-wrap--textarea"
    :class="[rootClass, { 'is-focus': focused, 'is-disabled': disabled, 'is-error': error }]"
    v-bind="rootStyleBind"
  >
    <textarea
      ref="elRef"
      class="ui-input ui-textarea"
      v-bind="inputAttrs"
      :rows="rows"
      :value="inner"
      :placeholder="placeholder"
      :disabled="disabled"
      :maxlength="maxlength"
      :name="name"
      :autofocus="autofocus"
      @input="onInput"
      @change="onChange"
      @focus="onFocus"
      @blur="onBlur"
    />
  </div>
</template>
