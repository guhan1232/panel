<script setup lang="ts">
import { computed, provide } from 'vue'
import { formKey } from './context'

defineOptions({ name: 'UiForm' })

const props = withDefaults(defineProps<{
  layout?: 'vertical' | 'inline' | 'horizontal'
  labelWidth?: string
}>(), {
  layout: 'vertical'
})

provide(formKey, {
  layout: computed(() => props.layout),
  labelWidth: computed(() => props.labelWidth)
})
</script>

<template>
  <form class="ui-form" :class="'ui-form--' + layout" @submit.prevent>
    <slot />
  </form>
</template>
