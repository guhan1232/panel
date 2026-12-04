<script setup lang="ts">
/**
 * UiPopover —— 带标题/正文的浮层卡片（.ui-pop）。
 * 开关机制与 Dropdown 一致：click / hover 触发，外部 pointerdown 与 Esc 关闭。
 */
import { onBeforeUnmount } from 'vue'
import { useFloat } from './useFloat'

defineOptions({ name: 'UiPopover' })

const props = withDefaults(
  defineProps<{
    title?: string
    placement?: 'top' | 'bottom' | 'left' | 'right'
    trigger?: 'click' | 'hover'
    width?: string
  }>(),
  {
    title: '',
    placement: 'bottom',
    trigger: 'click'
  }
)

const { visible, triggerRef, floatRef, floatStyle, open, close, toggle, onFloatClick } = useFloat({
  placement: () => props.placement,
  offset: () => 8,
  closeOnInsideClick: () => props.trigger === 'click'
})

const GRACE = 120
let timer: ReturnType<typeof setTimeout> | null = null

function clearTimer(): void {
  if (timer) {
    clearTimeout(timer)
    timer = null
  }
}

function openNow(): void {
  clearTimer()
  open()
}

function closeSoon(): void {
  clearTimer()
  timer = setTimeout(() => {
    timer = null
    close()
  }, GRACE)
}

function onClick(): void {
  if (props.trigger !== 'click') return
  toggle()
}

function onEnter(): void {
  if (props.trigger !== 'hover') return
  openNow()
}

function onLeave(): void {
  if (props.trigger !== 'hover') return
  closeSoon()
}

onBeforeUnmount(clearTimer)
</script>

<template>
  <span
    ref="triggerRef"
    style="display: inline-flex"
    @click="onClick"
    @mouseenter="onEnter"
    @mouseleave="onLeave"
  >
    <slot />
  </span>

  <Teleport to="body">
    <Transition name="ui-pop">
      <div
        v-if="visible"
        ref="floatRef"
        class="ui-float"
        :style="floatStyle"
        @click="onFloatClick"
        @mouseenter="onEnter"
        @mouseleave="onLeave"
      >
        <div class="ui-pop" :style="width ? { width } : undefined">
          <div v-if="title" class="ui-pop__title">{{ title }}</div>
          <slot name="content" />
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
