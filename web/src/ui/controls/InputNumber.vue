<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { MinusOutlined, PlusOutlined } from '@ant-design/icons-vue'
import UiInput from './Input.vue'

defineOptions({ name: 'UiInputNumber' })

const props = withDefaults(defineProps<{
  modelValue?: number | null
  min?: number
  max?: number
  step?: number
  precision?: number
  disabled?: boolean
  size?: 'md' | 'sm'
  controls?: boolean
  placeholder?: string
}>(), {
  step: 1,
  disabled: false,
  size: 'md',
  controls: true
})

const emit = defineEmits<{
  'update:modelValue': [value: number | null]
  change: [value: number | null]
}>()

function round(n: number): number {
  if (props.precision == null) return n
  const f = Math.pow(10, props.precision)
  return Math.round((n + Number.EPSILON) * f) / f
}

function clamp(n: number): number {
  let v = n
  if (props.min != null && v < props.min) v = props.min
  if (props.max != null && v > props.max) v = props.max
  return clampOnly(round(v))
}

function clampOnly(n: number): number {
  let v = n
  if (props.min != null && v < props.min) v = props.min
  if (props.max != null && v > props.max) v = props.max
  return v
}

function format(v: number | null | undefined): string {
  if (v == null || Number.isNaN(v)) return ''
  if (props.precision != null) return v.toFixed(props.precision)
  return String(v)
}

const text = ref(format(props.modelValue))
const focused = ref(false)

watch(() => props.modelValue, (v) => {
  if (!focused.value) text.value = format(v)
})

const numeric = computed<number | null>(() => {
  const raw = text.value.trim()
  if (raw === '') return null
  const n = Number(raw)
  return Number.isNaN(n) ? null : n
})

const minusDisabled = computed(() =>
  props.disabled || (props.min != null && numeric.value != null && numeric.value <= props.min)
)
const plusDisabled = computed(() =>
  props.disabled || (props.max != null && numeric.value != null && numeric.value >= props.max)
)

function commit(v: number | null) {
  if (v === props.modelValue) return
  emit('update:modelValue', v)
  emit('change', v)
}

function onInput(value: string) {
  text.value = value
  const raw = value.trim()
  if (raw === '') {
    commit(null)
    return
  }
  const n = Number(raw)
  if (Number.isNaN(n)) return
  commit(clamp(n))
}

function onBlur() {
  focused.value = false
  const n = numeric.value
  if (n == null) {
    text.value = ''
    commit(null)
    return
  }
  const next = clamp(n)
  text.value = format(next)
  commit(next)
}

function stepBy(dir: 1 | -1) {
  if (props.disabled) return
  const base = numeric.value == null ? (props.min ?? 0) : numeric.value
  const next = clamp(base + dir * (props.step ?? 1))
  text.value = format(next)
  commit(next)
}

const inputRef = ref<InstanceType<typeof UiInput> | null>(null)

defineExpose({
  focus: () => inputRef.value?.focus(),
  blur: () => inputRef.value?.blur()
})
</script>

<template>
  <div class="ui-number">
    <UiInput
      ref="inputRef"
      type="text"
      inputmode="decimal"
      :model-value="text"
      :placeholder="props.placeholder"
      :disabled="props.disabled"
      :size="props.size"
      @update:model-value="onInput"
      @focus="focused = true"
      @blur="onBlur"
    />
    <template v-if="props.controls">
      <button
        type="button"
        class="ui-number__btn"
        aria-label="减少"
        :disabled="minusDisabled"
        @mousedown.prevent
        @click="stepBy(-1)"
      >
        <MinusOutlined />
      </button>
      <button
        type="button"
        class="ui-number__btn"
        aria-label="增加"
        :disabled="plusDisabled"
        @mousedown.prevent
        @click="stepBy(1)"
      >
        <PlusOutlined />
      </button>
    </template>
  </div>
</template>
