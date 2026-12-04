<template>
  <div class="vsc" :class="`vsc--${theme.name}`" :style="cssVars">
    <!-- 活动栏 -->
    <div class="vsc-activity">
      <button
        type="button" class="vsc-activity__btn" :class="{ 'is-active': sideOpen && sideView === 'files' }"
        title="文件资源管理器 (Ctrl+B)" @click="toggleSide('files')"
      ><SvgIcon :d="ICONS.files" :size="22" /></button>
      <button
        type="button" class="vsc-activity__btn" :class="{ 'is-active': sideOpen && sideView === 'outline' }"
        title="大纲" @click="toggleSide('outline')"
      ><SvgIcon :d="ICONS.outline" :size="22" /></button>
      <button
        type="button" class="vsc-activity__btn" :class="{ 'is-active': findOpen }"
        title="查找 / 替换 (Ctrl+F)" @click="findOpen ? closeFind() : openFind(false)"
      ><SvgIcon :d="ICONS.search" :size="22" /></button>
      <div class="vsc-activity__spacer" />
      <button type="button" class="vsc-activity__btn" title="命令面板 (Ctrl+Shift+P)" @click="openOverlay('command')">
        <SvgIcon :d="ICONS.palette" :size="22" />
      </button>
    </div>

    <!-- 侧边栏 -->
    <div v-if="sideOpen" class="vsc-side">
      <div class="vsc-side__head">{{ sideView === 'files' ? '资源管理器' : '大纲' }}</div>
      <div class="vsc-side__body">
        <template v-if="sideView === 'files'">
          <div class="vsc-side__sec">打开的编辑器</div>
          <button
            v-for="t in tabs" :key="t.path" type="button" class="vsc-side__item"
            :class="{ 'is-active': t.path === activePath }" :title="t.path" @click="emit('activate', t.path)"
          >
            <FileIcon :name="t.name" size="sm" />
            <span class="vsc-side__name">{{ t.name }}</span>
            <i v-if="isDirty(t)" class="vsc-side__dot" />
          </button>
          <div class="vsc-side__sec">当前目录</div>
          <button
            v-for="e in fileEntries" :key="e.path" type="button" class="vsc-side__item"
            :title="e.path" @click="emit('open', e.path)"
          >
            <FileIcon :name="e.name" size="sm" />
            <span class="vsc-side__name">{{ e.name }}</span>
          </button>
          <div v-if="!fileEntries.length" class="vsc-side__empty">当前目录没有文件</div>
        </template>
        <template v-else>
          <button
            v-for="o in outline" :key="`${o.line}-${o.label}`" type="button" class="vsc-side__item"
            :style="{ paddingLeft: 12 + o.depth * 12 + 'px' }" :title="`第 ${o.line + 1} 行`" @click="gotoLine(o.line + 1)"
          >
            <span class="vsc-side__sym" :class="`is-${o.kind}`">{{ symChar(o.kind) }}</span>
            <span class="vsc-side__name">{{ o.label }}</span>
          </button>
          <div v-if="!outline.length" class="vsc-side__empty">未识别到符号</div>
        </template>
      </div>
    </div>

    <!-- 主区 -->
    <div class="vsc-main">
      <div class="vsc-tabs">
        <div
          v-for="t in tabs" :key="t.path" class="vsc-tab"
          :class="{ 'is-active': t.path === activePath }" :title="t.path" @click="emit('activate', t.path)"
        >
          <FileIcon :name="t.name" size="sm" />
          <span class="vsc-tab__name">{{ t.name }}</span>
          <i v-if="isDirty(t)" class="vsc-tab__dot" title="有未保存的修改" />
          <button type="button" class="vsc-tab__close" title="关闭 (Ctrl+W)" @click.stop="emit('close', t.path)">
            <SvgIcon :d="ICONS.close" :size="14" />
          </button>
        </div>
        <div class="vsc-tabs__spacer" />
        <div class="vsc-tabs__actions">
          <button type="button" class="vsc-btn vsc-btn--primary" :disabled="saving || !activeTab" title="保存 (Ctrl+S)" @click="save">
            <SvgIcon :d="ICONS.save" :size="14" /> {{ saving ? '保存中…' : '保存' }}
          </button>
          <button type="button" class="vsc-btn" title="全部保存 (Ctrl+Shift+S)" @click="emit('saveAll')">全部保存</button>
          <button type="button" class="vsc-btn" title="退出编辑器" @click="emit('closeAll')">退出</button>
        </div>
      </div>

      <div class="vsc-crumbs">
        <template v-for="(c, i) in crumbs" :key="c + i">
          <span v-if="i" class="vsc-crumbs__sep" :class="{ 'is-tail': i >= crumbs.length - 2 }">›</span>
          <span class="vsc-crumbs__item" :class="{ 'is-tail': i >= crumbs.length - 2 }">{{ c }}</span>
        </template>
        <span class="vsc-crumbs__sep is-tail">›</span>
        <span class="vsc-crumbs__item is-file is-tail">{{ activeTab?.name }}</span>
      </div>

      <div v-if="findOpen" class="vsc-find">
        <div class="vsc-find__row">
          <input
            ref="findEl" v-model="query" class="vsc-input" placeholder="查找" spellcheck="false"
            @keydown="onFindKey"
          />
          <button type="button" class="vsc-chip" :class="{ 'is-on': caseOn }" title="区分大小写" @click="caseOn = !caseOn">Aa</button>
          <button type="button" class="vsc-chip" :class="{ 'is-on': wordOn }" title="全字匹配" @click="wordOn = !wordOn">ab</button>
          <button type="button" class="vsc-chip" :class="{ 'is-on': regexOn }" title="正则表达式" @click="regexOn = !regexOn">.*</button>
          <span class="vsc-find__count">{{ matchLabel }}</span>
          <button type="button" class="vsc-icon-btn" title="上一个 (Shift+Enter)" @click="stepHit(-1)"><SvgIcon :d="ICONS.up" /></button>
          <button type="button" class="vsc-icon-btn" title="下一个 (Enter)" @click="stepHit(1)"><SvgIcon :d="ICONS.down" /></button>
          <button type="button" class="vsc-icon-btn" title="展开替换 (Ctrl+H)" @click="replaceOpen = !replaceOpen"><SvgIcon :d="ICONS.replace" /></button>
          <button type="button" class="vsc-icon-btn" title="关闭 (Esc)" @click="closeFind"><SvgIcon :d="ICONS.close" /></button>
        </div>
        <div v-if="replaceOpen" class="vsc-find__row">
          <input v-model="replaceText" class="vsc-input" placeholder="替换为" spellcheck="false" @keydown="onFindKey" />
          <button type="button" class="vsc-btn" @click="replaceCurrent">替换</button>
          <button type="button" class="vsc-btn" @click="replaceAll">全部替换</button>
        </div>
      </div>

      <div class="vsc-body">
        <div class="vsc-gutter" :style="{ width: gutterWidth + 'px' }">
          <pre ref="gutterEl" class="vsc-gutter__nums">{{ gutterText }}</pre>
          <div ref="gutterCurEl" class="vsc-gutter__cur">{{ cursor.line + 1 }}</div>
        </div>

        <div ref="stageEl" class="vsc-stage">
          <canvas ref="guidesEl" class="vsc-guides" />
          <div ref="activeEl" class="vsc-active" />
          <div ref="bracketAEl" class="vsc-bracket" />
          <div ref="bracketBEl" class="vsc-bracket" />
          <div class="vsc-code"><div ref="codeEl" class="vsc-code__inner" v-html="html" /></div>
          <textarea
            ref="taEl" class="vsc-ta" wrap="off" spellcheck="false" autocomplete="off" autocapitalize="off"
            :disabled="!!activeTab?.loading" @input="onInput" @scroll="onScroll" @select="syncCursor"
            @click="syncCursor" @keyup="syncCursor"
          />
          <div v-if="activeTab?.loading" class="vsc-boot"><span class="vsc-boot__spin" /> 正在读取文件…</div>
        </div>

        <canvas
          v-if="minimapOn" ref="minimapEl" class="vsc-minimap" :style="{ width: MM_W + 'px' }"
          @pointerdown="onMinimapDown" @pointermove="onMinimapMove" @pointerup="onMinimapUp" @pointercancel="onMinimapUp"
        />
      </div>

      <div class="vsc-status">
        <span class="vsc-status__item">行 {{ cursor.line + 1 }}，列 {{ cursor.col + 1 }}</span>
        <span v-if="selLen" class="vsc-status__item">已选择 {{ selLen }} 个字符</span>
        <span v-if="plainMode" class="vsc-status__item is-warn">大文件：已关闭语法高亮</span>
        <span class="vsc-status__spacer" />
        <span class="vsc-status__item">空格: 2</span>
        <span class="vsc-status__item">UTF-8</span>
        <span class="vsc-status__item">{{ activeTab?.eol ?? 'LF' }}</span>
        <span class="vsc-status__item is-strong">{{ langLabel }}</span>
      </div>
    </div>

    <!-- 命令面板 / 快速打开 / 跳转到行 -->
    <div v-if="overlay" class="vsc-overlay" @mousedown.self="closeOverlay">
      <div class="vsc-overlay__box">
        <input
          ref="overlayEl" v-model="overlayQuery" class="vsc-overlay__input" spellcheck="false"
          :placeholder="overlayPlaceholder" @keydown="onOverlayKey"
        />
        <div class="vsc-overlay__list">
          <button
            v-for="(it, i) in overlayList" :key="it.key" type="button" class="vsc-overlay__item"
            :class="{ 'is-active': i === overlayIndex }" @mouseenter="overlayIndex = i" @click="runOverlayItem(it)"
          >
            <span class="vsc-overlay__label">{{ it.label }}</span>
            <span v-if="it.hint" class="vsc-overlay__hint">{{ it.hint }}</span>
          </button>
          <div v-if="!overlayList.length" class="vsc-overlay__empty">没有匹配项</div>
        </div>
      </div>
    </div>

    <span ref="measureEl" class="vsc-measure">{{ 'x'.repeat(100) }}</span>
  </div>
