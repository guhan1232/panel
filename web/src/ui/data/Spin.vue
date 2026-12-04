<template>
  <span
    class="ui-spin"
    :class="{ 'ui-spin--lg': size === 'lg' }"
    role="status"
    aria-label="加载中"
  />
</template>

<script setup lang="ts">
withDefaults(defineProps<{ size?: 'sm' | 'lg' }>(), { size: 'sm' })
</script>
