<template>
  <div class="ui-seg" :class="{ 'ui-seg--block': block }" role="group">
    <button
      v-for="(opt, i) in normalized"
      :key="i"
      class="ui-seg__item"
      :class="{ 'is-active': opt.value === value }"
      type="button"
      :disabled="opt.disabled"
      @click="select(opt)"
    >
      <component :is="opt.icon" v-if="opt.icon" />
      <span>{{ opt.label }}</span>
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, type Component } from 'vue'

interface SegOption {
  label: string
  value: any
  icon?: Component
  disabled?: boolean
}

const props = defineProps<{
  options: Array<string | SegOption>
  block?: boolean
}>()

const emit = defineEmits<{ change: [value: any] }>()

const value = defineModel<any>('value')

const normalized = computed<SegOption[]>(() =>
  (props.options || []).map((opt) =>
    typeof opt === 'string' ? { label: opt, value: opt } : opt
  )
)

function select(opt: SegOption) {
  if (opt.disabled || opt.value === value.value) return
  value.value = opt.value
  emit('change', opt.value)
}
</script>
