<script setup lang="ts">
import {
  Comment,
  Fragment,
  Text,
  computed,
  nextTick,
  onBeforeUnmount,
  ref,
  useSlots,
  watch,
  type VNode,
  type VNodeArrayChildren
} from 'vue'
import { DownOutlined } from '@ant-design/icons-vue'
import { CheckOutlined, Close } from '../icons'
import UiInput from './Input.vue'
import UiOption from './Option.vue'
import UiOptGroup from './OptGroup.vue'
import { toBool } from './context'

defineOptions({ name: 'UiSelect' })

interface RawOption { label?: string; value: any; disabled?: boolean }
interface RawGroup { label: string; options: RawOption[] }
interface FlatOption { label: string; value: any; disabled: boolean }
interface Group { label: string; options: FlatOption[] }
interface PanelItem { kind: 'group' | 'option'; label: string; opt: FlatOption | null; oi: number }

const props = withDefaults(defineProps<{
  modelValue?: any
  options?: Array<RawOption | RawGroup>
  placeholder?: string
  disabled?: boolean
  size?: 'md' | 'sm'
  clearable?: boolean
  filterable?: boolean
  multiple?: boolean
  loading?: boolean
  placement?: 'bottom' | 'top'
}>(), {
  placeholder: '请选择',
  disabled: false,
  size: 'md',
  clearable: false,
  filterable: false,
  multiple: false,
  loading: false,
  placement: 'bottom'
})

const emit = defineEmits<{
  'update:modelValue': [value: any]
  change: [value: any]
}>()

const slots = useSlots()

/* ---------- 选项解析 ---------- */

function normalize(raw: any): FlatOption {
  return {
    label: raw && raw.label != null ? String(raw.label) : String(raw ? raw.value ?? '' : ''),
    value: raw ? raw.value : undefined,
    disabled: raw ? toBool(raw.disabled) : false
  }
}

function isComp(v: VNode, comp: any): boolean {
  const t: any = v.type
  if (t === comp) return true
  return !!t && typeof t === 'object' && (t.name === comp.name || t.__name === comp.name)
}

function childrenOf(v: VNode): VNodeArrayChildren {
  const ch: any = v.children
  if (Array.isArray(ch)) return ch
  if (ch && typeof ch === 'object') {
    if (typeof ch.default === 'function') return ch.default() ?? []
    const out: any[] = []
    for (const fn of Object.values(ch)) {
      if (typeof fn === 'function') out.push(...((fn as () => any[])() ?? []))
    }
    return out
  }
  return []
}

function walk(children: VNodeArrayChildren, out: Group[]) {
  for (const child of children as any[]) {
    if (child == null || typeof child !== 'object') continue
    if (Array.isArray(child)) {
      walk(child, out)
      continue
    }
    const v = child as VNode
    if (v.type === Fragment) {
      walk(childrenOf(v), out)
      continue
    }
    if (typeof v.type === 'string' || v.type === Comment || v.type === Text) continue
    if (isComp(v, UiOption)) {
      out.push({ label: '', options: [normalize(v.props ?? {})] })
      continue
    }
    if (isComp(v, UiOptGroup)) {
      const p: any = v.props ?? {}
      const opts: FlatOption[] = []
      collect(childrenOf(v), opts)
      out.push({ label: p.label != null ? String(p.label) : '', options: opts })
      continue
    }
    const sub = childrenOf(v)
    if (sub.length) walk(sub, out)
  }
}

function collect(children: VNodeArrayChildren, out: FlatOption[]) {
  for (const child of children as any[]) {
    if (child == null || typeof child !== 'object') continue
    if (Array.isArray(child)) {
      collect(child, out)
      continue
    }
    const v = child as VNode
    if (v.type === Fragment) {
      collect(childrenOf(v), out)
      continue
    }
    if (typeof v.type === 'string' || v.type === Comment || v.type === Text) continue
    if (isComp(v, UiOption)) {
      out.push(normalize(v.props ?? {}))
      continue
    }
    const sub = childrenOf(v)
    if (sub.length) collect(sub, out)
  }
}

const groups = computed<Group[]>(() => {
  if (props.options) {
    const out: Group[] = []
    for (const item of props.options) {
      if (item && Array.isArray((item as RawGroup).options)) {
        const g = item as RawGroup
        out.push({ label: g.label != null ? String(g.label) : '', options: g.options.map(normalize) })
      } else {
        out.push({ label: '', options: [normalize(item)] })
      }
    }
    return out
  }
  const out: Group[] = []
  if (slots.default) walk(slots.default() as VNodeArrayChildren, out)
  return out
})

