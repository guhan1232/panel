<template>
  <header class="ui-page__head">
    <div>
      <h1 class="ui-page__title">{{ title }}</h1>
      <p v-if="description" class="ui-page__desc">{{ description }}</p>
    </div>
    <div class="ui-page__actions">
      <slot name="meta" />
      <slot name="actions" />
    </div>
  </header>
</template>

<script setup lang="ts">
/**
 * `eyebrow` is accepted but not rendered — the design drops eyebrow labels.
 */
withDefaults(
  defineProps<{
    title: string
    description?: string
    eyebrow?: string
  }>(),
  { description: '', eyebrow: '' }
)
</script>
