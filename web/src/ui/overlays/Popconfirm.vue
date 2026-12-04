<script setup lang="ts">
/**
 * UiPopconfirm —— 点击触发的二次确认气泡（.ui-pop + .ui-pop__actions）。
 */
import { watch } from 'vue'
import { useFloat } from './useFloat'

defineOptions({ name: 'UiPopconfirm' })

const props = withDefaults(
  defineProps<{
    title: string
    okText?: string
    cancelText?: string
    danger?: boolean
    disabled?: boolean
  }>(),
  {
    okText: '确定',
    cancelText: '取消',
    danger: false,
    disabled: false
  }
)

const emit = defineEmits<{
  (e: 'confirm'): void
  (e: 'cancel'): void
}>()

const { visible, triggerRef, floatRef, floatStyle, open, close, toggle } = useFloat({
  placement: () => 'bottom',
  offset: () => 8
})

function onTriggerClick(): void {
  if (props.disabled) return
  toggle()
}

function onOk(): void {
  emit('confirm')
  close()
}

function onCancel(): void {
  emit('cancel')
  close()
}

watch(
  () => props.disabled,
  (v) => {
    if (v) close()
  }
)
</script>

<template>
  <span ref="triggerRef" style="display: inline-flex" @click="onTriggerClick">
    <slot />
  </span>

  <Teleport to="body">
    <Transition name="ui-pop">
      <div v-if="visible" ref="floatRef" class="ui-float" :style="floatStyle">
        <div class="ui-pop">
          <div class="ui-pop__title">{{ title }}</div>
          <div class="ui-pop__actions">
            <button type="button" class="ui-btn" @click="onCancel">{{ cancelText }}</button>
            <button
              type="button"
              class="ui-btn"
              :class="danger ? 'ui-btn--danger' : 'ui-btn--primary'"
              @click="onOk"
            >
              {{ okText }}
            </button>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