const filter = ref('')

const items = computed<PanelItem[]>(() => {
  const q = filter.value.trim().toLowerCase()
  const out: PanelItem[] = []
  let oi = 0
  for (const g of groups.value) {
    const opts = q ? g.options.filter((o) => o.label.toLowerCase().includes(q)) : g.options
    if (!opts.length) continue
    if (g.label) out.push({ kind: 'group', label: g.label, opt: null, oi: -1 })
    for (const opt of opts) out.push({ kind: 'option', label: opt.label, opt, oi: oi++ })
  }
  return out
})

const optionItems = computed<FlatOption[]>(() =>
  items.value.filter((i) => i.kind === 'option').map((i) => i.opt as FlatOption)
)

/* ---------- 取值 / 显示 ---------- */

const selected = computed<any[]>(() => {
  const v = props.modelValue
  if (props.multiple) return Array.isArray(v) ? v : v == null ? [] : [v]
  return v === undefined || v === null ? [] : [v]
})

const hasValue = computed(() => selected.value.length > 0)

function labelOf(v: any): string {
  for (const g of groups.value) {
    for (const o of g.options) if (o.value === v) return o.label
  }
  return v == null ? '' : String(v)
}

const displayText = computed(() => selected.value.map(labelOf).join('、'))

function isSelected(v: any): boolean {
  return selected.value.some((s) => s === v)
}

/* ---------- 开关 / 定位 ---------- */

const rootRef = ref<HTMLElement | null>(null)
const triggerRef = ref<HTMLButtonElement | null>(null)
const floatRef = ref<HTMLElement | null>(null)
const panelRef = ref<HTMLElement | null>(null)
const searchRef = ref<InstanceType<typeof UiInput> | null>(null)

const isOpen = ref(false)
const highlight = ref(0)
const pos = ref({ left: 0, top: 0, minWidth: 0 })
const zIndex = ref(1050)
let zSeed = 1050

const floatStyle = computed<any>(() => ({
  left: pos.value.left + 'px',
  top: pos.value.top + 'px',
  minWidth: pos.value.minWidth + 'px',
  zIndex: zIndex.value
}))

function updatePos() {
  const el = triggerRef.value
  if (!el) return
  const r = el.getBoundingClientRect()
  pos.value = {
    left: r.left,
    top: props.placement === 'top' ? r.top : r.bottom,
    minWidth: r.width
  }
}

function firstEnabledIndex(): number {
  const list = optionItems.value
  const sel = list.findIndex((o) => !o.disabled && selected.value.some((v) => v === o.value))
  if (sel >= 0) return sel
  const first = list.findIndex((o) => !o.disabled)
  return first >= 0 ? first : 0
}

function open() {
  if (props.disabled) return
  if (!isOpen.value) {
    zSeed = zSeed >= 1150 ? 1050 : zSeed + 1
    zIndex.value = zSeed
  }
  isOpen.value = true
  filter.value = ''
  highlight.value = firstEnabledIndex()
  nextTick(() => {
    updatePos()
    if (props.filterable) searchRef.value?.focus()
  })
}

function close() {
  isOpen.value = false
}

function toggle() {
  if (props.disabled) return
  if (isOpen.value) close()
  else open()
}

function onDocPointerDown(e: MouseEvent) {
  const t = e.target as Node | null
  if (!t) return
  if (rootRef.value?.contains(t) || floatRef.value?.contains(t)) return
  close()
}

function onDocKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    close()
    triggerRef.value?.focus()
  }
}

watch(isOpen, (open) => {
  if (open) {
    document.addEventListener('mousedown', onDocPointerDown, true)
    document.addEventListener('keydown', onDocKeydown, true)
    window.addEventListener('scroll', updatePos, true)
    window.addEventListener('resize', updatePos)
  } else {
    document.removeEventListener('mousedown', onDocPointerDown, true)
    document.removeEventListener('keydown', onDocKeydown, true)
    window.removeEventListener('scroll', updatePos, true)
    window.removeEventListener('resize', updatePos)
  }
})

onBeforeUnmount(() => {
  document.removeEventListener('mousedown', onDocPointerDown, true)
  document.removeEventListener('keydown', onDocKeydown, true)
  window.removeEventListener('scroll', updatePos, true)
  window.removeEventListener('resize', updatePos)
})

/* ---------- 选择 ---------- */

function setValue(v: any) {
  emit('update:modelValue', v)
  emit('change', v)
}

