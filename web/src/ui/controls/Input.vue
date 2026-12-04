<script setup lang="ts">
import { computed, nextTick, onMounted, ref, useAttrs, watch } from 'vue'
import { Close } from '../icons'

defineOptions({ name: 'UiInput', inheritAttrs: false })

const props = withDefaults(defineProps<{
  modelValue?: string | number
  type?: 'text' | 'password' | 'search' | 'email' | 'url' | 'number'
  placeholder?: string
  disabled?: boolean
  size?: 'md' | 'sm'
  clearable?: boolean
  maxlength?: number
  autofocus?: boolean
  error?: boolean
  name?: string
  autocomplete?: string
}>(), {
  type: 'text',
  size: 'md',
  clearable: false,
  disabled: false,
  error: false,
  autofocus: false
})

const emit = defineEmits<{
  'update:modelValue': [value: string]
  pressEnter: []
  focus: [event: FocusEvent]
  blur: [event: FocusEvent]
  change: [value: string]
}>()

// class / style 落到外层容器，其余属性（id、inputmode、事件…）落到内部 input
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

const inputRef = ref<HTMLInputElement | null>(null)
const focused = ref(false)
const inner = ref(props.modelValue == null ? '' : String(props.modelValue))

watch(() => props.modelValue, (v) => {
  const next = v == null ? '' : String(v)
  if (next !== inner.value) inner.value = next
})

const hasValue = computed(() => inner.value !== '')

function onInput(e: Event) {
  const value = (e.target as HTMLInputElement).value
  inner.value = value
  emit('update:modelValue', value)
}

function onChange(e: Event) {
  emit('change', (e.target as HTMLInputElement).value)
}

function onFocus(e: FocusEvent) {
  focused.value = true
  emit('focus', e)
}

function onBlur(e: FocusEvent) {
  focused.value = false
  emit('blur', e)
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Enter') emit('pressEnter')
}

function onClear() {
  inner.value = ''
  emit('update:modelValue', '')
  inputRef.value?.focus()
}

onMounted(() => {
  if (props.autofocus) nextTick(() => inputRef.value?.focus())
})

defineExpose({
  focus: () => inputRef.value?.focus(),
  blur: () => inputRef.value?.blur(),
  el: inputRef
})
</script>

<template>
  <div
    class="ui-input-wrap"
    :class="[
      rootClass,
      {
        'is-focus': focused,
        'is-disabled': disabled,
        'is-error': error,
        'ui-input-wrap--sm': size === 'sm'
      }
    ]"
    v-bind="rootStyleBind"
  >
    <span v-if="$slots.prefix" class="ui-input__affix">
      <slot name="prefix" />
    </span>
    <input
      ref="inputRef"
      class="ui-input"
      v-bind="inputAttrs"
      :type="type"
      :value="inner"
      :placeholder="placeholder"
      :disabled="disabled"
      :maxlength="maxlength"
      :name="name"
      :autocomplete="autocomplete"
      :autofocus="autofocus"
      @input="onInput"
      @change="onChange"
      @keydown="onKeydown"
      @focus="onFocus"
      @blur="onBlur"
    />
    <span v-if="$slots.suffix" class="ui-input__affix">
      <slot name="suffix" />
    </span>
    <button
      v-if="clearable && hasValue"
      type="button"
      class="ui-input__clear"
      aria-label="清除"
      tabindex="-1"
      @mousedown.prevent
      @click="onClear"
    >
      <Close />
    </button>
  </div>
</template>
