<template>
  <label
    class="ui-upload"
    :class="{ 'is-disabled': disabled }"
    :style="disabled ? { pointerEvents: 'none', opacity: '0.6', cursor: 'not-allowed' } : undefined"
    :aria-disabled="disabled ? 'true' : undefined"
    @click="onLabelClick"
  >
    <input
      class="ui-upload__input"
      type="file"
      :accept="accept"
      :multiple="multiple"
      :disabled="disabled"
      @change="onChange"
    />
    <slot />
  </label>
</template>

<script setup lang="ts">
const props = withDefaults(
  defineProps<{
    accept?: string
    disabled?: boolean
    multiple?: boolean
    beforeUpload?: (file: File) => boolean | Promise<boolean | void>
  }>(),
  { accept: undefined, disabled: false, multiple: false, beforeUpload: undefined }
)

const emit = defineEmits<{ select: [file: File | File[]] }>()

function onLabelClick(e: MouseEvent) {
  if (props.disabled) {
    e.preventDefault()
    e.stopPropagation()
  }
}

async function onChange(e: Event) {
  const input = e.target as HTMLInputElement
  const files = Array.from(input.files || [])
  try {
    if (!files.length) return
    const accepted: File[] = []
    for (const file of files) {
      if (!props.beforeUpload) {
        accepted.push(file)
        continue
      }
      const result = await props.beforeUpload(file)
      if (result !== false) accepted.push(file)
    }
    if (!accepted.length) return
    emit('select', props.multiple ? accepted : accepted[0])
  } finally {
    input.value = ''
  }
}
</script>
