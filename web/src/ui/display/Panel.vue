<template>
  <section class="ui-panel">
    <div
      v-if="hasHead"
      class="ui-panel__head"
      :class="{ 'ui-panel__head--plain': plainHead }"
    >
      <div class="ui-panel__title-wrap">
        <span v-if="icon" class="ui-panel__icon" :style="iconStyle">
          <component :is="icon" />
        </span>
        <div>
          <div v-if="title" class="ui-panel__title">{{ title }}</div>
          <div v-if="description" class="ui-panel__desc">{{ description }}</div>
        </div>
      </div>
      <div v-if="$slots['head-extra'] || $slots.actions" class="ui-panel__actions">
        <slot name="head-extra" />
        <slot name="actions" />
      </div>
    </div>

    <div
      class="ui-panel__body"
      :class="{ 'ui-panel__body--flush': flush, 'ui-panel__body--dense': dense }"
    >
      <slot />
    </div>

    <div v-if="$slots.footer" class="ui-panel__foot">
      <slot name="footer" />
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, useSlots, type Component } from 'vue'

type PanelTone = 'primary' | 'ok' | 'warn' | 'danger' | 'neutral'

const props = withDefaults(
  defineProps<{
    title?: string
    description?: string
    icon?: Component
    tone?: PanelTone
    flush?: boolean
    dense?: boolean
    plainHead?: boolean
  }>(),
  {
    title: '',
    description: '',
    icon: undefined,
    tone: 'primary',
    flush: false,
    dense: false,
    plainHead: false
  }
)

const TINT: Record<PanelTone, { background: string; color: string }> = {
  primary: { background: 'var(--ui-primary-soft)', color: 'var(--ui-primary)' },
  ok: { background: 'var(--ui-ok-soft)', color: 'var(--ui-ok)' },
  warn: { background: 'var(--ui-warn-soft)', color: 'var(--ui-warn)' },
  danger: { background: 'var(--ui-danger-soft)', color: 'var(--ui-danger)' },
  neutral: { background: 'var(--ui-sunken)', color: 'var(--ui-ink-3)' }
}

const iconStyle = computed(() => TINT[props.tone] ?? TINT.primary)

const slots = useSlots()
const hasHead = computed(
  () =>
    !!(
      props.title ||
      props.description ||
      props.icon ||
      slots.actions ||
      slots['head-extra']
    )
)
</script>