</template>

<script setup lang="ts">
import { computed, defineComponent, h, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import FileIcon from '../FileIcon.vue'
import { detectLang } from './languages'
import type { TokKind } from './languages'
import {
  escapeHtml, lineStarts, locate, matchBracket, outlineOf, renderHtml, tokenize
} from './tokenize'
import type { Mark, OutlineItem, Token } from './tokenize'
import { DARK, LIGHT } from './theme'
import type { DirEntry, EditorTab } from './types'

const props = withDefaults(
  defineProps<{
    tabs: EditorTab[]
    activePath: string
    saving?: boolean
    entries?: DirEntry[]
  }>(),
  { saving: false, entries: () => [] }
)

const emit = defineEmits<{
  (e: 'change', path: string, content: string): void
  (e: 'save', path: string): void
  (e: 'saveAll'): void
  (e: 'close', path: string): void
  (e: 'closeAll'): void
  (e: 'activate', path: string): void
  (e: 'open', path: string): void
}>()

/* ---------- 常量 ---------- */
const LINE_H = 20
const PAD_X = 16
const PAD_Y = 10
const MM_W = 84
const MM_LH = 3
const MM_CW = 1
const MM_MAX_COL = 160
const MAX_HIGHLIGHT = 300_000
const MAX_LINES = 20_000
const FONT = '"Cascadia Code", "JetBrains Mono", Consolas, "SFMono-Regular", "Liberation Mono", Menlo, "DejaVu Sans Mono", monospace'

const ICONS = {
  files: 'M5 1h5l3 3v8H5V1zm1 1v9h6V5h-2V2H6zM3 3h1v10h7v1H3V3z',
  outline: 'M2 3h2v2H2V3zm3 .5h9v1H5v-1zM2 7h2v2H2V7zm3 .5h9v1H5v-1zM2 11h2v2H2v-2zm3 .5h9v1H5v-1z',
  search: 'M7 2a5 5 0 104.9 6.1l3 3-1 1-3-3A5 5 0 007 2zm0 1.5A3.5 3.5 0 103.5 7 3.5 3.5 0 007 3.5z',
  palette: 'M3 4l3 4-3 4V4zm4 0l3 4-3 4V4zm4 1h2v6h-2V5z',
  save: 'M3 2h8l2 2v10H3V2zm1 1v10h8V5h-2V3H4zm1 1h4v2H5V4zm0 4h6v4H5V8z',
  close: 'M3.7 3L8 7.3 12.3 3l.7.7L8.7 8l4.3 4.3-.7.7L8 8.7 3.7 13l-.7-.7L7.3 8 3 3.7z',
  up: 'M8 5l5 5-1 1-4-4-4 4-1-1z',
  down: 'M8 11L3 6l1-1 4 4 4-4 1 1z',
  replace: 'M4 2h6l3 3v3h-1V5.5H9V2.5H4v9h3v1H3V2h1zm8 6h1v6H8l2 2-1 1-3-3 3-3 1 1-2 2h4V8z'
}

const SvgIcon = defineComponent({
  name: 'SvgIcon',
  props: { d: { type: String, required: true }, size: { type: Number, default: 16 } },
  setup: p => () => h(
    'svg',
    { class: 'vsc-ico', viewBox: '0 0 16 16', width: p.size, height: p.size, fill: 'currentColor', 'aria-hidden': 'true' },
    [h('path', { d: p.d })]
  )
})

/* ---------- 状态 ---------- */
const rootEl = ref<HTMLElement | null>(null)
const taEl = ref<HTMLTextAreaElement | null>(null)
const codeEl = ref<HTMLElement | null>(null)
const gutterEl = ref<HTMLElement | null>(null)
const gutterCurEl = ref<HTMLElement | null>(null)
const stageEl = ref<HTMLElement | null>(null)
const guidesEl = ref<HTMLCanvasElement | null>(null)
const minimapEl = ref<HTMLCanvasElement | null>(null)
const activeEl = ref<HTMLElement | null>(null)
const bracketAEl = ref<HTMLElement | null>(null)
const bracketBEl = ref<HTMLElement | null>(null)
const measureEl = ref<HTMLElement | null>(null)
const findEl = ref<HTMLInputElement | null>(null)
const overlayEl = ref<HTMLInputElement | null>(null)

const text = ref('')
const tokens = shallowRef<Token[]>([])
const starts = shallowRef<number[]>([0])
const lineCount = ref(1)
const cursor = ref({ line: 0, col: 0 })
const selLen = ref(0)
const bracketPair = shallowRef<[number, number] | null>(null)
const charWidth = ref(7.8)
const dark = ref(false)
const sideOpen = ref(true)
const sideView = ref<'files' | 'outline'>('files')
const minimapOn = ref(true)
const guidesOn = ref(true)

const findOpen = ref(false)
const replaceOpen = ref(false)
const query = ref('')
const replaceText = ref('')
const caseOn = ref(false)
const wordOn = ref(false)
const regexOn = ref(false)
const hitIndex = ref(0)

const overlay = ref<null | 'command' | 'quick' | 'goto'>(null)
const overlayQuery = ref('')
const overlayIndex = ref(0)

let raf = 0
let dragging = false
let observer: MutationObserver | null = null
let resizeObserver: ResizeObserver | null = null

/* ---------- 计算 ---------- */
const activeTab = computed(() => props.tabs.find(t => t.path === props.activePath) ?? null)
const spec = computed(() => detectLang(activeTab.value?.name ?? ''))
const langLabel = computed(() => spec.value.name)
const theme = computed(() => (dark.value ? DARK : LIGHT))
const plainMode = computed(() => text.value.length > MAX_HIGHLIGHT || lineCount.value > MAX_LINES)
const fileEntries = computed(() => (props.entries ?? []).filter(e => !e.is_dir))
const outline = computed<OutlineItem[]>(() => (plainMode.value ? [] : outlineOf(text.value, spec.value)))
const gutterText = computed(() => {
  const n = lineCount.value
  let out = ''
  for (let i = 1; i <= n; i++) out += i === n ? String(i) : i + '\n'
  return out
})
const gutterWidth = computed(() => Math.max(3, String(lineCount.value).length) * charWidth.value + 30)
const crumbs = computed(() => (activeTab.value?.path ?? '').split(/[\\/]/).filter(Boolean).slice(0, -1))

const cssVars = computed(() => ({
  ...theme.value.vars,
  '--vsc-font': FONT,
  '--vsc-lh': LINE_H + 'px',
  '--vsc-pad-x': PAD_X + 'px',
  '--vsc-pad-y': PAD_Y + 'px'
}))

const matches = computed<{ from: number; to: number }[]>(() => {
  const q = query.value
  if (!findOpen.value || !q) return []
  let re: RegExp
  try {
    const src = regexOn.value ? q : q.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
    re = new RegExp(wordOn.value ? `\\b(?:${src})\\b` : src, 'g' + (caseOn.value ? '' : 'i'))
  } catch {
    return []
  }
  const out: { from: number; to: number }[] = []
  const t = text.value
  let m: RegExpExecArray | null
  let guard = 0
  while ((m = re.exec(t)) && guard++ < 5000) {
    if (!m[0].length) { re.lastIndex++; continue }
    out.push({ from: m.index, to: m.index + m[0].length })
  }
  return out
})

const marks = computed<Mark[]>(() => {
  const list = matches.value
  if (!list.length) return []
  const cur = list[Math.min(hitIndex.value, list.length - 1)]
  return list.map(m => ({ from: m.from, to: m.to, cls: m === cur ? 'vsc-hit is-cur' : 'vsc-hit' }))
})

const html = computed(() => {
  if (plainMode.value) return escapeHtml(text.value) + '&#8203;'
  return renderHtml(text.value, tokens.value, marks.value) + '&#8203;'
})

const matchLabel = computed(() => {
  if (!query.value) return ''
  if (!matches.value.length) return '无结果'
  return `${Math.min(hitIndex.value + 1, matches.value.length)} / ${matches.value.length}`
})

interface OverlayItem { key: string; label: string; hint?: string; run: () => void }

const commands = computed<OverlayItem[]>(() => [
  { key: 'save', label: '文件: 保存', hint: 'Ctrl+S', run: save },
  { key: 'saveAll', label: '文件: 全部保存', hint: 'Ctrl+Shift+S', run: () => emit('saveAll') },
  { key: 'close', label: '文件: 关闭当前标签', hint: 'Ctrl+W', run: () => activeTab.value && emit('close', activeTab.value.path) },
  { key: 'closeAll', label: '文件: 关闭全部标签', run: () => emit('closeAll') },
  { key: 'find', label: '编辑: 查找', hint: 'Ctrl+F', run: () => openFind(false) },
  { key: 'replace', label: '编辑: 替换', hint: 'Ctrl+H', run: () => openFind(true) },
  { key: 'goto', label: '编辑: 跳转到行', hint: 'Ctrl+G', run: () => openOverlay('goto') },
  { key: 'dup', label: '编辑: 复制当前行', hint: 'Alt+Shift+↓', run: dupLine },
  { key: 'up', label: '编辑: 上移当前行', hint: 'Alt+↑', run: () => moveLine(-1) },
  { key: 'down', label: '编辑: 下移当前行', hint: 'Alt+↓', run: () => moveLine(1) },
  { key: 'comment', label: '编辑: 切换行注释', hint: 'Ctrl+/', run: toggleComment },
  { key: 'side', label: '视图: 切换侧边栏', hint: 'Ctrl+B', run: () => (sideOpen.value = !sideOpen.value) },
  { key: 'files', label: '视图: 显示资源管理器', run: () => { sideOpen.value = true; sideView.value = 'files' } },
  { key: 'outline', label: '视图: 显示大纲', run: () => { sideOpen.value = true; sideView.value = 'outline' } },
  { key: 'minimap', label: '视图: 切换小地图', run: () => (minimapOn.value = !minimapOn.value) },
  { key: 'guides', label: '视图: 切换缩进参考线', run: () => (guidesOn.value = !guidesOn.value) }
])

const overlayPlaceholder = computed(() =>
  overlay.value === 'command' ? '输入命令名称' : overlay.value === 'quick' ? '搜索当前目录文件' : '输入行号'
)

const overlayList = computed<OverlayItem[]>(() => {
  const q = overlayQuery.value.trim().toLowerCase()
  if (overlay.value === 'command') {
    return commands.value.filter(c => !q || c.label.toLowerCase().includes(q) || (c.hint ?? '').toLowerCase().includes(q))
  }
  if (overlay.value === 'quick') {
    return fileEntries.value
      .filter(e => !q || e.name.toLowerCase().includes(q))
      .slice(0, 60)
      .map(e => ({ key: e.path, label: e.name, hint: e.path, run: () => emit('open', e.path) }))
  }
  if (overlay.value === 'goto') {
    const n = Math.floor(Number(q))
    if (!q || !Number.isFinite(n) || n < 1) return []
    return [{ key: 'goto', label: `跳转到第 ${n} 行`, run: () => gotoLine(n) }]
  }
  return []
})

/* ---------- 文本模型 ---------- */
function setText(v: string) {
  text.value = v
  const s = lineStarts(v)
  starts.value = s
  if (s.length !== lineCount.value) lineCount.value = s.length
  tokens.value = v.length > MAX_HIGHLIGHT || s.length > MAX_LINES ? [] : tokenize(v, spec.value)
}

function applyText(v: string, reset: boolean) {
  const ta = taEl.value
  setText(v)
  if (ta && ta.value !== v) {
    const pos = reset ? 0 : Math.min(ta.selectionStart, v.length)
    ta.value = v
    ta.setSelectionRange(pos, pos)
  }
  if (ta && reset) {
    ta.scrollTop = 0
    ta.scrollLeft = 0
  }
  syncCursor()
  schedule()
}

function loadActive() {
  const tab = activeTab.value
  applyText(tab?.content ?? '', true)
  if (tab && !tab.loading) nextTick(() => taEl.value?.focus())
}

function syncCursor() {
  const ta = taEl.value
  if (!ta) return
  const pos = ta.selectionStart ?? 0
  const { line, col } = locate(starts.value, pos)
  cursor.value = { line, col }
  selLen.value = Math.abs((ta.selectionEnd ?? 0) - pos)
  bracketPair.value = plainMode.value ? null : matchBracket(text.value, tokens.value, pos)
  schedule()
}

function onInput() {
  const ta = taEl.value
  if (!ta) return
  setText(ta.value)
  const tab = activeTab.value
  if (tab) emit('change', tab.path, ta.value)
  syncCursor()
}

/* ---------- 滚动与绘制 ---------- */
function onScroll() {
  schedule()
}

function schedule() {
  if (raf) return
  raf = requestAnimationFrame(() => {
    raf = 0
    layout()
  })
}

function layout() {
  const ta = taEl.value
  if (!ta) return
  const st = ta.scrollTop
  const sl = ta.scrollLeft
  if (codeEl.value) codeEl.value.style.transform = `translate(${-sl}px, ${-st}px)`
  if (gutterEl.value) gutterEl.value.style.transform = `translateY(${-st}px)`

  const y = PAD_Y + cursor.value.line * LINE_H - st
  const visible = y > -LINE_H && y < ta.clientHeight
  if (activeEl.value) {
    activeEl.value.style.transform = `translateY(${y}px)`
    activeEl.value.style.display = visible ? 'block' : 'none'
  }
  if (gutterCurEl.value) {
    gutterCurEl.value.style.transform = `translateY(${y}px)`
    gutterCurEl.value.style.display = visible ? 'block' : 'none'
  }
  positionBrackets(st)
  drawGuides(st)
  drawMinimap(st)
}

function colToX(line: number, col: number): number {
  const ls = starts.value[line] ?? 0
  const t = text.value
  let cols = 0
  for (let i = 0; i < col; i++) {
    const ch = t[ls + i]
    if (ch === '\t') cols += 2 - (cols % 2)
    else cols++
  }
  return cols * charWidth.value
}

function positionBrackets(st: number) {
  const els = [bracketAEl.value, bracketBEl.value]
  const pair = bracketPair.value
  const ta = taEl.value
  if (!pair || !ta) {
    for (const el of els) if (el) el.style.display = 'none'
    return
  }
  pair.forEach((off, idx) => {
    const el = els[idx]
    if (!el) return
    const { line, col } = locate(starts.value, off)
    const x = PAD_X + colToX(line, col) - ta.scrollLeft
    const y = PAD_Y + line * LINE_H - st
    const show = y > -LINE_H && y < ta.clientHeight && x > -charWidth.value && x < ta.clientWidth
    el.style.display = show ? 'block' : 'none'
    el.style.transform = `translate(${x}px, ${y}px)`
    el.style.width = charWidth.value + 'px'
  })
}

function fitCanvas(c: HTMLCanvasElement): CanvasRenderingContext2D | null {
  const dpr = window.devicePixelRatio || 1
  const w = c.clientWidth
  const h = c.clientHeight
  if (!w || !h) return null
  const cw = Math.round(w * dpr)
  const ch = Math.round(h * dpr)
  if (c.width !== cw || c.height !== ch) { c.width = cw; c.height = ch }
  const ctx = c.getContext('2d')
  if (!ctx) return null
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
  ctx.clearRect(0, 0, w, h)
  return ctx
}

function drawGuides(st: number) {
  const c = guidesEl.value
  const ta = taEl.value
  if (!c || !ta) return
  const ctx = fitCanvas(c)
  if (!ctx) return
  if (!guidesOn.value) return
  const s = starts.value
  const t = text.value
  const n = s.length
  const cw = charWidth.value
  const first = Math.max(0, Math.floor((st - PAD_Y) / LINE_H))
  const last = Math.min(n - 1, Math.ceil((st + c.clientHeight) / LINE_H))
  ctx.fillStyle = theme.value.guide
  for (let li = first; li <= last; li++) {
    const ls = s[li]
    const le = li + 1 < n ? s[li + 1] - 1 : t.length
    let cols = 0
    for (let k = ls; k < le; k++) {
      const ch = t[k]
      if (ch === ' ') cols++
      else if (ch === '\t') cols += 2 - (cols % 2)
      else break
    }
    if (cols < 2) continue
    const y = PAD_Y + li * LINE_H - st
    for (let col = 2; col < cols; col += 2) ctx.fillRect(PAD_X + col * cw - 0.5, y, 1, LINE_H)
  }
}

function drawMinimap(st: number) {
  const c = minimapEl.value
  const ta = taEl.value
  if (!c || !ta) return
  const ctx = fitCanvas(c)
  if (!ctx) return
  const h = c.clientHeight
  const s = starts.value
  const t = text.value
  const n = s.length
  const total = n * MM_LH
  const scale = total > h ? h / total : 1
  const lh = MM_LH * scale
  const th = Math.max(1, lh - 1)
  const toks = tokens.value
  const plain = theme.value.token.meta
  let ti = 0
  for (let li = 0; li < n; li++) {
    const y = li * lh
    if (y > h) break
    const ls = s[li]
    const le = li + 1 < n ? s[li + 1] - 1 : t.length
    while (ti < toks.length && toks[ti].to <= ls) ti++
    let k = ti
    let drawn = false
    while (k < toks.length && toks[k].from < le) {
      const tk = toks[k]
      const from = Math.max(tk.from, ls) - ls
      const to = Math.min(tk.to, le) - ls
      if (to > from && from < MM_MAX_COL) {
        ctx.fillStyle = theme.value.token[tk.kind as TokKind]
        ctx.fillRect(6 + from * MM_CW, y, (Math.min(to, MM_MAX_COL) - from) * MM_CW, th)
        drawn = true
      }
      k++
    }
    if (!drawn) {
      const len = Math.min(le - ls, MM_MAX_COL)
      if (len > 0) {
        ctx.fillStyle = plain
        ctx.fillRect(6, y, len * MM_CW, th)
      }
    }
  }
  const contentH = n * LINE_H + PAD_Y * 2
  const viewH = ta.clientHeight
  const sliderH = Math.max(24, (h * viewH) / contentH)
  const maxScroll = contentH - viewH
  const sy = maxScroll > 0 ? (st / maxScroll) * (h - sliderH) : 0
  ctx.fillStyle = theme.value.vars['--vsc-minimap-slider']
  ctx.fillRect(0, sy, MM_W, sliderH)
}

/* ---------- 小地图交互 ---------- */
function scrollFromMinimap(e: PointerEvent) {
  const c = minimapEl.value
  const ta = taEl.value
  if (!c || !ta) return
  const rect = c.getBoundingClientRect()
  const n = starts.value.length
  const total = n * MM_LH
  const scale = total > rect.height ? rect.height / total : 1
  const line = Math.round((e.clientY - rect.top) / (MM_LH * scale))
  const contentH = n * LINE_H + PAD_Y * 2
  ta.scrollTop = Math.max(0, Math.min(contentH - ta.clientHeight, line * LINE_H - ta.clientHeight / 2))
  onScroll()
}
function onMinimapDown(e: PointerEvent) {
  dragging = true
  ;(e.currentTarget as HTMLElement).setPointerCapture?.(e.pointerId)
  scrollFromMinimap(e)
}
function onMinimapMove(e: PointerEvent) {
  if (dragging) scrollFromMinimap(e)
}
function onMinimapUp() {
  dragging = false
}

/* ---------- 编辑操作 ---------- */
function lineRange(line: number): [number, number] {
  const s = starts.value
  const from = s[line] ?? 0
  const to = line + 1 < s.length ? s[line + 1] - 1 : text.value.length
  return [from, to]
}

function replaceRange(from: number, to: number, insert: string, selAfter?: [number, number]) {
  const ta = taEl.value
  if (!ta) return
  ta.focus()
  ta.setSelectionRange(from, to)
  let done = false
  try {
    done = insert ? document.execCommand('insertText', false, insert) : document.execCommand('delete')
  } catch {
    done = false
  }
  if (!done) {
    const v = ta.value
    ta.value = v.slice(0, from) + insert + v.slice(to)
  }
  if (selAfter) ta.setSelectionRange(selAfter[0], selAfter[1])
  onInput()
}

function indentSelection(outdent: boolean) {
  const ta = taEl.value
  if (!ta) return
  const from = ta.selectionStart
  const to = ta.selectionEnd
  if (from === to && !outdent) {
    const { col } = locate(starts.value, from)
    replaceRange(from, from, ' '.repeat(2 - (col % 2)))
    return
  }
  const l1 = locate(starts.value, from).line
  const l2 = locate(starts.value, to).line
  const blockFrom = starts.value[l1]
  const blockTo = lineRange(l2)[1]
  const lines = text.value.slice(blockFrom, blockTo).split('\n')
  let delta = 0
  let firstDelta = 0
  const out = lines.map((ln, idx) => {
    if (outdent) {
      const m = /^ {1,2}/.exec(ln)
      const cut = m ? m[0].length : 0
      if (idx === 0) firstDelta = -cut
      delta -= cut
      return ln.slice(cut)
    }
    if (idx === 0) firstDelta = 2
    delta += 2
    return '  ' + ln
  })
  const nextFrom = Math.max(blockFrom, from + firstDelta)
  replaceRange(blockFrom, blockTo, out.join('\n'), [nextFrom, Math.max(nextFrom, to + delta)])
}

function toggleComment() {
  const lc = spec.value.lineComments?.[0]
  const ta = taEl.value
  if (!lc || !ta) return
  const l1 = locate(starts.value, ta.selectionStart).line
  const l2 = locate(starts.value, ta.selectionEnd).line
  const blockFrom = starts.value[l1]
  const blockTo = lineRange(l2)[1]
  const lines = text.value.slice(blockFrom, blockTo).split('\n')
  const commented = lines.every(ln => !ln.trim() || ln.trimStart().startsWith(lc))
  const out = lines.map(ln => {
    if (!ln.trim()) return ln
    const indent = ln.length - ln.trimStart().length
    if (commented) return ln.slice(0, indent) + ln.slice(indent + lc.length).replace(/^ /, '')
    return ln.slice(0, indent) + lc + ' ' + ln.slice(indent)
  })
  const joined = out.join('\n')
  replaceRange(blockFrom, blockTo, joined, [blockFrom, blockFrom + joined.length])
}

function moveLine(dir: number) {
  const ta = taEl.value
  if (!ta) return
  const { line } = locate(starts.value, ta.selectionStart)
  const target = line + dir
  if (target < 0 || target >= starts.value.length) return
  const [aFrom, aTo] = lineRange(line)
  const [bFrom, bTo] = lineRange(target)
  const a = text.value.slice(aFrom, aTo)
  const b = text.value.slice(bFrom, bTo)
  const from = Math.min(aFrom, bFrom)
  const to = Math.max(aTo, bTo)
  const col = ta.selectionStart - aFrom
  const newStart = dir < 0 ? aFrom : aFrom + b.length + 1
  replaceRange(from, to, dir < 0 ? a + '\n' + b : b + '\n' + a, [newStart + col, newStart + col])
}

function dupLine() {
  const ta = taEl.value
  if (!ta) return
  const { line } = locate(starts.value, ta.selectionStart)
  const [from, to] = lineRange(line)
  const col = ta.selectionStart - from
  replaceRange(to, to, '\n' + text.value.slice(from, to), [to + 1 + col, to + 1 + col])
}

function gotoLine(n: number) {
  const ta = taEl.value
  if (!ta) return
  const idx = Math.max(0, Math.min(starts.value.length - 1, n - 1))
  const pos = starts.value[idx]
  ta.focus()
  ta.setSelectionRange(pos, pos)
  syncCursor()
  revealLine(idx)
}

function revealLine(line: number) {
  const ta = taEl.value
  if (!ta) return
  const viewH = ta.clientHeight - PAD_Y * 2
  const top = line * LINE_H
  if (top < ta.scrollTop || top + LINE_H > ta.scrollTop + viewH) {
    ta.scrollTop = Math.max(0, top - viewH / 2)
  }
  ta.scrollLeft = 0
  onScroll()
}

/* ---------- 查找替换 ---------- */
function openFind(withReplace: boolean) {
  const ta = taEl.value
  if (ta && ta.selectionEnd > ta.selectionStart) {
    const sel = ta.value.slice(ta.selectionStart, ta.selectionEnd)
    if (sel.length <= 120 && !sel.includes('\n')) query.value = sel
  }
  findOpen.value = true
  replaceOpen.value = withReplace
  nextTick(() => {
    findEl.value?.focus()
    findEl.value?.select()
  })
}

function closeFind() {
  findOpen.value = false
  replaceOpen.value = false
  taEl.value?.focus()
}

function stepHit(dir: number) {
  const list = matches.value
  const ta = taEl.value
  if (!list.length || !ta) return
  hitIndex.value = (Math.min(hitIndex.value, list.length - 1) + dir + list.length) % list.length
  const m = list[hitIndex.value]
  ta.focus()
  ta.setSelectionRange(m.from, m.to)
  syncCursor()
  revealLine(locate(starts.value, m.from).line)
}

function replaceCurrent() {
  const list = matches.value
  if (!list.length) return
  const m = list[Math.min(hitIndex.value, list.length - 1)]
  replaceRange(m.from, m.to, replaceText.value)
}

function replaceAll() {
  const list = matches.value
  if (!list.length) return
  const r = replaceText.value
  const t = text.value
  let out = ''
  let last = 0
  for (const m of list) {
    out += t.slice(last, m.from) + r
    last = m.to
  }
  out += t.slice(last)
  replaceRange(0, t.length, out, [0, 0])
}

function onFindKey(e: KeyboardEvent) {
  if (e.key === 'Enter') {
    e.preventDefault()
    e.stopPropagation()
    stepHit(e.shiftKey ? -1 : 1)
  } else if (e.key === 'Escape') {
    e.preventDefault()
    e.stopPropagation()
    closeFind()
  }
}

/* ---------- 浮层 ---------- */
function openOverlay(kind: 'command' | 'quick' | 'goto') {
  overlay.value = kind
  overlayQuery.value = ''
  overlayIndex.value = 0
  nextTick(() => overlayEl.value?.focus())
}

function closeOverlay() {
  overlay.value = null
  taEl.value?.focus()
}

function runOverlayItem(it: OverlayItem) {
  closeOverlay()
  it.run()
}

function onOverlayKey(e: KeyboardEvent) {
  const list = overlayList.value
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    overlayIndex.value = list.length ? (overlayIndex.value + 1) % list.length : 0
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    overlayIndex.value = list.length ? (overlayIndex.value - 1 + list.length) % list.length : 0
  } else if (e.key === 'Enter') {
    e.preventDefault()
    e.stopPropagation()
    const it = list[overlayIndex.value]
    if (it) runOverlayItem(it)
  } else if (e.key === 'Escape') {
    e.preventDefault()
    e.stopPropagation()
    closeOverlay()
  }
}

