<script setup lang="ts">
/**
 * UiTooltip —— 文字提示（.ui-tip）。
 * title 为空或 disabled 时只渲染触发器，不产生浮层。
 */
import { computed, onBeforeUnmount, watch } from 'vue'
import { useFloat } from './useFloat'

defineOptions({ name: 'UiTooltip' })

const props = withDefaults(
  defineProps<{
    title?: string
    placement?: 'top' | 'bottom' | 'left' | 'right'
    disabled?: boolean
    openDelay?: number
  }>(),
  {
    title: '',
    placement: 'top',
    disabled: false,
    openDelay: 120
  }
)

const enabled = computed(() => !!props.title && !props.disabled)

const { visible, triggerRef, floatRef, floatStyle, open, close } = useFloat({
  placement: () => props.placement,
  offset: () => 8,
  autoFlip: () => true
})

let timer: ReturnType<typeof setTimeout> | null = null

function clearTimer(): void {
  if (timer) {
    clearTimeout(timer)
    timer = null
  }
}

function show(): void {
  if (!enabled.value) return
  clearTimer()
  if (props.openDelay > 0) {
    timer = setTimeout(() => {
      timer = null
      open()
    }, props.openDelay)
  } else {
    open()
  }
}

function hide(): void {
  clearTimer()
  close()
}

// title 被清空 / 组件被禁用时，浮层连同监听一起收掉
watch(enabled, (v) => {
  if (!v) hide()
})

onBeforeUnmount(clearTimer)
</script>

<template>
  <span
    ref="triggerRef"
    style="display: inline-flex"
    @mouseenter="show"
    @mouseleave="hide"
    @focusin="show"
    @focusout="hide"
    @click="hide"
  >
    <slot />
  </span>

  <Teleport v-if="enabled" to="body">
    <Transition name="ui-pop">
      <div v-if="visible" ref="floatRef" class="ui-float ui-float--passive" :style="floatStyle">
        <div class="ui-tip" role="tooltip">{{ title }}</div>
      </div>
    </Transition>
  </Teleport>
</template>
