<template>
  <div class="ui-pager">
    <span class="ui-pager__total">共 {{ total }} 条</span>

    <button
      class="ui-pager__btn"
      type="button"
      :disabled="page <= 1"
      aria-label="上一页"
      @click="go(page - 1)"
    >
      <LeftOutlined />
    </button>

    <template v-for="item in items" :key="item.key">
      <span
        v-if="item.page == null"
        class="ui-pager__dots"
        style="padding: 0 2px; color: var(--ui-ink-4)"
        aria-hidden="true"
      >…</span>
      <button
        v-else
        class="ui-pager__btn"
        :class="{ 'is-active': item.page === page }"
        type="button"
        @click="go(item.page as number)"
      >
        {{ item.page }}
      </button>
    </template>

    <button
      class="ui-pager__btn"
      type="button"
      :disabled="page >= pageCount"
      aria-label="下一页"
      @click="go(page + 1)"
    >
      <RightOutlined />
    </button>

    <select
      v-if="showSizeChanger"
      class="ui-pager__size"
      :value="size"
      aria-label="每页条数"
      @change="onSizeChange"
    >
      <option v-for="opt in pageSizeOptions" :key="opt" :value="opt">{{ opt }} 条/页</option>
    </select>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { LeftOutlined, RightOutlined } from '../icons'

interface PagerItem {
  key: string
  page: number | null
}

const props = withDefaults(
  defineProps<{
    total: number
    pageSizeOptions?: number[]
    showSizeChanger?: boolean
  }>(),
  { pageSizeOptions: () => [20, 50, 100], showSizeChanger: true }
)

const emit = defineEmits<{ change: [current: number, pageSize: number] }>()

const current = defineModel<number>('current', { default: 1 })
const size = defineModel<number>('pageSize', { default: 20 })

const pageCount = computed(() =>
  Math.max(1, Math.ceil((Number(props.total) || 0) / (size.value || 20)))
)

const page = computed(() =>
  Math.min(Math.max(1, Number(current.value) || 1), pageCount.value)
)

/** A window of at most 5 pages, with `…` gaps plus the first/last page. */
const items = computed<PagerItem[]>(() => {
  const total = pageCount.value
  const cur = page.value
  const window = 5
  let start = Math.max(1, cur - Math.floor(window / 2))
  let end = start + window - 1
  if (end > total) {
    end = total
    start = Math.max(1, end - window + 1)
  }
  const out: PagerItem[] = []
  if (start > 1) {
    out.push({ key: 'first', page: 1 })
    if (start > 2) out.push({ key: 'gap-start', page: null })
  }
  for (let p = start; p <= end; p++) out.push({ key: `p-${p}`, page: p })
  if (end < total) {
    if (end < total - 1) out.push({ key: 'gap-end', page: null })
    out.push({ key: 'last', page: total })
  }
  return out
})

function go(next: number) {
  const n = Math.min(Math.max(1, Math.round(next)), pageCount.value)
  if (n === page.value) return
  current.value = n
  emit('change', n, size.value)
}

function onSizeChange(e: Event) {
  const next = Number((e.target as HTMLSelectElement).value) || size.value
  if (next === size.value) return
  size.value = next
  current.value = 1
  emit('change', 1, next)
}
</script>
