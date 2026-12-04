<script setup lang="ts">
/**
 * UiDropdown —— 触发器 + 浮层菜单。
 * 浮层经 <Teleport to="body"> 渲染，位置由 useFloat 按触发器 rect 计算。
 */
import { onBeforeUnmount, watch } from 'vue'
import { useFloat } from './useFloat'

defineOptions({ name: 'UiDropdown' })

const props = withDefaults(
  defineProps<{
    trigger?: 'click' | 'hover'
    disabled?: boolean
    placement?: 'bottomLeft' | 'bottomRight' | 'topLeft' | 'topRight'
    offset?: number
  }>(),
  {
    trigger: 'click',
    disabled: false,
    placement: 'bottomLeft',
    offset: 4
  }
)

const emit = defineEmits<{
  (e: 'openChange', open: boolean): void
}>()

const { visible, triggerRef, floatRef, floatStyle, open, close, toggle, onFloatClick } = useFloat({
  placement: () => props.placement,
  offset: () => props.offset,
  closeOnInsideClick: () => props.trigger === 'click',
  onOpenChange: (v: boolean) => emit('openChange', v)
})

/* ---------- hover：120ms 宽限期，方便鼠标从触发器移到菜单上 ---------- */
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
  if (props.trigger !== 'click' || props.disabled) return
  toggle()
}

function onEnter(): void {
  if (props.trigger !== 'hover' || props.disabled) return
  openNow()
}

function onLeave(): void {
  if (props.trigger !== 'hover') return
  closeSoon()
}

onBeforeUnmount(clearTimer)

// 运行中变为 disabled：立即收起，别让浮层和监听悬着
watch(
  () => props.disabled,
  (v) => {
    if (v) {
      clearTimer()
      close()
    }
  }
)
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
        <slot name="overlay" />
      </div>
    </Transition>
  </Teleport>
</template>
