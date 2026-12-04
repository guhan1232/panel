<script setup lang="ts">
import { ref } from 'vue'
import { EyeInvisibleOutlined, EyeOutlined } from '@ant-design/icons-vue'
import UiInput from './Input.vue'

defineOptions({ name: 'UiInputPassword' })

const props = withDefaults(defineProps<{
  modelValue?: string | number
  placeholder?: string
  disabled?: boolean
  size?: 'md' | 'sm'
  visibilityToggle?: boolean
  autocomplete?: string
  error?: boolean
  name?: string
}>(), {
  size: 'md',
  disabled: false,
  visibilityToggle: true,
  error: false
})

const emit = defineEmits<{
  'update:modelValue': [value: string]
  pressEnter: []
  focus: [event: FocusEvent]
  blur: [event: FocusEvent]
  change: [value: string]
}>()

const visible = ref(false)

function toggle() {
  visible.value = !visible.value
}
</script>

<template>
  <UiInput
    :model-value="props.modelValue"
    :type="visible ? 'text' : 'password'"
    :placeholder="props.placeholder"
    :disabled="props.disabled"
    :size="props.size"
    :error="props.error"
    :name="props.name"
    :autocomplete="props.autocomplete"
    @update:model-value="(v: string) => emit('update:modelValue', v)"
    @press-enter="emit('pressEnter')"
    @focus="(e: FocusEvent) => emit('focus', e)"
    @blur="(e: FocusEvent) => emit('blur', e)"
    @change="(v: string) => emit('change', v)"
  >
    <template v-if="props.visibilityToggle" #suffix>
      <button
        type="button"
        class="ui-input__toggle"
        aria-label="切换可见"
        tabindex="-1"
        @mousedown.prevent
        @click="toggle"
      >
        <EyeInvisibleOutlined v-if="visible" />
        <EyeOutlined v-else />
      </button>
    </template>
  </UiInput>
</template>
