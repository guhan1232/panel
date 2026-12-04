<script setup lang="ts">
import { Search } from '../icons'
import UiInput from './Input.vue'
import UiButton from './Button.vue'

defineOptions({ name: 'UiInputSearch' })

const props = withDefaults(defineProps<{
  modelValue?: string | number
  placeholder?: string
  disabled?: boolean
  size?: 'md' | 'sm'
  loading?: boolean
  enterButton?: string
  buttonType?: 'primary' | 'default'
}>(), {
  size: 'md',
  disabled: false,
  loading: false,
  enterButton: '搜索',
  buttonType: 'primary'
})

const emit = defineEmits<{
  'update:modelValue': [value: string]
  search: [value: string]
}>()

function onSearch() {
  emit('search', props.modelValue == null ? '' : String(props.modelValue))
}
</script>

<template>
  <div class="ui-input-group">
    <UiInput
      type="search"
      :model-value="props.modelValue"
      :placeholder="props.placeholder"
      :disabled="props.disabled"
      :size="props.size"
      @update:model-value="(v: string) => emit('update:modelValue', v)"
      @press-enter="onSearch"
    />
    <UiButton
      :type="props.buttonType"
      :size="props.size"
      :disabled="props.disabled"
      :loading="props.loading"
      :icon="Search"
      @click="onSearch"
    >
      <template v-if="props.enterButton">{{ props.enterButton }}</template>
    </UiButton>
  </div>
</template>