function pick(o: FlatOption) {
  if (o.disabled) return
  if (props.multiple) {
    const cur = selected.value.slice()
    const i = cur.findIndex((v) => v === o.value)
    if (i >= 0) cur.splice(i, 1)
    else cur.push(o.value)
    setValue(cur)
  } else {
    setValue(o.value)
    close()
  }
}

function clear() {
  setValue(props.multiple ? [] : undefined)
}

function scrollToHighlight() {
  nextTick(() => {
    const el = panelRef.value?.querySelector<HTMLElement>('[data-hl="1"]')
    el?.scrollIntoView({ block: 'nearest' })
  })
}

function moveHighlight(dir: 1 | -1) {
  const list = optionItems.value
  if (!list.length) return
  let i = highlight.value
  if (i < 0 || i >= list.length) i = dir > 0 ? -1 : list.length
  for (let n = 0; n < list.length; n++) {
    i = (i + dir + list.length) % list.length
    if (!list[i].disabled) break
  }
  highlight.value = i
  scrollToHighlight()
}

function selectHighlighted() {
  const o = optionItems.value[highlight.value]
  if (o) pick(o)
}

function onTriggerKeydown(e: KeyboardEvent) {
  if (props.disabled) return
  const k = e.key
  if (k === 'ArrowDown' || k === 'ArrowUp') {
    e.preventDefault()
    if (!isOpen.value) open()
    else moveHighlight(k === 'ArrowDown' ? 1 : -1)
  } else if (k === 'Enter' || k === ' ' || k === 'Spacebar') {
    if (isOpen.value) {
      e.preventDefault()
      selectHighlighted()
    }
  } else if (k === 'Tab') {
    close()
  }
}

function onPanelKeydown(e: KeyboardEvent) {
  const k = e.key
  if (k === 'ArrowDown' || k === 'ArrowUp') {
    e.preventDefault()
    moveHighlight(k === 'ArrowDown' ? 1 : -1)
  } else if (k === 'Enter') {
    e.preventDefault()
    selectHighlighted()
  }
}

watch(filter, () => {
  highlight.value = firstEnabledIndex()
})

defineExpose({ open, close, focus: () => triggerRef.value?.focus() })
</script>

<template>
  <div ref="rootRef" class="ui-select">
    <div
      ref="triggerRef"
      class="ui-select__trigger"
      :class="{
        'is-open': isOpen,
        'is-disabled': disabled,
        'is-loading': loading,
        'ui-select__trigger--sm': size === 'sm'
      }"
      role="button"
      tabindex="0"
      :aria-disabled="disabled"
      aria-haspopup="listbox"
      :aria-expanded="isOpen"
      @click="toggle"
      @keydown="onTriggerKeydown"
    >
      <span class="ui-select__value" :class="{ 'is-placeholder': !displayText }">{{
        displayText || placeholder
      }}</span>
      <button
        v-if="clearable && hasValue && !disabled"
        type="button"
        class="ui-input__clear"
        aria-label="清除"
        tabindex="-1"
        @mousedown.prevent
        @click.stop="clear"
      >
        <Close />
      </button>
      <span class="ui-select__caret"><DownOutlined /></span>
    </div>

    <Teleport to="body">
      <div v-if="isOpen" ref="floatRef" class="ui-float" :style="floatStyle">
        <div
          ref="panelRef"
          class="ui-select__panel"
          :class="{ 'ui-select__panel--up': placement === 'top' }"
          role="listbox"
          @keydown="onPanelKeydown"
        >
          <div v-if="filterable" class="ui-select__search">
            <UiInput ref="searchRef" v-model="filter" size="sm" placeholder="搜索" />
          </div>
          <template v-for="(item, idx) in items" :key="idx">
            <div v-if="item.kind === 'group'" class="ui-optgroup__label">{{ item.label }}</div>
            <div
              v-else
              class="ui-option"
              :class="{
                'is-selected': isSelected(item.opt?.value),
                'is-disabled': item.opt?.disabled
              }"
              :style="item.oi === highlight ? 'background: var(--ui-sunken)' : undefined"
              :data-hl="item.oi === highlight ? '1' : undefined"
              role="option"
              :aria-selected="isSelected(item.opt?.value)"
              @mouseenter="highlight = item.oi"
              @click="item.opt && pick(item.opt)"
            >
              <span class="ui-option__label">{{ item.label }}</span>
              <span v-if="isSelected(item.opt?.value)" class="ui-option__check">
                <CheckOutlined />
              </span>
            </div>
          </template>
          <div v-if="!optionItems.length" class="ui-select__empty">
            {{ loading ? '加载中…' : '无匹配选项' }}
          </div>
        </div>
      </div>
    </Teleport>
  </div>
</template>
