<script setup lang="ts">
defineOptions({ name: 'UiOption' })

defineProps<{
  value?: any
  label?: string
  disabled?: boolean
}>()
</script>

<template>
  <span style="display: none" aria-hidden="true" />
</template>
