<script setup lang="ts">
/**
 * UiDrawer —— 侧边抽屉。
 * 样式来自 src/ui/ui.css 的 .ui-drawer-mask / .ui-drawer 体系。
 */
import { computed, onBeforeUnmount, useSlots, watch } from 'vue'
import { CloseOutlined } from '@ant-design/icons-vue'
import { lockBodyScroll, unlockBodyScroll } from './scrollLock'

defineOptions({ name: 'UiDrawer' })

const props = withDefaults(
  defineProps<{
    open?: boolean
    title?: string
    width?: string | number
    wide?: boolean
    placement?: 'right' | 'left'
    maskClosable?: boolean
  }>(),
  {
    open: false,
    title: '',
    wide: false,
    placement: 'right',
    maskClosable: true
  }
)

const emit = defineEmits<{
  (e: 'update:open', value: boolean): void
  (e: 'close'): void
}>()

const slots = useSlots()

/** 未显式传 width 时回落到 .ui-drawer 的 min(560px,94vw) / --wide 的 880px */
const drawerWidth = computed<string | undefined>(() => {
  const w = props.width
  if (w === undefined || w === null || w === '') return undefined
  return typeof w === 'number' ? `${w}px` : w
})

function handleClose(): void {
  emit('update:open', false)
  emit('close')
}

/* ---------- 遮罩点击 ---------- */
let maskDown = false

function onMaskDown(e: MouseEvent): void {
  maskDown = e.target === e.currentTarget
}

function onMaskClick(e: MouseEvent): void {
  const onMask = maskDown && e.target === e.currentTarget
  maskDown = false
  if (!onMask) return
  if (!props.maskClosable) return
  handleClose()
}

/* ---------- Esc + body 滚动锁 ---------- */
let locked = false
let listening = false

function onKeydown(e: KeyboardEvent): void {
  if (e.key !== 'Escape') return
  if (!props.open) return
  handleClose()
}

function sync(open: boolean): void {
  if (typeof document === 'undefined') return
  if (open) {
    if (!locked) {
      lockBodyScroll()
      locked = true
    }
    if (!listening) {
      document.addEventListener('keydown', onKeydown)
      listening = true
    }
  } else {
    if (locked) {
      unlockBodyScroll()
      locked = false
    }
    if (listening) {
      document.removeEventListener('keydown', onKeydown)
      listening = false
    }
  }
}

watch(() => props.open, sync, { immediate: true })

onBeforeUnmount(() => sync(false))
</script>

<template>
  <Teleport to="body">
    <Transition name="ui-fade">
      <div v-if="open">
        <div
          class="ui-drawer-mask"
          @mousedown="onMaskDown"
          @click="onMaskClick"
        />
        <div
          class="ui-drawer"
          :class="{ 'ui-drawer--left': placement === 'left', 'ui-drawer--wide': wide }"
          :style="drawerWidth ? { width: drawerWidth } : undefined"
          role="dialog"
          aria-modal="true"
        >
          <div class="ui-drawer__head">
            <div class="ui-drawer__title">
              <slot name="title">{{ title }}</slot>
            </div>
            <button
              type="button"
              class="ui-modal__close"
              aria-label="关闭"
              @click="handleClose"
            >
              <CloseOutlined />
            </button>
          </div>

          <div class="ui-drawer__body">
            <slot />
          </div>

          <div v-if="slots.footer" class="ui-drawer__foot">
            <slot name="footer" />
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
