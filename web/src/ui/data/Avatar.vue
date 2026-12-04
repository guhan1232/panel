<template>
  <span class="ui-avatar" :class="{ 'ui-avatar--lg': size === 'lg' }">
    <img v-if="src" :src="src" :alt="text || 'avatar'" style="width: 100%; height: 100%; object-fit: cover; border-radius: inherit" />
    <template v-else>{{ initial }}</template>
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(
  defineProps<{
    text?: string
    src?: string
    size?: 'md' | 'lg'
  }>(),
  { text: '', src: '', size: 'md' }
)

const initial = computed(() => {
  const chars = Array.from(String(props.text || '').trim())
  return chars.length ? chars[0].toUpperCase() : ''
})
</script>
