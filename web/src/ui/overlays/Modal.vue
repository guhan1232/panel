<script setup lang="ts">
/**
 * UiModal —— 居中对话框。
 * 结构与样式全部来自 src/ui/ui.css 的 .ui-mask / .ui-modal 体系。
 */
import { computed, onBeforeUnmount, watch } from 'vue'
import { CloseOutlined } from '@ant-design/icons-vue'
import { lockBodyScroll, unlockBodyScroll } from './scrollLock'

defineOptions({ name: 'UiModal' })

const props = withDefaults(
  defineProps<{
    open?: boolean
    title?: string
    width?: string | number
    wide?: boolean
    okText?: string
    cancelText?: string
    confirmLoading?: boolean
    showFooter?: boolean
    showCancel?: boolean
    maskClosable?: boolean
    hideClose?: boolean
  }>(),
  {
    open: false,
    title: '',
    wide: false,
    okText: '确定',
    cancelText: '取消',
    confirmLoading: false,
    showFooter: true,
    showCancel: true,
    maskClosable: true,
    hideClose: false
  }
)

const emit = defineEmits<{
  (e: 'update:open', value: boolean): void
  (e: 'ok'): void
  (e: 'cancel'): void
}>()

/** 未显式传 width 时回落到 .ui-modal 的 520px / .ui-modal--wide 的 760px */
const maxWidth = computed<string | undefined>(() => {
  const w = props.width
  if (w === undefined || w === null || w === '') return undefined
  return typeof w === 'number' ? `${w}px` : w
})

function handleOk(): void {
  emit('ok')
}

function handleCancel(): void {
  emit('update:open', false)
  emit('cancel')
}

/* ---------- 遮罩点击：要求 mousedown 与 click 都落在遮罩自身 ---------- */
let maskDown = false

function onMaskDown(e: MouseEvent): void {
  maskDown = e.target === e.currentTarget
}

function onMaskClick(e: MouseEvent): void {
  const onMask = maskDown && e.target === e.currentTarget
  maskDown = false
  if (!onMask) return
  if (!props.maskClosable || props.confirmLoading) return
  handleCancel()
}

/* ---------- Esc + body 滚动锁 ---------- */
let locked = false
let listening = false

function onKeydown(e: KeyboardEvent): void {
  if (e.key !== 'Escape') return
  if (!props.open || props.confirmLoading) return
  handleCancel()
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
      <div
        v-if="open"
        class="ui-mask"
        @mousedown="onMaskDown"
        @click="onMaskClick"
      >
        <div
          class="ui-modal"
          :class="{ 'ui-modal--wide': wide }"
          :style="maxWidth ? { maxWidth } : undefined"
          role="dialog"
          aria-modal="true"
        >
          <div class="ui-modal__head">
            <div class="ui-modal__title">
              <slot name="title">{{ title }}</slot>
            </div>
            <button
              v-if="!hideClose"
              type="button"
              class="ui-modal__close"
              aria-label="关闭"
              @click="handleCancel"
            >
              <CloseOutlined />
            </button>
          </div>

          <div class="ui-modal__body">
            <slot />
          </div>

          <div v-if="showFooter" class="ui-modal__foot">
            <slot name="footer">
              <button
                v-if="showCancel"
                type="button"
                class="ui-btn"
                @click="handleCancel"
              >
                {{ cancelText }}
              </button>
              <button
                type="button"
                class="ui-btn ui-btn--primary"
                :disabled="confirmLoading"
                @click="handleOk"
              >
                <span v-if="confirmLoading" class="ui-btn__spin" aria-hidden="true" />
                <span>{{ okText }}</span>
              </button>
            </slot>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