/* ---------- 其它 ---------- */
function save() {
  if (activeTab.value) emit('save', activeTab.value.path)
}

function toggleSide(view: 'files' | 'outline') {
  if (sideOpen.value && sideView.value === view) sideOpen.value = false
  else {
    sideOpen.value = true
    sideView.value = view
  }
  schedule()
}

function isDirty(t: EditorTab): boolean {
  return t.content !== t.savedContent
}

function symChar(kind: OutlineItem['kind']): string {
  return kind === 'type' ? 'T' : kind === 'key' ? 'K' : kind === 'heading' ? 'H' : 'ƒ'
}

function measure() {
  const el = measureEl.value
  if (!el) return
  const w = el.getBoundingClientRect().width
  if (w > 0) {
    charWidth.value = w / 100
    schedule()
  }
}

function onRootKeydown(e: KeyboardEvent) {
  const mod = e.ctrlKey || e.metaKey
  const k = e.key.toLowerCase()

  if (overlay.value) {
    if (k === 'escape') { e.preventDefault(); closeOverlay() }
    return
  }
  if (mod && k === 's') {
    e.preventDefault()
    if (e.shiftKey) emit('saveAll')
    else save()
    return
  }
  if (mod && k === 'f') { e.preventDefault(); openFind(false); return }
  if (mod && k === 'h') { e.preventDefault(); openFind(true); return }
  if (mod && k === 'g') { e.preventDefault(); openOverlay('goto'); return }
  if (mod && k === 'b') { e.preventDefault(); sideOpen.value = !sideOpen.value; schedule(); return }
  if (mod && k === 'w') {
    e.preventDefault()
    if (activeTab.value) emit('close', activeTab.value.path)
    return
  }
  if (mod && e.shiftKey && k === 'p') { e.preventDefault(); openOverlay('command'); return }
  if (mod && k === 'p') { e.preventDefault(); openOverlay('quick'); return }
  const target = e.target as HTMLElement | null
  if (target && target !== taEl.value && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA')) return
  if (k === 'escape') {
    e.preventDefault()
    if (activeTab.value) emit('close', activeTab.value.path)
    return
  }
  if (target !== taEl.value) return

  if (mod && k === '/') { e.preventDefault(); toggleComment(); return }
  if (e.altKey && e.shiftKey && k === 'arrowdown') { e.preventDefault(); dupLine(); return }
  if (e.altKey && !e.shiftKey && !mod && (k === 'arrowup' || k === 'arrowdown')) {
    e.preventDefault()
    moveLine(k === 'arrowup' ? -1 : 1)
    return
  }
  if (k === 'tab') { e.preventDefault(); indentSelection(e.shiftKey); return }
  if (k === 'enter' && !mod && !e.altKey) {
    const ta = taEl.value
    if (!ta || ta.selectionStart !== ta.selectionEnd) return
    e.preventDefault()
    const pos = ta.selectionStart
    const { line } = locate(starts.value, pos)
    const head = text.value.slice(starts.value[line], pos)
    const indent = /^[ \t]*/.exec(head)![0]
    const opens = /[{[(:]\s*$/.test(head.trimEnd())
    replaceRange(pos, pos, '\n' + indent + (opens ? '  ' : ''))
  }
}

/* ---------- 生命周期 ---------- */
watch(() => props.activePath, () => {
  hitIndex.value = 0
  loadActive()
})

watch(() => activeTab.value?.content, v => {
  if (v !== undefined && v !== text.value) applyText(v, false)
})

watch([query, caseOn, wordOn, regexOn], () => { hitIndex.value = 0 })

watch(overlayQuery, () => { overlayIndex.value = 0 })

watch([dark, minimapOn, guidesOn, sideOpen], () => schedule())

onMounted(() => {
  dark.value = document.documentElement.classList.contains('dark')
  sideOpen.value = window.innerWidth >= 640
  observer = new MutationObserver(() => {
    dark.value = document.documentElement.classList.contains('dark')
  })
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ['class'] })

  measure()
  ;(document as any).fonts?.ready?.then?.(() => measure())

  if (typeof ResizeObserver !== 'undefined' && stageEl.value) {
    resizeObserver = new ResizeObserver(() => schedule())
    resizeObserver.observe(stageEl.value)
  }
  window.addEventListener('resize', measure)
  window.addEventListener('keydown', onRootKeydown)

  loadActive()
})

onBeforeUnmount(() => {
  if (raf) cancelAnimationFrame(raf)
  raf = 0
  observer?.disconnect()
  resizeObserver?.disconnect()
  window.removeEventListener('resize', measure)
  window.removeEventListener('keydown', onRootKeydown)
})
</script>

<style scoped>
.vsc {
  --vsc-font: monospace;
  container-type: inline-size;
  position: relative;
  display: flex;
  height: 100%;
  min-height: 0;
  background: var(--vsc-bg);
  color: var(--vsc-fg);
  font-family: var(--vsc-font);
  font-size: 13px;
  line-height: var(--vsc-lh);
  font-variant-ligatures: none;
  -webkit-font-smoothing: antialiased;
  user-select: none;
  overflow: hidden;
}
.vsc *,
.vsc *::before,
.vsc *::after { box-sizing: border-box; }
:where(.vsc) button { font: inherit; color: inherit; background: none; border: 0; cursor: pointer; }
.vsc-ico { display: block; flex: 0 0 auto; }
.vsc-measure {
  position: absolute; left: -9999px; top: 0; visibility: hidden;
  white-space: pre; font-family: var(--vsc-font); font-size: 13px;
}

/* ---------- 活动栏 ---------- */
.vsc-activity {
  flex: 0 0 48px; display: flex; flex-direction: column; align-items: center;
  padding: 4px 0; background: var(--vsc-activity-bg); border-right: 1px solid rgba(0, 0, 0, 0.2);
}
.vsc-activity__btn {
  position: relative; width: 48px; height: 48px; display: grid; place-items: center;
  color: var(--vsc-activity-fg); transition: color 0.12s;
}
.vsc-activity__btn:hover { color: var(--vsc-activity-active-fg); }
.vsc-activity__btn.is-active { color: var(--vsc-activity-active-fg); }
.vsc-activity__btn.is-active::before {
  content: ''; position: absolute; left: 0; top: 10px; bottom: 10px; width: 2px;
  background: var(--vsc-activity-active-border);
}
.vsc-activity__spacer { flex: 1 1 auto; }

/* ---------- 侧边栏 ---------- */
.vsc-side {
  flex: 0 0 220px; display: flex; flex-direction: column; min-height: 0;
  background: var(--vsc-side-bg); color: var(--vsc-side-fg);
  border-right: 1px solid var(--vsc-panel-border);
}
.vsc-side__head {
  flex: 0 0 auto; padding: 10px 14px 8px; font-size: 11px; letter-spacing: 0.08em;
  text-transform: uppercase; opacity: 0.75;
}
.vsc-side__body { flex: 1 1 auto; min-height: 0; overflow: auto; padding-bottom: 8px; }
.vsc-side__sec {
  padding: 10px 14px 4px; font-size: 11px; font-weight: 600; opacity: 0.6;
}
.vsc-side__item {
  width: 100%; display: flex; align-items: center; gap: 6px; padding: 3px 12px;
  text-align: left; font-size: 13px; line-height: 20px; color: inherit;
}
.vsc-side__item:hover { background: var(--vsc-side-hover); }
.vsc-side__item.is-active { background: var(--vsc-side-active); }
.vsc-side__name { flex: 1 1 auto; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.vsc-side__dot { flex: 0 0 6px; width: 6px; height: 6px; border-radius: 50%; background: var(--vsc-tab-fg); opacity: 0.75; }
.vsc-side__sym {
  flex: 0 0 16px; width: 16px; text-align: center; font-size: 11px; font-weight: 700;
  color: var(--t-function);
}
.vsc-side__sym.is-type { color: var(--t-type); }
.vsc-side__sym.is-key { color: var(--t-property); }
.vsc-side__sym.is-heading { color: var(--t-heading); }
.vsc-side__empty { padding: 8px 14px; font-size: 12px; opacity: 0.55; }

/* ---------- 主区 ---------- */
.vsc-main { flex: 1 1 auto; min-width: 0; display: flex; flex-direction: column; }

.vsc-tabs {
  flex: 0 0 35px; display: flex; align-items: stretch; background: var(--vsc-tabbar-bg);
  border-bottom: 1px solid var(--vsc-panel-border); overflow: hidden;
}
.vsc-tab {
  position: relative; flex: 0 0 auto; max-width: 220px; display: flex; align-items: center; gap: 6px;
  padding: 0 6px 0 10px; background: var(--vsc-tab-inactive-bg); color: var(--vsc-tab-inactive-fg);
  border-right: 1px solid var(--vsc-panel-border); cursor: pointer; transition: background 0.12s;
}
.vsc-tab:hover { background: var(--vsc-tab-active-bg); }
.vsc-tab.is-active { background: var(--vsc-tab-active-bg); color: var(--vsc-tab-fg); }
.vsc-tab.is-active::before {
  content: ''; position: absolute; left: 0; right: 0; top: 0; height: 1px; background: var(--vsc-tab-border);
}
.vsc-tab__name { flex: 1 1 auto; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 13px; }
.vsc-tab__dot { flex: 0 0 8px; width: 8px; height: 8px; border-radius: 50%; background: currentColor; opacity: 0.85; }
.vsc-tab__close {
  flex: 0 0 22px; width: 22px; height: 22px; display: grid; place-items: center;
  border-radius: 5px; opacity: 0.6;
}
.vsc-tab__close:hover { background: rgba(128, 128, 128, 0.28); opacity: 1; }
.vsc-tabs__spacer { flex: 1 1 auto; }
.vsc-tabs__actions { flex: 0 0 auto; display: flex; align-items: center; gap: 6px; padding: 0 10px; }

.vsc-btn {
  display: inline-flex; align-items: center; gap: 5px; height: 24px; padding: 0 10px;
  border-radius: 4px; font-size: 12px; background: var(--vsc-badge-bg); color: var(--vsc-badge-fg);
  transition: filter 0.12s;
}
.vsc-btn:hover { filter: brightness(1.12); }
.vsc-btn:disabled { opacity: 0.55; cursor: default; }
.vsc-btn--primary { background: var(--vsc-accent); color: var(--vsc-accent-fg); }
.vsc-btn--primary:hover { background: var(--vsc-accent-hover); filter: none; }

.vsc-crumbs {
  flex: 0 0 22px; display: flex; align-items: center; gap: 4px; padding: 0 14px;
  font-size: 12px; color: var(--vsc-crumb-fg); background: var(--vsc-bg);
  border-bottom: 1px solid var(--vsc-panel-border); overflow: hidden; white-space: nowrap;
}
.vsc-crumbs__item { flex: 0 1 auto; min-width: 3ch; overflow: hidden; text-overflow: ellipsis; }
.vsc-crumbs__item.is-file { color: var(--vsc-fg); }
.vsc-crumbs__item.is-tail { flex: 0 0 auto; min-width: 0; }
.vsc-crumbs__sep { flex: 0 0 auto; opacity: 0.5; }

/* ---------- 查找面板 ---------- */
.vsc-find {
  flex: 0 0 auto; padding: 6px 10px; background: var(--vsc-panel-bg);
  border-bottom: 1px solid var(--vsc-panel-border); display: flex; flex-direction: column; gap: 6px;
}
.vsc-find__row { display: flex; align-items: center; gap: 6px; }
.vsc-input {
  flex: 1 1 auto; min-width: 0; height: 26px; padding: 0 8px; border-radius: 4px;
  background: var(--vsc-input-bg); color: var(--vsc-fg); border: 1px solid var(--vsc-input-border);
  font-family: var(--vsc-font); font-size: 12px; outline: none;
}
.vsc-input:focus { border-color: var(--vsc-input-focus); }
.vsc-chip {
  flex: 0 0 26px; height: 24px; border-radius: 4px; font-size: 11px; font-weight: 600;
  background: transparent; border: 1px solid transparent; opacity: 0.7;
}
.vsc-chip:hover { background: rgba(128, 128, 128, 0.2); }
.vsc-chip.is-on { background: rgba(0, 122, 204, 0.3); border-color: var(--vsc-input-focus); opacity: 1; }
.vsc-find__count { flex: 0 0 auto; min-width: 62px; font-size: 12px; opacity: 0.75; text-align: right; }
.vsc-icon-btn {
  flex: 0 0 24px; width: 24px; height: 24px; display: grid; place-items: center;
  border-radius: 4px; opacity: 0.8;
}
.vsc-icon-btn:hover { background: rgba(128, 128, 128, 0.22); opacity: 1; }

/* ---------- 编辑区 ---------- */
.vsc-body { flex: 1 1 auto; min-height: 0; display: flex; position: relative; }

.vsc-gutter {
  position: relative; flex: 0 0 auto; overflow: hidden; background: var(--vsc-gutter-bg);
  border-right: 1px solid var(--vsc-guide); color: var(--vsc-gutter-fg);
}
.vsc-gutter__nums,
.vsc-gutter__cur {
  margin: 0; padding: var(--vsc-pad-y) 12px 0 8px; text-align: right; white-space: pre;
  font-family: var(--vsc-font); font-size: 13px; line-height: var(--vsc-lh);
}
.vsc-gutter__nums { will-change: transform; }
.vsc-gutter__cur {
  position: absolute; left: 0; right: 0; top: 0; height: var(--vsc-lh);
  padding: 0 12px 0 8px; color: var(--vsc-gutter-active-fg);
  background: var(--vsc-gutter-bg); will-change: transform; pointer-events: none;
}

.vsc-stage { position: relative; flex: 1 1 auto; min-width: 0; overflow: hidden; }
.vsc-guides { position: absolute; inset: 0; width: 100%; height: 100%; pointer-events: none; }
.vsc-active {
  position: absolute; left: 0; right: 0; top: 0; height: var(--vsc-lh);
  background: var(--vsc-active-line); pointer-events: none; will-change: transform;
}
.vsc-bracket {
  position: absolute; left: 0; top: 0; height: var(--vsc-lh); display: none;
  border: 1px solid var(--vsc-bracket); border-radius: 2px; pointer-events: none;
}
.vsc-code { position: absolute; inset: 0; overflow: hidden; pointer-events: none; }
.vsc-code__inner {
  padding: var(--vsc-pad-y) var(--vsc-pad-x); white-space: pre; tab-size: 2;
  font-family: var(--vsc-font); font-size: 13px; line-height: var(--vsc-lh);
  will-change: transform;
}
.vsc-ta {
  position: absolute; inset: 0; width: 100%; height: 100%; margin: 0; padding: var(--vsc-pad-y) var(--vsc-pad-x);
  border: 0; outline: 0; resize: none; background: transparent; color: transparent;
  caret-color: var(--vsc-caret); white-space: pre; overflow: auto; tab-size: 2;
  font-family: var(--vsc-font); font-size: 13px; line-height: var(--vsc-lh);
  font-variant-ligatures: none;
}
.vsc-ta::selection { background: var(--vsc-sel); color: transparent; }
.vsc-ta::-webkit-scrollbar { width: 14px; height: 14px; }
.vsc-ta::-webkit-scrollbar-track { background: transparent; }
.vsc-ta::-webkit-scrollbar-thumb { background: var(--vsc-scrollbar); border: 3px solid transparent; background-clip: content-box; border-radius: 8px; }
.vsc-ta::-webkit-scrollbar-thumb:hover { background: var(--vsc-scrollbar-hover); border: 3px solid transparent; background-clip: content-box; }
.vsc-ta::-webkit-scrollbar-corner { background: transparent; }

.vsc-boot {
  position: absolute; inset: 0; display: flex; align-items: center; justify-content: center; gap: 10px;
  background: var(--vsc-bg); color: var(--vsc-crumb-fg); font-size: 13px;
}
.vsc-boot__spin {
  width: 14px; height: 14px; border-radius: 50%;
  border: 2px solid rgba(128, 128, 128, 0.35); border-top-color: var(--vsc-accent);
  animation: vsc-spin 0.7s linear infinite;
}
@keyframes vsc-spin { to { transform: rotate(360deg); } }

.vsc-minimap {
  flex: 0 0 auto; align-self: stretch; background: var(--vsc-minimap-bg);
  border-left: 1px solid var(--vsc-guide); cursor: pointer; touch-action: none;
}

/* ---------- 状态栏 ---------- */
.vsc-status {
  flex: 0 0 22px; display: flex; align-items: center; gap: 14px; padding: 0 12px;
  background: var(--vsc-status-bg); color: var(--vsc-status-fg); font-size: 12px;
  white-space: nowrap; overflow: hidden;
}
.vsc-status__item { flex: 0 0 auto; }
.vsc-status__item.is-strong { font-weight: 600; }
.vsc-status__item.is-warn { opacity: 0.92; }
.vsc-status__spacer { flex: 1 1 auto; }

/* ---------- 浮层 ---------- */
.vsc-overlay {
  position: absolute; inset: 0; z-index: 20; display: flex; justify-content: center;
  align-items: flex-start; padding-top: 56px; background: rgba(0, 0, 0, 0.18);
}
.vsc-overlay__box {
  width: min(620px, calc(100% - 48px)); display: flex; flex-direction: column;
  background: var(--vsc-widget-bg); border: 1px solid var(--vsc-widget-border);
  border-radius: 6px; box-shadow: 0 8px 28px var(--vsc-shadow); overflow: hidden;
}
.vsc-overlay__input {
  height: 32px; padding: 0 10px; border: 0; outline: 0; background: var(--vsc-input-bg);
  color: var(--vsc-fg); font-family: var(--vsc-font); font-size: 13px;
  border-bottom: 1px solid var(--vsc-widget-border);
}
.vsc-overlay__list { max-height: 300px; overflow: auto; padding: 4px 0; }
.vsc-overlay__item {
  width: 100%; display: flex; align-items: center; gap: 12px; padding: 4px 12px;
  text-align: left; font-size: 13px; line-height: 20px;
}
.vsc-overlay__item.is-active { background: var(--vsc-accent); color: var(--vsc-accent-fg); }
.vsc-overlay__label { flex: 1 1 auto; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.vsc-overlay__hint { flex: 0 0 auto; font-size: 11px; opacity: 0.65; }
.vsc-overlay__empty { padding: 8px 12px; font-size: 12px; opacity: 0.6; }

/* ---------- 语法着色 ---------- */
.vsc-code__inner :deep(.t-comment) { color: var(--t-comment); font-style: italic; }
.vsc-code__inner :deep(.t-string) { color: var(--t-string); }
.vsc-code__inner :deep(.t-number) { color: var(--t-number); }
.vsc-code__inner :deep(.t-keyword) { color: var(--t-keyword); }
.vsc-code__inner :deep(.t-builtin) { color: var(--t-builtin); }
.vsc-code__inner :deep(.t-type) { color: var(--t-type); }
.vsc-code__inner :deep(.t-function) { color: var(--t-function); }
.vsc-code__inner :deep(.t-property) { color: var(--t-property); }
.vsc-code__inner :deep(.t-variable) { color: var(--t-variable); }
.vsc-code__inner :deep(.t-constant) { color: var(--t-constant); }
.vsc-code__inner :deep(.t-meta) { color: var(--t-meta); }
.vsc-code__inner :deep(.t-tag) { color: var(--t-tag); }
.vsc-code__inner :deep(.t-attr) { color: var(--t-attr); }
.vsc-code__inner :deep(.t-punctuation) { color: var(--t-punctuation); }
.vsc-code__inner :deep(.t-heading) { color: var(--t-heading); font-weight: 700; }
.vsc-code__inner :deep(.t-strong) { color: var(--t-strong); font-weight: 700; }
.vsc-code__inner :deep(.t-emphasis) { color: var(--t-emphasis); font-style: italic; }
.vsc-code__inner :deep(.t-link) { color: var(--t-link); text-decoration: underline; }
.vsc-code__inner :deep(.t-inserted) { color: var(--t-inserted); }
.vsc-code__inner :deep(.t-deleted) { color: var(--t-deleted); }
.vsc-code__inner :deep(.t-invalid) { color: var(--t-invalid); }
.vsc-code__inner :deep(.vsc-hit) { background: var(--vsc-hit); color: inherit; border-radius: 2px; }
.vsc-code__inner :deep(.vsc-hit.is-cur) { background: var(--vsc-hit-cur); }

/* ---------- 窄窗口 ---------- */
@container (max-width: 640px) {
  .vsc-side {
    position: absolute; left: 48px; top: 0; bottom: 0; z-index: 12;
    box-shadow: 0 8px 24px var(--vsc-shadow);
  }
}
@container (max-width: 720px) {
  .vsc-minimap { display: none; }
  .vsc-tabs__actions .vsc-btn:not(.vsc-btn--primary) { display: none; }
  .vsc-status { gap: 10px; }
  .vsc-crumbs__item:not(.is-tail),
  .vsc-crumbs__sep:not(.is-tail) { display: none; }
}
</style>
