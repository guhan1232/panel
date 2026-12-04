<template>
  <div class="ui-code">
    <div class="ui-code__bar">
      <span class="ui-truncate">{{ label }}</span>
      <button v-if="copyable" class="ui-code__copy" type="button" @click="copy">
        {{ copied ? '已复制' : '复制' }}
      </button>
    </div>
    <pre ref="preEl" class="ui-code__pre">{{ content || emptyText }}</pre>
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import { toast } from '../feedback'

withDefaults(
  defineProps<{
    content?: string
    label?: string
    emptyText?: string
    copyable?: boolean
  }>(),
  { content: '', label: 'output', emptyText: '（无输出）', copyable: true }
)

const copied = ref(false)
const preEl = ref<HTMLElement>()
let reset: number | null = null

async function copy() {
  const text = preEl.value?.textContent || ''
  try {
    await navigator.clipboard.writeText(text)
    copied.value = true
    if (reset) window.clearTimeout(reset)
    reset = window.setTimeout(() => (copied.value = false), 1600)
  } catch {
    toast.warning('浏览器未允许复制，请手动选择文本')
  }
}

onBeforeUnmount(() => {
  if (reset) window.clearTimeout(reset)
})
</script>
